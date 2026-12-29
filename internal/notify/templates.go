// Package notify turns domain events into notifications: it enqueues them in
// the outbox, renders templates in the recipient's language and hands the
// result to a Notifier (the Telegram bot, or the dev sink).
package notify

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strings"
)

// Template names. Each has a body and a "<name>.button" label in every
// language, and a button path built by its Spec.
const (
	MemberPending    = "member_pending"
	MemberApproved   = "member_approved"
	MemberWarned     = "member_warned"
	WarningWithdrawn = "warning_withdrawn"
	MemberSuspended  = "member_suspended" // also a refused request to join
	NewMessage       = "new_message"
	NewOffer         = "new_offer"
	OfferAccepted    = "offer_accepted" // to the offer's author

	DealReservedBuyer  = "deal_reserved_buyer"
	DealReservedSeller = "deal_reserved_seller"
	DealCancelled      = "deal_cancelled"
	DealConfirmSeller  = "deal_confirm_seller" // to the buyer: the seller handed the item over
	DealConfirmBuyer   = "deal_confirm_buyer"  // to the seller: the buyer received it
	ListingAvailable   = "listing_available"
	ReviewRequest      = "review_request"
	BotWelcome         = "bot_welcome" // the reply to /start

	ReportNew     = "report_new"
	ListingHidden = "listing_hidden"

	OwnershipOffer    = "ownership_offer"    // to a member: the owner offers them the role
	OwnershipAccepted = "ownership_accepted" // to the previous owner
	OwnershipDeclined = "ownership_declined"

	SuspiciousActivity = "suspicious_activity"

	LeadClaim       = "lead_claim"     // to the owner: another server says it is the main one
	AccountBanned   = "account_banned" // the last one: a banned person gets nothing after it
	AccountUnbanned = "account_unbanned"
	DeletionRequest = "deletion_request" // to the instance admins: a banned person asks to be erased
	AccountClosing  = "account_closing"  // to the person who asked to delete the account

	AccountHeld    = "account_held"    // to them: an unresolved report puts it off
	ReportedLeaves = "reported_leaves" // to moderators and instance admins
	BackupNotice   = "backup_notice"   // to those who are in the member list but not active
	BackupAsk      = "backup_ask"      // to a member: may the backup server read their data
)

// Spec describes a template: its sample data (used by tests to render every
// template in every language) and the in-app path of its button.
type Spec struct {
	Sample func() map[string]any
	Path   func(data map[string]any) string
}

// Specs lists every template. Adding a template means adding it here and to
// every language file; TestEveryTemplateRendersInEveryLanguage enforces it.
var Specs = map[string]Spec{
	MemberPending: {
		Sample: func() map[string]any {
			return map[string]any{"Member": "Fyodor", "Community": "Old Friends", "CommunityID": 7}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/communities/%v?tab=members", d["CommunityID"]) },
	},
	MemberApproved: {
		Sample: func() map[string]any { return map[string]any{"Community": "Old Friends", "CommunityID": 7} },
		Path:   func(d map[string]any) string { return fmt.Sprintf("/communities/%v", d["CommunityID"]) },
	},
	MemberWarned: {
		Sample: func() map[string]any {
			return map[string]any{"Community": "Old Friends", "Reason": "Did not show up twice"}
		},
		Path: func(map[string]any) string { return "/settings" },
	},
	WarningWithdrawn: {
		Sample: func() map[string]any { return map[string]any{"Community": "", "Reason": "Did not show up twice"} },
		Path:   func(map[string]any) string { return "/settings" },
	},
	MemberSuspended: {
		Sample: func() map[string]any {
			return map[string]any{"Community": "Old Friends", "How": "suspended", "Reason": "Did not show up twice"}
		},
		Path: func(map[string]any) string { return "/privacy" }, // whom to write to
	},
	NewMessage: {
		Sample: func() map[string]any {
			return map[string]any{"From": "buyer", "Listing": "Oak chairs", "Preview": "Is it still available?", "ConversationID": 3}
		},
		Path: conversationPath,
	},
	NewOffer: {
		Sample: func() map[string]any {
			return map[string]any{"From": "seller", "Listing": "Oak chairs", "Amount": "3500 RUB", "Preview": "", "ConversationID": 3}
		},
		Path: conversationPath,
	},
	OfferAccepted: {
		Sample: func() map[string]any {
			return map[string]any{"From": "buyer", "Listing": "Oak chairs", "Amount": "3500 RUB", "ConversationID": 3}
		},
		Path: conversationPath,
	},
	AccountBanned: {
		Sample: func() map[string]any { return map[string]any{"Reason": "Asked for prepayment"} },
		Path:   func(map[string]any) string { return "/privacy" },
	},
	DeletionRequest: {
		Sample: func() map[string]any { return map[string]any{"Member": "Fyodor"} },
		Path:   func(map[string]any) string { return "/settings" },
	},
	AccountUnbanned: {
		Sample: func() map[string]any { return map[string]any{} },
		Path:   func(map[string]any) string { return "/" },
	},
	AccountClosing: {
		Sample: func() map[string]any { return map[string]any{"Date": "2026-12-31"} },
		Path:   func(map[string]any) string { return "/" },
	},
	AccountHeld: {
		Sample: func() map[string]any { return map[string]any{"Date": "2027-01-30"} },
		Path:   func(map[string]any) string { return "/" },
	},
	ReportedLeaves: {
		Sample: func() map[string]any {
			return map[string]any{"Member": "Fyodor", "Community": "Maple House", "CommunityID": 7, "Count": 2, "Date": "2026-12-31", "Held": true}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/communities/%v?tab=moderation", d["CommunityID"]) },
	},
	BackupNotice: {
		Sample: func() map[string]any { return map[string]any{"Community": "Old Friends", "Server": "Bob's server"} },
		Path:   func(map[string]any) string { return "/privacy" },
	},
	BackupAsk: {
		Sample: func() map[string]any {
			return map[string]any{"Community": "Old Friends", "CommunityID": 7, "Server": "Bob's server"}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/communities/%v?tab=backups", d["CommunityID"]) },
	},
}

func conversationPath(d map[string]any) string {
	return fmt.Sprintf("/conversations/%v", d["ConversationID"])
}

func dealPath(d map[string]any) string { return fmt.Sprintf("/deals/%v", d["DealID"]) }

func init() {
	reserved := func() map[string]any {
		return map[string]any{"Counterpart": "Boris", "Listing": "Oak chairs", "DealID": 9, "ContactName": "@boris", "ContactURL": "https://t.me/boris",
			"Price": "90.00 EUR", "PriceBefore": "80.00 EUR"}
	}
	Specs[DealReservedBuyer] = Spec{Sample: reserved, Path: dealPath}
	Specs[DealReservedSeller] = Spec{Sample: reserved, Path: dealPath}
	Specs[DealCancelled] = Spec{Sample: func() map[string]any {
		return map[string]any{"Counterpart": "Clara", "Listing": "Oak chairs", "DealID": 9}
	}, Path: dealPath}
	confirm := func() map[string]any {
		return map[string]any{"Counterpart": "Boris", "Listing": "Oak chairs", "DealID": 9}
	}
	Specs[DealConfirmSeller] = Spec{Sample: confirm, Path: dealPath}
	Specs[DealConfirmBuyer] = Spec{Sample: confirm, Path: dealPath}
	Specs[ListingAvailable] = Spec{
		Sample: func() map[string]any { return map[string]any{"Listing": "Oak chairs", "ListingID": 5} },
		Path:   func(d map[string]any) string { return fmt.Sprintf("/listings/%v", d["ListingID"]) },
	}
	Specs[ReportNew] = Spec{
		Sample: func() map[string]any {
			return map[string]any{"Community": "Maple House", "CommunityID": 7, "Target": "«Oak chairs»", "Reason": "Looks like a scam"}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/communities/%v?tab=moderation", d["CommunityID"]) },
	}
	Specs[LeadClaim] = Spec{
		Sample: func() map[string]any {
			return map[string]any{"Community": "Maple House", "CommunityID": 7, "Server": "Bob's server"}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/communities/%v?tab=backups", d["CommunityID"]) },
	}
	communityPath := func(d map[string]any) string { return fmt.Sprintf("/communities/%v", d["CommunityID"]) }
	Specs[OwnershipOffer] = Spec{
		Sample: func() map[string]any { return map[string]any{"Community": "Maple House", "CommunityID": 7} },
		Path:   communityPath,
	}
	answered := func() map[string]any {
		return map[string]any{"Community": "Maple House", "CommunityID": 7, "Member": "Boris"}
	}
	Specs[OwnershipAccepted] = Spec{Sample: answered, Path: communityPath}
	Specs[OwnershipDeclined] = Spec{Sample: answered, Path: communityPath}
	Specs[SuspiciousActivity] = Spec{
		Sample: func() map[string]any {
			return map[string]any{"Member": "Anna K.", "MemberID": 12, "Community": "Maple House", "Count": 150}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/users/%v", d["MemberID"]) },
	}
	Specs[ListingHidden] = Spec{
		Sample: func() map[string]any {
			return map[string]any{"Listing": "Oak chairs", "ListingID": 5, "Community": "Maple House", "Reason": "Looks like a scam"}
		},
		Path: func(d map[string]any) string { return fmt.Sprintf("/listings/%v", d["ListingID"]) },
	}
	Specs[BotWelcome] = Spec{
		Sample: func() map[string]any { return map[string]any{"InviteCode": "abcdefghijklmnop"} },
		Path: func(d map[string]any) string {
			if code, ok := d["InviteCode"].(string); ok && code != "" {
				return "/join/" + code
			}
			return "/"
		},
	}
	Specs[ReviewRequest] = Spec{Sample: func() map[string]any {
		return map[string]any{"Counterpart": "Clara", "Listing": "Oak chairs", "DealID": 9}
	}, Path: dealPath}
}

// trustURLs marks *URL fields as safe links after checking them: html/template
// would otherwise replace tg:// (Telegram mentions by id) with "#ZgotmplZ".
// Only Telegram profile links are allowed.
func trustURLs(data map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
		if !strings.HasSuffix(k, "URL") {
			continue
		}
		s, ok := v.(string)
		if !ok || (!strings.HasPrefix(s, "https://t.me/") && !strings.HasPrefix(s, "tg://user?id=")) {
			return nil, fmt.Errorf("field %s: not a Telegram link", k)
		}
		out[k] = template.URL(s) //nolint:gosec // checked above: Telegram links only
	}
	return out, nil
}

// Languages with templates; anything else falls back to English.
var Languages = []string{"en", "ru"}

//go:embed templates/*.tmpl
var files embed.FS

// html/template escapes user-provided names; its output is valid for
// Telegram's HTML parse mode (which accepts numeric entities).
var sets = func() map[string]*template.Template {
	out := map[string]*template.Template{}
	for _, lang := range Languages {
		out[lang] = template.Must(template.New(lang).Option("missingkey=error").ParseFS(files, "templates/"+lang+".tmpl"))
	}
	return out
}()

// Rendered is a notification ready to send.
type Rendered struct {
	Text       string // HTML subset: <b>, <i>, <a>
	ButtonText string
	ButtonPath string // in-app path; the bot turns it into a link
}

// Render renders template name in lang (English if lang is unknown).
func Render(lang, name string, data map[string]any) (Rendered, error) {
	spec, ok := Specs[name]
	if !ok {
		return Rendered{}, fmt.Errorf("unknown template %q", name)
	}
	set, ok := sets[lang]
	if !ok {
		set = sets["en"]
	}
	data, err := trustURLs(data)
	if err != nil {
		return Rendered{}, fmt.Errorf("render %s: %w", name, err)
	}
	var text, button bytes.Buffer
	if err := set.ExecuteTemplate(&text, name, data); err != nil {
		return Rendered{}, fmt.Errorf("render %s/%s: %w", lang, name, err)
	}
	if err := set.ExecuteTemplate(&button, name+".button", data); err != nil {
		return Rendered{}, fmt.Errorf("render %s/%s.button: %w", lang, name, err)
	}
	return Rendered{Text: strings.TrimSpace(text.String()), ButtonText: strings.TrimSpace(button.String()), ButtonPath: spec.Path(data)}, nil
}
