package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// Community mirrors the communities table.
type Community struct {
	ID           int64
	Slug         string
	Title        string
	Description  string
	InvitePolicy string
	InviteQuota  bool
	CreatedBy    int64
	CreatedAt    time.Time
	MovedTo      []byte // the key of the server that leads it now; nil: this one
}

// Membership mirrors the memberships table.
type Membership struct {
	CommunityID int64 `gorm:"primaryKey"`
	UserID      int64 `gorm:"primaryKey"`
	Role        string
	Status      string
	InvitedBy   *int64
	InviteUID   *string // the invite they joined through; nil if unknown
	JoinedAt    time.Time
	SuspendedAt *time.Time
}

// Membership roles and statuses (DESIGN §4).
const (
	RoleMember    = "member"
	RoleModerator = "moderator"
	RoleOwner     = "owner"

	StatusPending   = "pending"
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// CreateCommunity inserts the community and makes owner its owner (the root
// of the invitation tree).
func (db *DB) CreateCommunity(ctx context.Context, c Community, now time.Time) (Community, error) {
	err := db.InTx(ctx, func(tx *DB) error {
		c.CreatedAt = now
		if err := translate(tx.Gorm.Create(&c).Error, "create community"); err != nil {
			return err
		}
		m := Membership{CommunityID: c.ID, UserID: c.CreatedBy, Role: RoleOwner, Status: StatusActive, JoinedAt: now}
		return translate(tx.Gorm.Create(&m).Error, "create owner membership")
	})
	return c, err
}

func (db *DB) CommunityByID(ctx context.Context, id int64) (Community, error) {
	var c Community
	err := db.Gorm.WithContext(ctx).Take(&c, id).Error
	return c, translate(err, "get community")
}

func (db *DB) CommunityBySlug(ctx context.Context, slug string) (Community, error) {
	var c Community
	err := db.Gorm.WithContext(ctx).Where("slug = ?", slug).Take(&c).Error
	return c, translate(err, "get community by slug")
}

// UpdateCommunity applies non-nil fields.
func (db *DB) UpdateCommunity(ctx context.Context, id int64, title, description, policy *string, quota *bool) (Community, error) {
	updates := map[string]any{}
	for col, v := range map[string]*string{"title": title, "description": description, "invite_policy": policy} {
		if v != nil {
			updates[col] = *v
		}
	}
	if quota != nil {
		updates["invite_quota"] = *quota
	}
	if len(updates) > 0 {
		if err := db.Gorm.WithContext(ctx).Model(&Community{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return Community{}, translate(err, "update community")
		}
	}
	return db.CommunityByID(ctx, id)
}

// MyCommunity is a community as seen by one of its (non-suspended) members.
type MyCommunity struct {
	Community
	Role        string
	Status      string
	JoinedAt    time.Time
	MemberCount int
}

const myCommunitySelect = `
	SELECT c.*, m.role, m.status, m.joined_at,
	       (SELECT count(*) FROM memberships a WHERE a.community_id = c.id AND a.status = 'active') AS member_count
	FROM communities c JOIN memberships m ON m.community_id = c.id`

// MyCommunities lists communities where the user is active or pending.
func (db *DB) MyCommunities(ctx context.Context, userID int64) ([]MyCommunity, error) {
	var out []MyCommunity
	err := db.Gorm.WithContext(ctx).Raw(myCommunitySelect+`
		WHERE m.user_id = ? AND m.status IN ('active', 'pending')
		ORDER BY c.title, c.id`, userID).Scan(&out).Error
	return out, translate(err, "list my communities")
}

// MemberCount counts active members.
func (db *DB) MemberCount(ctx context.Context, communityID int64) (int, error) {
	var n int64
	err := db.Gorm.WithContext(ctx).Model(&Membership{}).Where("community_id = ? AND status = ?", communityID, StatusActive).Count(&n).Error
	return int(n), translate(err, "count members")
}

// MembershipOf returns the membership or ErrNotFound.
func (db *DB) MembershipOf(ctx context.Context, communityID, userID int64) (Membership, error) {
	var m Membership
	err := db.Gorm.WithContext(ctx).Where("community_id = ? AND user_id = ?", communityID, userID).Take(&m).Error
	return m, translate(err, "get membership")
}

// MemberRow is a membership with the public part of the user's profile. It
// deliberately has no Telegram id or username: contacts are disclosed only
// through deals (DESIGN §4).
type MemberRow struct {
	Membership
	DisplayName   string
	AvatarKey     *string
	AvatarConsent bool
}

// Members lists memberships with the given statuses. With onlyNear set
// (ordinary members), only the viewer, their inviter and their invitees are
// returned: the whole tree is for moderators (DESIGN §2).
func (db *DB) Members(ctx context.Context, communityID int64, statuses []string, viewer int64, onlyNear bool) ([]MemberRow, error) {
	var out []MemberRow
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT m.*, u.display_name, u.avatar_key, u.avatar_consent
		FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.community_id = @c AND m.status IN @statuses
		  AND (NOT @near OR m.user_id = @viewer OR m.invited_by = @viewer
		       OR m.user_id = (SELECT me.invited_by FROM memberships me WHERE me.community_id = @c AND me.user_id = @viewer))
		ORDER BY m.joined_at, m.user_id`,
		map[string]any{"c": communityID, "statuses": statuses, "viewer": viewer, "near": onlyNear}).Scan(&out).Error
	return out, translate(err, "list members")
}

// ModeratorIDs returns the active moderators and the owner of a community.
func (db *DB) ModeratorIDs(ctx context.Context, communityID int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Model(&Membership{}).
		Where("community_id = ? AND status = ? AND role IN ?", communityID, StatusActive, []string{RoleModerator, RoleOwner}).
		Order("user_id").Pluck("user_id", &ids).Error
	return ids, translate(err, "list moderators")
}

// AddMembership inserts a membership; ErrDuplicate if it exists.
func (db *DB) AddMembership(ctx context.Context, m Membership) error {
	return translate(db.Gorm.WithContext(ctx).Create(&m).Error, "add membership")
}

// SetMembership updates role and/or status of one membership. Suspending an
// active member records when (a violation for their voucher); reinstating
// clears it.
func (db *DB) SetMembership(ctx context.Context, communityID, userID int64, role, status *string, now time.Time) error {
	updates := map[string]any{}
	if role != nil {
		updates["role"] = *role
	}
	if status != nil {
		updates["status"] = *status
		switch *status {
		case StatusSuspended:
			updates["suspended_at"] = gorm.Expr("CASE WHEN status = ? THEN CAST(? AS timestamptz) ELSE suspended_at END", StatusActive, now)
		case StatusActive:
			updates["suspended_at"] = nil
		}
	}
	res := db.Gorm.WithContext(ctx).Model(&Membership{}).Where("community_id = ? AND user_id = ?", communityID, userID).Updates(updates)
	if res.Error != nil {
		return translate(res.Error, "update membership")
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// MembersByInvite returns those who joined through the invite.
func (db *DB) MembersByInvite(ctx context.Context, communityID int64, uid string) ([]Membership, error) {
	var out []Membership
	err := db.Gorm.WithContext(ctx).Where("community_id = ? AND invite_uid = ?", communityID, uid).Order("joined_at, user_id").Find(&out).Error
	return out, translate(err, "list members by invite")
}

// InviteesOf returns those the member brought in directly.
func (db *DB) InviteesOf(ctx context.Context, communityID, userID int64) ([]Membership, error) {
	var out []Membership
	err := db.Gorm.WithContext(ctx).Where("community_id = ? AND invited_by = ? AND user_id <> ?", communityID, userID, userID).Order("joined_at, user_id").Find(&out).Error
	return out, translate(err, "list invitees")
}

// Descendants returns everyone brought into the community, directly or
// transitively, by rootUserID. UNION (not UNION ALL) makes the walk terminate
// even if the data ever contained a cycle.
func (db *DB) Descendants(ctx context.Context, communityID, rootUserID int64) ([]Membership, error) {
	var out []Membership
	err := db.Gorm.WithContext(ctx).Raw(`
		WITH RECURSIVE tree (user_id) AS (
			SELECT user_id FROM memberships WHERE community_id = @c AND invited_by = @root AND user_id <> @root
			UNION
			SELECT m.user_id FROM memberships m JOIN tree t ON m.invited_by = t.user_id
			WHERE m.community_id = @c AND m.user_id <> @root
		)
		SELECT m.* FROM memberships m JOIN tree t ON t.user_id = m.user_id
		WHERE m.community_id = @c
		ORDER BY m.joined_at, m.user_id`,
		map[string]any{"c": communityID, "root": rootUserID}).Scan(&out).Error
	return out, translate(err, "walk invitation tree")
}

// UpsertCommunityBySlug creates or updates a community; for the dev seed.
func (db *DB) UpsertCommunityBySlug(ctx context.Context, c Community) (Community, error) {
	var out Community
	err := db.Gorm.WithContext(ctx).Raw(`
		INSERT INTO communities (slug, title, description, invite_policy, created_by)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (slug) DO UPDATE SET
			title = EXCLUDED.title, description = EXCLUDED.description, invite_policy = EXCLUDED.invite_policy
		RETURNING *`, c.Slug, c.Title, c.Description, c.InvitePolicy, c.CreatedBy).Scan(&out).Error
	return out, translate(err, "upsert community")
}

// UpsertMembership creates or updates a membership; for the dev seed.
func (db *DB) UpsertMembership(ctx context.Context, m Membership) error {
	err := db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO memberships (community_id, user_id, role, status, invited_by)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (community_id, user_id) DO UPDATE SET
			role = EXCLUDED.role, status = EXCLUDED.status, invited_by = EXCLUDED.invited_by`,
		m.CommunityID, m.UserID, m.Role, m.Status, m.InvitedBy).Error
	return translate(err, "upsert membership")
}
