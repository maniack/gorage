package store

// visibleTo is THE listing visibility predicate (DESIGN §4). Every query
// that returns listings to a user must include it, with the viewer's user id
// bound to the named parameter @viewer and the listing aliased as l. Never
// filter listings after fetching them.
//
// Rules:
//   - the seller always sees their own listings, whatever the status;
//   - nobody else sees drafts or archived listings, or listings of a banned
//     seller;
//   - visibility=communities: the viewer and the seller are both active
//     members of at least one of the listing's communities (so suspending a
//     seller in a community removes their listings there);
//   - visibility=instance: the viewer and the seller both have at least one
//     active membership somewhere on the instance;
//   - hidden listings: only the seller and active moderators/owners of a
//     community the listing belongs to (for instance listings: any community
//     the seller is a member of);
//   - deleted listings: nobody.
const visibleTo = `(l.deleted_at IS NULL AND (
	l.seller_id = @viewer
	OR (
		l.status IN ('active', 'reserved', 'sold', 'hidden')
		AND NOT EXISTS (SELECT 1 FROM users su WHERE su.id = l.seller_id AND (su.banned_at IS NOT NULL OR su.delete_at IS NOT NULL))
		AND (
			(l.status <> 'hidden' AND (
				(l.visibility = 'communities' AND EXISTS (
					SELECT 1 FROM listing_communities lc
					JOIN memberships vm ON vm.community_id = lc.community_id AND vm.user_id = @viewer AND vm.status = 'active'
					JOIN memberships sm ON sm.community_id = lc.community_id AND sm.user_id = l.seller_id AND sm.status = 'active'
					WHERE lc.listing_id = l.id))
				OR (l.visibility = 'instance'
					AND EXISTS (SELECT 1 FROM memberships vm WHERE vm.user_id = @viewer AND vm.status = 'active')
					AND EXISTS (SELECT 1 FROM memberships sm WHERE sm.user_id = l.seller_id AND sm.status = 'active'))
			))
			OR (l.status = 'hidden' AND EXISTS (
				SELECT 1 FROM memberships mm
				JOIN memberships sm ON sm.community_id = mm.community_id AND sm.user_id = l.seller_id
				WHERE mm.user_id = @viewer AND mm.status = 'active' AND mm.role IN ('moderator', 'owner')
				  AND (l.visibility = 'instance' OR EXISTS (
					SELECT 1 FROM listing_communities lc WHERE lc.listing_id = l.id AND lc.community_id = mm.community_id))))
		)
	)
))`
