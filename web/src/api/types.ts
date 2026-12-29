// Shapes of /api/v1 responses (see internal/api).

export interface Me {
  id: number
  tg_id: number
  tg_username: string | null
  display_name: string
  name_custom: boolean
  avatar_url: string | null
  avatar_consent: boolean
  has_telegram_photo: boolean
  preferred_currency: string | null
  language: 'ru' | 'en'
  mark_opt_out?: boolean // no "experienced member" mark, please
  bot_started: boolean
  is_admin: boolean
  created_at: string
  delete_at?: string // the account waits to be erased
  delete_held_until?: string // put off by an unresolved report
  delete_latest_at?: string // unresolved reports can put it off until then
  banned?: { reason: string; since: string } // only the account itself can be used
}

export interface Session {
  token: string
  expires_at: string
  user: Me
}

// One unit of base costs rates[code] units of code; decimals as strings.
export interface FxRates {
  base: string
  rates: Record<string, string>
  as_of: string | null
}

export interface PublicConfig {
  telegram_bot_username?: string
  dev: boolean
  version?: string
  federation?: boolean // communities can have backup servers here
  admin_name?: string
  admin_contact?: string // an e-mail address or an https link
  chat_retention_days?: number
  ban_retention_days?: number
}


export interface DevUser {
  tg_id: number
  display_name: string
  username?: string
  language: 'ru' | 'en'
}

export type MePatch = Partial<Pick<Me, 'preferred_currency' | 'language' | 'display_name' | 'avatar_consent' | 'mark_opt_out'>>

// Trust card: always shown, even when the identity is hidden (DESIGN §2).
export interface Trust {
  deals: number // completed and confirmed by both sides, as seller or buyer
  experienced?: boolean // the mark; only next to a listing, in a chat and in a deal
  auto_deals: number // completed by timeout on one side's word
  met_deals?: number // of deals: confirmed by the code at the hand-over
  cancelled: number // reservations the person cancelled…
  reservations: number // …out of all they were a party to
  tenure: { community: string; since: string } | null // earliest membership in a community shared with the viewer
  listings: number // active or reserved
  positive: number
  negative: number
  rating: number | null // % positive; null without reviews
  since: string
  newcomer: boolean
  // Vouching: numbers only, never who (DESIGN §2).
  voucher: { deals: number; rating: number | null } | null // null for founders
  invitees: { count: number; deals: number; violations: number }
}

// Someone other than the caller: name and avatar are null until a deal, unless
// the caller moderates them, invited them or was invited by them.
export interface Person {
  id: number
  display_name: string | null
  avatar_url: string | null
  trust?: Trust
}

export type Role = 'member' | 'moderator' | 'owner'
export type MemberStatus = 'pending' | 'active' | 'suspended'
export type InvitePolicy = 'members' | 'moderators' | 'approval'

export interface MembershipInfo {
  role: Role
  status: MemberStatus
  joined_at: string
}

export interface Community {
  id: number
  slug: string
  title: string
  description: string
  invite_policy: InvitePolicy
  invite_quota: boolean
  member_count: number
  created_at: string
  membership: MembershipInfo | null
  // The caller's invite quota; absent when none applies to them.
  invites?: { allowance: number; used: number; left: number; next_at: string | null }
  moved?: boolean // another server leads it; read-only here
  // The owner's role is offered to somebody; only its two sides see it.
  ownership_offer?: { user_id: number; display_name: string; expires_at: string }
}

export interface Member {
  user_id: number
  display_name: string
  avatar_url: string | null
  role: Role
  status: MemberStatus
  invited_by: number | null
  invite_uid: string | null // the invite they came by; null: unknown
  joined_at: string
}

export type InviteState = 'active' | 'expired' | 'used_up' | 'revoked'

export interface Invite {
  code: string
  uid: string // shown in the member tree; unlike the code, it admits nobody
  community_id: number
  created_by: number
  creator_name: string
  created_at: string
  expires_at: string
  max_uses: number
  uses: number
  revoked_at: string | null
  state: InviteState
}

export interface InvitePreview {
  code: string
  community: { id: number; title: string; description: string; member_count: number; requires_approval: boolean }
  inviter_name: string
  expires_at: string
  membership: MembershipInfo | null
  backups?: string[] // servers that get the member list, too
}

export type PriceType = 'fixed' | 'negotiable' | 'free'
export type Visibility = 'communities' | 'instance'
export type ListingStatus = 'draft' | 'active' | 'reserved' | 'sold' | 'archived' | 'hidden'

export interface Listing {
  id: number
  title: string
  description: string
  category: string
  condition: string
  price_type: PriceType
  price_amount: string | null // decimal string, never parsed into a float for arithmetic
  currency: string | null
  visibility: Visibility
  status: ListingStatus
  created_at: string
  updated_at: string
  bumped_at: string
  published_at?: string | null // the first time; null for a draft that never was
  seller: Person
  favorite: boolean
  is_mine: boolean
  communities?: { id: number; title: string }[]
  cover_url: string | null
  photos?: Photo[]
  conversation_id?: number // the caller's chat about this listing, if any
  deal_id?: number // the caller's reserved or completed deal on it
  waitlisted?: boolean
  own_photos?: boolean // "photos taken by the seller" badge (detail only)
  price_history?: PastPrice[] // earlier published prices, oldest first (detail only)
}

export interface PastPrice {
  price_type: PriceType
  price_amount: string | null
  currency: string | null
  replaced_at: string
}

export interface ListingPage {
  listings: Listing[]
  next_cursor: string | null
}

export interface ListingInput {
  title: string
  description: string
  category: string
  condition: string
  price_type: PriceType
  price_amount?: string
  currency?: string
  visibility: Visibility
  community_ids?: number[]
  status?: 'draft' | 'active' | 'archived'
}

export interface Photo {
  id: number
  width: number
  height: number
  thumb_url: string // signed per viewer, valid for an hour or two
  full_url: string
}

export interface ChatMessage {
  id: number
  author_id: number
  mine: boolean
  body: string
  offer_amount: string | null // decimal string in the listing's currency
  created_at: string
  read_at: string | null
  accepted_at?: string | null // an offer the other side agreed to
  erased?: boolean // the text went with its author's account
  warnings?: SafetyWarning[] // only on the counterpart's messages
}

export type SafetyWarning = 'link' | 'card' | 'prepayment' | 'phone' | 'messenger'

export interface Conversation {
  id: number
  listing: {
    id: number
    title: string
    status: ListingStatus
    price_type: PriceType
    price_amount: string | null
    currency: string | null
    cover_url: string | null
  }
  counterpart: Person
  role: 'buyer' | 'seller'
  last_message: { body: string; offer_amount: string | null; mine: boolean }
  unread: number
  last_message_at: string
  buyer_id: number
  deal_id?: number
  closed?: boolean // the other side has no account any more
  agreed_amount?: string // the accepted offer, unless a newer one follows
}

export type DealStatus = 'reserved' | 'completed' | 'cancelled'

export interface Deal {
  id: number
  status: DealStatus
  created_at: string
  closed_at: string | null
  agreed_price: string | null
  accepted_price?: string // agreed on in the chat; only if the seller reserved at another price
  consent_price?: string // the most the buyer had consented to; only if the price is above it
  free_cancel_until?: string // until then a cancellation by the buyer counts as the seller's
  cancelled_for_price?: boolean
  handover_code?: string // the buyer's: shown to the seller at the hand-over
  code_works?: boolean // the deal can be completed by the code
  met?: boolean // it was
  currency: string | null
  role: 'buyer' | 'seller'
  // Two-sided confirmation of the hand-over (DESIGN §3 step 6).
  seller_confirmed_at: string | null
  buyer_confirmed_at: string | null
  auto_completed: boolean
  autoconfirm_at: string | null // while only one side has confirmed
  cancelled_by_me: boolean
  listing: { id: number; title: string; status: ListingStatus; cover_url: string | null }
  counterpart: Person
  counterpart_experienced?: boolean // the mark
  contact: { name: string; username: string | null; link: string } | null
  conversation_id: number | null
  reviews: { author_id: number; positive: boolean; text: string; created_at: string }[]
}

export interface Profile {
  id: number
  display_name: string | null
  avatar_url: string | null
  trust: Trust
  member_since: string
  banned: boolean
  deals_as_seller: number
  deals_as_buyer: number
  positive: number
  negative: number
  reviews: {
    author: Person
    author_was: 'buyer' | 'seller'
    listing: string
    positive: boolean
    text: string
    created_at: string
  }[]
}

export interface Report {
  id: number
  target_type: 'listing' | 'user'
  target_id: number
  reason: string
  status: 'open' | 'actioned' | 'dismissed'
  created_at: string
  resolved_at: string | null
  reporter: Person
  resolver_name: string | null
  listing: { title: string; status: ListingStatus; seller_id: number; seller_name: string } | null
  user: { name: string } | null
  member_status: MemberStatus | null
  member_role: Role | null
  photo_matches: { listing_id: number; title: string; seller_id: number; seller_name: string | null; distance: number }[]
}

export type JournalAction = 'listing_hidden' | 'member_suspended' | 'member_reinstated' | 'member_warned' | 'member_banned' | 'member_unbanned' | 'report_dismissed'

// A moderation journal entry: numbers about the target, never who.
export interface JournalEntry {
  id: number
  action: JournalAction
  reason: string
  target: { kind: 'listing' | 'member'; deals: number; rating: number | null; since: string; invitees: number }
  created_at: string
  hash: string
}

export interface Journal {
  verified: boolean
  entries: JournalEntry[]
}

// A banned person's request to erase the account.
export interface DeletionRequest {
  message: string
  created_at: string
  refused_at: string | null
  refusal: string
}

export interface WaitingDeletion {
  user_id: number
  display_name: string
  message: string
  created_at: string
  banned_at: string
  ban_reason: string
  open_reports: number // about the person or their listings
}

export interface Warning {
  id: number
  reason: string
  community: string | null // null: on the whole server
  created_at: string
  withdrawable: boolean
}

export interface Warnings {
  warnings: Warning[]
  can_warn_in: { id: number; title: string }[]
  can_warn_on_server: boolean
}

// Why somebody has the "experienced member" mark or not; for instance admins.
export interface Mark {
  marked: boolean
  opted_out: boolean
  total: number
  threshold: number
  points: Record<string, number>
}
