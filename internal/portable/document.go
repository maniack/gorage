// Package portable moves a community between servers as one encrypted file
// (FEDERATION §7): everything its members would miss if the server were gone.
//
// The file is an age-encrypted tar: community.json, then the photos it names.
// Nothing in it refers to a server's local ids.
package portable

import (
	"encoding/json"
	"time"

	"github.com/maniack/gorage/internal/store"
)

// Format is raised when older servers would misread the file.
const Format = 1

const (
	documentName = "community.json"
	// Generous for a community of thousands; a bound for what is read into memory.
	maxDocument = 512 << 20
	maxImage    = 20 << 20
)

// AnonymousName stands for people outside the community: they appear as a
// side of its deals, without identity.
const AnonymousName = store.Nameless

type Document struct {
	Format        int            `json:"format"`
	ExportedAt    time.Time      `json:"exported_at"`
	Community     Community      `json:"community"`
	Users         []User         `json:"users"`
	Members       []Member       `json:"members"`
	Listings      []Listing      `json:"listings"`
	Photos        []Photo        `json:"photos"`
	Waitlist      []Waiting      `json:"waitlist"`
	Conversations []Conversation `json:"conversations"`
	Messages      []Message      `json:"messages"`
	Deals         []Deal         `json:"deals"`
	Reviews       []Review       `json:"reviews"`
	Reports       []Report       `json:"reports"`
	Journal       []JournalEntry `json:"journal"`
}

// The db tags are column names of the export queries.

type Community struct {
	UID          string    `json:"uid" db:"uid"`
	Slug         string    `json:"slug" db:"slug"`
	Title        string    `json:"title" db:"title"`
	Description  string    `json:"description" db:"description"`
	InvitePolicy string    `json:"invite_policy" db:"invite_policy"`
	InviteQuota  bool      `json:"invite_quota" db:"invite_quota"`
	CreatedBy    string    `json:"created_by" db:"created_by"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	JournalID    int64     `json:"journal_id" db:"journal_id"`
}

// User is matched by TgID; UID identifies those who have none.
type User struct {
	UID               string    `json:"uid" db:"uid"`
	TgID              *int64    `json:"tg_id,omitempty" db:"tg_id"`
	TgUsername        *string   `json:"tg_username,omitempty" db:"tg_username"`
	DisplayName       string    `json:"display_name" db:"display_name"`
	NameCustom        bool      `json:"name_custom" db:"name_custom"`
	PreferredCurrency *string   `json:"preferred_currency,omitempty" db:"preferred_currency"`
	Language          string    `json:"language" db:"language"`
	CreatedAt         time.Time `json:"created_at" db:"created_at"`
	Avatar            bool      `json:"avatar" db:"avatar"`
}

type Member struct {
	User        string     `json:"user" db:"user"`
	Role        string     `json:"role" db:"role"`
	Status      string     `json:"status" db:"status"`
	InvitedBy   *string    `json:"invited_by,omitempty" db:"invited_by"`
	JoinedAt    time.Time  `json:"joined_at" db:"joined_at"`
	SuspendedAt *time.Time `json:"suspended_at,omitempty" db:"suspended_at"`
}

type Listing struct {
	UID         string     `json:"uid" db:"uid"`
	Seller      string     `json:"seller" db:"seller"`
	Title       string     `json:"title" db:"title"`
	Description string     `json:"description" db:"description"`
	Category    string     `json:"category" db:"category"`
	Condition   string     `json:"condition" db:"condition"`
	PriceType   string     `json:"price_type" db:"price_type"`
	PriceAmount *string    `json:"price_amount,omitempty" db:"price_amount"`
	Currency    *string    `json:"currency,omitempty" db:"currency"`
	Status      string     `json:"status" db:"status"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at" db:"updated_at"`
	BumpedAt    time.Time  `json:"bumped_at" db:"bumped_at"`
	PublishedAt *time.Time `json:"published_at,omitempty" db:"published_at"`
	// Deleted by its seller: only the title is left, for the sake of its deals.
	DeletedAt *time.Time `json:"deleted_at,omitempty" db:"deleted_at"`
	// The current price was published before the listing became a draft.
	PriceWasShown bool `json:"price_was_shown,omitempty" db:"price_was_shown"`
	// Oldest first; without the current price.
	PastPrices []PastPrice `json:"past_prices,omitempty" db:"past_prices"`
}

// PastPrice is a price the seller has changed since.
type PastPrice struct {
	PriceType   string    `json:"price_type" db:"price_type"`
	PriceAmount *string   `json:"price_amount,omitempty" db:"price_amount"`
	Currency    *string   `json:"currency,omitempty" db:"currency"`
	ReplacedAt  time.Time `json:"replaced_at" db:"replaced_at"`
	Shown       bool      `json:"shown" db:"shown"` // others could see it: not only in a draft
}

type Photo struct {
	UID      string  `json:"uid" db:"uid"`
	Listing  string  `json:"listing" db:"listing"`
	Position int     `json:"position" db:"position"`
	Width    int     `json:"width" db:"width"`
	Height   int     `json:"height" db:"height"`
	Phash    int64   `json:"phash" db:"phash"`
	HadExif  bool    `json:"had_exif" db:"had_exif"`
	Camera   *string `json:"camera,omitempty" db:"camera"`
	// Camera wall-clock time without a zone, as in the database.
	TakenAt   *time.Time `json:"taken_at,omitempty" db:"taken_at"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
}

type Waiting struct {
	Listing   string    `json:"listing" db:"listing"`
	User      string    `json:"user" db:"user"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

type Conversation struct {
	UID           string    `json:"uid" db:"uid"`
	Listing       string    `json:"listing" db:"listing"`
	Buyer         string    `json:"buyer" db:"buyer"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	LastMessageAt time.Time `json:"last_message_at" db:"last_message_at"`
}

type Message struct {
	UID          string     `json:"uid" db:"uid"`
	Conversation string     `json:"conversation" db:"conversation"`
	Author       string     `json:"author" db:"author"`
	Body         string     `json:"body" db:"body"`
	OfferAmount  *string    `json:"offer_amount,omitempty" db:"offer_amount"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	ReadAt       *time.Time `json:"read_at,omitempty" db:"read_at"`
	AcceptedAt   *time.Time `json:"accepted_at,omitempty" db:"accepted_at"`
	ErasedAt     *time.Time `json:"erased_at,omitempty" db:"erased_at"`
}

type Deal struct {
	UID               string     `json:"uid" db:"uid"`
	Listing           string     `json:"listing" db:"listing"`
	Buyer             string     `json:"buyer" db:"buyer"`
	AgreedPrice       *string    `json:"agreed_price,omitempty" db:"agreed_price"`
	AcceptedPrice     *string    `json:"accepted_price,omitempty" db:"accepted_price"`
	ConsentPrice      *string    `json:"consent_price,omitempty" db:"consent_price"`
	CancelledForPrice bool       `json:"cancelled_for_price,omitempty" db:"cancelled_for_price"`
	Currency          *string    `json:"currency,omitempty" db:"currency"`
	Status            string     `json:"status" db:"status"`
	CreatedAt         time.Time  `json:"created_at" db:"created_at"`
	ClosedAt          *time.Time `json:"closed_at,omitempty" db:"closed_at"`
	SellerConfirmedAt *time.Time `json:"seller_confirmed_at,omitempty" db:"seller_confirmed_at"`
	BuyerConfirmedAt  *time.Time `json:"buyer_confirmed_at,omitempty" db:"buyer_confirmed_at"`
	AutoCompleted     bool       `json:"auto_completed" db:"auto_completed"`
	Met               bool       `json:"met,omitempty" db:"met"`
	CancelledBy       *string    `json:"cancelled_by,omitempty" db:"cancelled_by"`
}

type Review struct {
	Deal      string    `json:"deal" db:"deal"`
	Author    string    `json:"author" db:"author"`
	Target    string    `json:"target" db:"target"`
	Positive  bool      `json:"positive" db:"positive"`
	Text      string    `json:"text" db:"text"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

type Report struct {
	UID        string     `json:"uid" db:"uid"`
	Reporter   string     `json:"reporter" db:"reporter"`
	TargetType string     `json:"target_type" db:"target_type"`
	Target     string     `json:"target" db:"target"` // a listing's or a user's uid
	Reason     string     `json:"reason" db:"reason"`
	Status     string     `json:"status" db:"status"`
	ResolvedBy *string    `json:"resolved_by,omitempty" db:"resolved_by"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty" db:"resolved_at"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
}

// JournalEntry travels as is: its hash must verify on the other server.
type JournalEntry struct {
	Action    string          `json:"action" db:"action"`
	Reason    string          `json:"reason" db:"reason"`
	Target    json.RawMessage `json:"target" db:"target"`
	CreatedAt time.Time       `json:"created_at" db:"created_at"`
	PrevHash  []byte          `json:"prev_hash" db:"prev_hash"`
	Hash      []byte          `json:"hash" db:"hash"`
}

func photoFiles(uid string) []string {
	return []string{"photos/" + uid + "/thumb.jpg", "photos/" + uid + "/full.jpg"}
}

func avatarFile(uid string) string { return "avatars/" + uid + ".jpg" }

// Summary is what an operator is told; numbers only.
type Summary struct {
	Members, Listings, Photos, Conversations, Deals int
	// Photos whose files are missing.
	MissingPhotos int
	// The community was already here and nothing was changed.
	AlreadyPresent bool
}
