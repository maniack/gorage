# gorage — design

A "garage sale" marketplace for closed communities: neighbours and trusted people list things they no longer need; other members buy them, take them for free, or negotiate a price.

Status: agreed design. Change only with the owner's agreement. The implementation plan is in [PLAN.md](PLAN.md).

## 1. Goals and non-goals

**Goals**
- Multiple independent communities (a building, a neighbourhood, a group of friends); a person may belong to several.
- Invite-only access with a visible invitation chain.
- A simple lifecycle: list → negotiate → reserve → hand over → review.
- Equally usable from a phone browser and from inside Telegram (Mini App).
- The whole feature set can be run and checked **locally** (§12).

**Non-goals (for now)**
- In-app payments, escrow, delivery. People settle money and hand-over themselves.
- A public storefront or search-engine indexing. Everything is visible to members only.
- Timed auctions.

## 2. Roles and trust model

| Role | Can |
|---|---|
| Member | See listings visible to them, post own listings, message sellers, reserve, review, report, invite (if the community allows) |
| Moderator | + hide listings, suspend members, resolve reports, approve pending members |
| Owner | + community settings, appoint moderators, hand the role over |
| Instance admin | Create communities, global bans. Configured by Telegram ID (`--admin-tg-ids`) |

**Handing the owner's role over.** A community has exactly one owner. The owner offers the role to an active member; nothing changes until that person accepts. The offer is open for 7 days, one at a time, and can be withdrawn or declined; only its two sides see it. The previous owner stays as a moderator and a rescuer (FEDERATION §2), and the new owner may remove both. The invitation tree does not change. There is no way to replace an owner who has disappeared: that would be taking a community over without its owner's consent.

**Invites**
- An invite link with expiry and max uses: `https://t.me/<bot>?startapp=inv_<code>` (opens the Mini App) or `https://<host>/join/<code>` (web).
- A membership stores `invited_by`; together they form an **invitation tree** per community.
- It also stores which invite the person came by, and the tree groups people under it. The tree shows the invite's `uid`, a random number that admits nobody; the code never leaves the invite list. Unknown for restored communities and for some who joined before this was recorded. An ordinary member does not see by which invite their inviter came.
- A moderator can suspend a member **together with the subtree** they brought in — the main defence against "I'll invite anyone".
- A moderator can also suspend **everyone who came by one invite**, together with the people they brought in; the invite is revoked. The rules are the same as for the subtree. The journal gets an entry for each person at the top of a suspended chain.
- Community `invite_policy`: `members` (any member can invite) | `moderators` (only moderators) | `approval` (any member can invite, the invitee waits for a moderator).

**Vouching and invite quota (owner's decision: a fair closed club).** An invite is a guarantee given by the inviter:
- The trust card (below) shows, without names, the person's **voucher** — their inviter's completed deals and rating — and their **invitees**: how many people they brought in, those people's completed deals and **violations** (invitees banned on the instance, suspended after having been active, or whose listings moderators hid). Only the nearest level of the tree counts, so long chains of fakes cannot inflate it, and a fraudster hurts first of all their voucher. The voucher shown is the inviter in a community the viewer shares; with several, the one with most deals. Founders have no voucher.
- A community owner may turn on an **invite quota** (off by default). It applies only once the community has at least `--invite-quota-free-members` (default 50) active members, so a new community can grow freely; owners and moderators are exempt.
- Under the quota a member may bring in, within a rolling window (`--invite-quota-window`, default 30 days), `min(cap, base + bonus)` people (`--invite-quota-base` 3, `--invite-quota-cap` 10). The **bonus** is +1 per positive review the member received in the window — as a seller or as a buyer — counting each author once per window and ignoring authors with a direct invite link to the member (either direction, any community), so that two friends cannot farm it.
- The quota is spent when someone joins through the member's invite, not when a link is created; an invite whose creator has no quota left is unusable like an expired one, and creating a link with nothing left is refused. If one of the member's invitees was banned on the instance or suspended after having been active within `--invite-penalty` (default 30 days), the member's quota is 0 for that time.

**Reputation:** reviews after a completed deal (👍/👎 + text), counters of completed deals as seller and as buyer. A user's reviews are visible to anyone who shares at least one community with them.

**Identity and anti-scraping (owner's decision).** A member must not be able to collect the community's personal data by walking listings, nor find someone's Telegram account by name and photo before a deal:
- A person's **name and avatar** are visible only to: themselves; instance admins (name only); moderators/owners of a community the person belongs to; the person who invited them and the people they invited; the other side of a `reserved` or `completed` deal. Everyone else sees a role ("Seller", "Buyer", "Member") and a **trust card**: completed deals, active listings, rating from reviews, time on the service, "newcomer" (account younger than 14 days) and "no deals yet" marks. This applies to listings, feeds, profiles, reviews, conversations and notifications sent before a deal.
- The in-app **display name** defaults to the Telegram first name plus the initial of the last name ("Anna K."), is editable, and once edited is never overwritten from Telegram. The Telegram photo is **not** shown by default; with the user's explicit consent the server copies it (from `https://t.me/` only) and serves it like listing photos — clients never receive a Telegram URL.
- Ordinary members see in a community only themselves, their inviter and their own invitees; the whole invitation tree is for moderators.
- Per-user **rate limits** on reading listings, profiles and member lists (per process; default 120/min with a burst of 60, `--read-rate`, `--read-burst`; 429 `rate_limited` with `Retry-After`; the SPA retries reads quietly). A member who opens `--scrape-threshold` (default 150) distinct listings or profiles within an hour is reported to their communities' moderators as possible scraping (`suspicious_activity`, once a day per moderator); own listings and profile do not count. Admins are exempt.
- **Chat safety hints:** messages containing links, payment details (card numbers, "prepayment"), phone numbers or invitations to move to Telegram/WhatsApp before a reservation are marked for the recipient with a warning (`warnings` on the counterpart's messages, computed on read, never stored or blocking; phone/messenger hints stop once a deal exists).

**Personal data rights (owner's decision).**
- **Export:** a member downloads their own data as an archive: JSON and their photos. Other people's names stay hidden by the usual rules.
- **Deleting a listing:** without deals, everything goes (photos, prices, chats). With a deal, the description and photos go; the deal and the title stay for the other side, and the chat with the buyer of a completed deal. The title also stays if moderators hid the listing, since that counts as a violation. A listing that is reserved or has an open report cannot be deleted (409).
- **Deleting an account:** the member chooses a delay of 7, 14 or 30 days. The account is hidden at once and can be restored until then. After that the profile, the link to Telegram, photos, sessions, favourites and listings are erased. The other side's deals and reviews keep a nameless "Member". The text of their messages is erased; offered amounts stay. Until the day comes the account can only be restored, exported or signed out of (403 `account_closing` otherwise). An owner first hands the community over (409 `owns_community`), unless nobody else is active in it: then it is deleted too. Open reservations are closed first (409 `open_deals`). Reviews about the person go; those they wrote stay. The deletion reaches connected backups with the next copy, even when no rescue key is left.
- **Banned people**, and those suspended in a community, cannot evade it by deleting the account: a keyed hash of the Telegram id is kept for a year (Telegram ids are few enough to try them all against a plain hash). It is still personal data, so it has a retention period, a server setting.
- **Unresolved reports** put a due erasure off until they are resolved, for at most 30 days. The person is told when asking for the deletion and when it is put off; the moderators concerned and the instance admins at both moments, and when a new report comes in between.
- **A banned person** can sign in only to their account: the reason, the export, and a request for deletion. An instance admin approves it (the next hourly job erases) or refuses with a reason, so that a fraudster cannot remove the traces. An erasure scheduled before the ban becomes such a request.
- **Old chats** are erased a year after the listing was closed; the period is a server setting.
- The administrator's name and contact are server settings, shown on `/privacy`.
- **Backups:** everybody in the member list is told when a backup server is connected (those who are not active only once), and newcomers before they join. Whoever objects can delete the account.

**Experienced members (owner's decision).** A daily job scores everybody (`internal/store/trust_mark.go`) and marks those above a threshold. The weights and the threshold are server settings and are not published; the policy says what counts.
- Per different partner, not per deal; people related by an invitation do not count for each other. Penalties lose half of their weight in 180 days.
- Nobody has the mark in the first 14 days, while they are marked as having joined recently.
- A change of the mark waits 3–9 random days, so that nobody can tell which deed caused it. A ban or a suspension takes it away at once; it has to be earned anew.
- A member can switch the mark off; it goes at once and nothing is calculated. An instance admin sees the points of others by reason (`GET /users/{id}/mark`), to answer when asked: the person has a right to that.
- Shown only next to a listing, in a chat and in a deal, never to its holder. It gives no privileges, or it would become a decision about people that must be explained in full.
- **Warnings** by moderators (or an instance admin, for the whole server) block nothing and only count against the score. They need a reason, go to the person and the journal, and can be taken back.
- A member may switch their own mark off. Then they do not see the marks of others either (owner's decision, `markShown` in SQL); trust cards stay. The administrator still sees the calculation, to be able to answer.

## 3. Core scenarios

1. **Join.** Open an invite link → sign in with Telegram → become a member (or wait for approval).
2. **List an item.** Photos (up to 10), title, description, category, condition, price: fixed / negotiable / free, **in any currency**. The seller chooses **visibility** (editable later):
   - `communities` — only in the selected communities of the seller (default: all of them);
   - `instance` — to members of every community on this instance.
3. **Browse.** Feed per community (and an "everything I can see" feed), filters (category, price range, free only), full-text search, favourites.
4. **Negotiate.** The buyer taps "I want it" (or "I offer N"). A **conversation** about the listing is created and the seller is notified. Before a reservation, messaging happens **only inside the app**; Telegram contacts are not disclosed. Either side may make an offer (the seller's is a counter-offer), and the other side may **accept** the last one while the listing is active. A newer offer reopens the negotiation; so does a change of the listing's currency. The accepted price is what the reservation starts from; the seller can still correct it there, and the buyer is then warned in the notification and on the deal page. The author of an offer is notified when it is accepted. The counterpart is notified about the first unread message and about every offer, not about every line of a chat.
5. **Reserve.** The seller picks a buyer from the conversations → listing becomes `reserved`; others see "reserved" and may join a **waitlist**. At this point both sides **receive each other's direct contact** (§8). The conversation stays available.
6. **Complete.** When they meet, the buyer shows a **hand-over code** (a QR code and six digits) once they have the item; the seller scans or types it, and that confirms for both. The QR code holds a link that only fills the code in. Five wrong codes turn it off. Such deals are counted on trust cards as confirmed in person. The code is optional; otherwise both sides confirm the hand-over — the seller "handed over", the buyer "received", in any order; the other side is asked to confirm. When both have, the deal is `completed`, the listing `sold`, and both are asked to leave a review. If only one side confirmed, the deal completes by itself after `--deal-autoconfirm` (default 7 days) and is marked **auto-completed**: it closes the listing and allows reviews, but counts as a deal on trust cards only when both confirmed (auto-completed ones are shown separately). Either side may cancel a reservation until it is completed; the deal records who cancelled. The listing returns to `active`, the other side and the waitlist are notified (the waitlist is then cleared). While a listing is reserved or sold its content (title, description, category, condition, price, currency, photos, visibility) cannot be edited — the deal's agreed price is what counts.
7. **Moderate.** Report a listing or member → a moderator hides the listing / suspends the member (optionally with the subtree) / dismisses the report.

**Transparency without personal data (owner's decision).**
- **Moderation journal** per community, readable by its active members: date, action (listing hidden, member suspended — with or without their invitees —, member reinstated, member warned, member banned on the server or that ban lifted, report dismissed), the moderator's stated reason, and the target's trust numbers at that moment (e.g. "a member with 0 deals, 3 weeks on the service") — never names, listing titles or photos. Entries form a **hash chain** (each stores the SHA-256 of its content and of the previous entry), so history cannot be rewritten unnoticed; `GET /communities/{id}/journal` reports whether the chain verifies, and a daily background job checks every community (§10.3).
- **"Photos taken by the seller"** badge on a listing: every photo had EXIF, all from the same camera, and none is a near-duplicate (perceptual hash) of a photo in another seller's listing.
- **Tenure in the community** on the trust card: "in Maple House since March 2026" — the earliest membership among communities shared with the viewer (community titles are not personal data).
- **Cancellations** on the trust card: reservations cancelled by the person out of all their reservations as a party. If the seller reserved above what the buyer had consented to, a cancellation by the buyer within 3 days, before they confirm receipt, counts as the **seller's**. Consent is the last offer either side accepted (a newer unanswered offer does not void it) or else the asking price as of the buyer's last message, or the buyer's own later offer if that is higher.

## 4. Data model

```
users            id, tg_id (unique), tg_username, display_name, name_custom bool,
                 tg_photo_url (private), avatar_consent bool, avatar_key,
                 preferred_currency (null until chosen), language, bot_started bool, created_at, banned_at
sessions         id, user_id, token_hash (unique), created_at, expires_at, last_seen_at
communities      id, slug (unique), title, description, invite_policy, invite_quota bool, created_by, created_at
memberships      community_id, user_id, role (member|moderator|owner),
                 status (pending|active|suspended), invited_by → users null,
                 invite_uid → invites(uid) null, joined_at, suspended_at null
                 pk(community_id, user_id)
ownership_transfers  id, community_id, from_user_id, to_user_id, offered_at, expires_at,
                 accepted_at null (unanswered: one per community)
invites          code (pk, secret), uid (unique, public), community_id, created_by, expires_at, max_uses, uses, revoked_at

listings         id, seller_id, title, description, category,
                 condition (new|like_new|good|fair|for_parts),
                 price_type (fixed|negotiable|free), price_amount numeric null, currency char(3) null,
                 visibility (communities|instance),
                 status (draft|active|reserved|sold|archived|hidden),
                 search tsvector (generated), created_at, updated_at, bumped_at,
                 published_at null (the first time), deleted_at null, price_was_shown (drafts: the current price was published before)
listing_price_history  id, listing_id, price_type, price_amount, currency, replaced_at, shown
                 (prices the seller has changed; the current one is in listings)
listing_communities  listing_id, community_id                 pk(listing_id, community_id)
listing_photos   id, listing_id, position, blob_key, width, height, created_at,
                 phash, had_exif, camera, taken_at (anti-fraud, no GPS)

conversations    id, listing_id, buyer_id, created_at, last_message_at
                 unique(listing_id, buyer_id)
messages         id, conversation_id, author_id, body, offer_amount numeric null,
                 created_at, read_at, accepted_at (offers), erased_at (the author's account is gone)
erased_bans      hash (HMAC of the Telegram id), community_id null (the whole server), created_at
waitlist         listing_id, user_id, created_at                pk(listing_id, user_id)

deals            id, listing_id, buyer_id, agreed_price numeric null, accepted_price null (in the chat), currency char(3) null,
                 status (reserved|completed|cancelled), created_at, closed_at,
                 seller_confirmed_at, buyer_confirmed_at, auto_completed bool, cancelled_by → users null
                 unique(listing_id) where status = 'reserved'
reviews          deal_id, author_id, target_id, positive bool, text, created_at
                 pk(deal_id, author_id)
favorites        user_id, listing_id                             pk(user_id, listing_id)
reports          id, reporter_id, target_type (listing|user), target_id,
                 community_id, reason, status (open|actioned|dismissed), resolved_by, resolved_at, created_at
mod_journal      id, community_id, action, reason, target jsonb (trust numbers, no names), created_at,
                 prev_hash bytea, hash bytea        hash = sha256(prev_hash || canonical content)

fx_rates         base char(3), quote char(3), rate numeric, fetched_at   pk(base, quote)
tg_updates       update_id (pk), payload jsonb, received_at, processed_at, attempts, last_error
outbox           id, kind, payload jsonb, dedupe_key (unique), attempts,
                 next_attempt_at, lease_until, lease_token, last_error, done_at, created_at
job_runs         job, fire_time, claimed_by, claimed_at          pk(job, fire_time)
```

Categories are a fixed, code-defined list (with localized names in the SPA).

Invariants:
- At most one `reserved` deal per listing (partial unique index).
- A `visibility=communities` listing is visible only to active members of at least one of its `listing_communities`; a `visibility=instance` listing is visible to any user with at least one active membership. `hidden` listings are visible only to the seller and to moderators of its communities.
- A user may open a conversation only on a listing they can see and that is not their own.
- A counterpart's contact is revealed only while a deal between the two is `reserved` or `completed`.
- Money and rates are `numeric` in the DB and a decimal type in Go (never `float64`); amounts travel as strings in JSON.
- All instants are UTC `timestamptz`.
- Visibility checks live in SQL (one shared predicate), not in post-fetch filtering.

## 5. Authentication

Two Telegram entry points, both verified on the backend with the bot token, compared with `hmac.Equal`, and rejected if `auth_date` is older than a configured TTL (default 24 h):

| From | Payload | Secret |
|---|---|---|
| Web (Telegram Login Widget) | `id, first_name, username, photo_url, auth_date, hash` | `SHA256(bot_token)` |
| Mini App | `initData` query string | `HMAC_SHA256(key="WebAppData", bot_token)` |

The Login Widget runs in redirect mode (`data-auth-url` → `/signin?…`, the SPA posts the query fields as is): its callback mode turns `data-onauth` into a function with `eval`, which the CSP (§7) forbids.

After verification the backend upserts the user and issues **its own session**: a random 32-byte token, only its SHA-256 hash stored, TTL 30 days, sent as `Authorization: Bearer`. Cookies are avoided because Telegram's WebView handles them inconsistently. The Mini App re-verifies `initData` on every launch and re-issues the session.

**Dev sign-in** (only with `--dev`, §12): dev identities live in a YAML file (`--dev-users-file`, e.g. `deploy/dev/users.yaml`), not in code; the dev seed uses the same file. `GET /api/v1/dev/users` lists them for the SPA's user switcher and `POST /api/v1/auth/dev {"tg_id": …}` signs in as one of them (other ids → 404). Never available without `--dev`.

## 6. HTTP API

REST + JSON under `/api/v1`, hand-written `chi` handlers (no OpenAPI codegen). Server-Sent Events for live updates. Unknown JSON fields are rejected; request bodies and multipart uploads have explicit limits. Errors are `{"error": {"code": "...", "message": "..."}}`; 5xx details are logged, not returned.

```
GET    /config                         public: {telegram_bot_username?, dev}
POST   /auth/telegram/widget           → session
POST   /auth/telegram/webapp           → session
POST   /auth/dev                       → session (dev mode only)
GET    /dev/users                      dev mode only: identities for the dev user switcher
DELETE /auth/session

GET    /me
PATCH  /me                             preferred_currency, language, display_name, avatar_consent
GET    /users/{id}                     profile, deal counters, reviews (if a community is shared)
GET    /fx/rates?base=                 {base, rates, as_of}: cached rates, none older than 3 days

GET    /communities                    my communities
POST   /communities                    instance admin
GET    /communities/{id}
PATCH  /communities/{id}               owner
GET    /communities/{id}/members       incl. invited_by, invite_uid (tree is built client-side)
PATCH  /communities/{id}/members/{uid} role / status (+ reason for the journal); ?cascade=true suspends the subtree
GET    /communities/{id}/journal       active members: moderation journal + whether its hash chain verifies
POST   /communities/{id}/ownership-offer          owner: {user_id}; 409 while another offer waits
DELETE /communities/{id}/ownership-offer          the owner withdraws, or the other side declines
POST   /communities/{id}/ownership-offer/accept
POST   /communities/{id}/invites
GET    /communities/{id}/invites
POST   /communities/{id}/invites/{uid}/suspend  {reason?}: everyone who came by it, with their subtrees; revokes it
DELETE /invites/{code}
GET    /invites/{code}                 preview (community title), no membership needed
POST   /invites/{code}/accept

GET    /listings?community=&q=&category=&price_type=&min=&max=&mine=&favorites=&cursor=
POST   /listings
GET    /listings/{id}                  incl. price_history: earlier published prices, for everyone who sees the listing; never those only a draft had
PATCH  /listings/{id}
DELETE /listings/{id}
PUT    /me/deletion                    {days: 7|14|30}
DELETE /me/deletion                    restores the account
GET    /me/deletion-request            banned people; PUT {message} asks, DELETE takes it back
GET    /deletion-requests              instance admin: requests waiting for an answer
PATCH  /deletion-requests/{user}       instance admin: {approve, reason}
GET    /me/export                      ZIP: data.json and photos, everything kept about the caller
POST   /listings/{id}/photos           multipart
DELETE /listings/{id}/photos/{pid}
PATCH  /listings/{id}/photos           reorder
GET    /photos/{pid}/{size}            access-checked image
GET    /avatars/{uid}                  signed, consented avatar copy; identity check on every request
PUT    /listings/{id}/favorite         / DELETE
PUT    /listings/{id}/waitlist         / DELETE

GET    /conversations                  inbox with unread counts
GET    /conversations/{id}             one conversation (chat header)
POST   /listings/{id}/conversations    "I want it" / "I offer"; continues an existing chat
GET    /conversations/{id}/messages?cursor=   newest first; the first page marks the counterpart's messages read
POST   /conversations/{id}/messages
POST   /conversations/{id}/messages/{messageID}/accept   the other side's last offer; 409 if a newer one follows or the listing is not active

POST   /listings/{id}/deals            seller reserves for buyer_id (needs a conversation); agreed_price defaults to the accepted offer, then to the listing's price
GET    /deals/{id}                     incl. counterpart contact, confirmations, autoconfirm_at, cancelled_by_me
POST   /deals/{id}/handover            seller: {code} the buyer showed; completes the deal
POST   /deals/{id}/confirm             seller "handed over" / buyer "received"
POST   /deals/{id}/cancel
POST   /deals/{id}/review

POST   /reports                        target listing|user; community_id optional (where the reporter meets the target)
GET    /communities/{id}/reports?status=open|closed   moderators; listing reports carry photo-hash matches
PATCH  /reports/{id}                   moderators: hide_listing | suspend_user (+cascade) | dismiss, + reason for the journal
PUT    /users/{id}/ban                 instance admin: global ban {reason, required} (revokes sessions, last notification, journals) / DELETE lifts it
GET    /users/{id}/warnings            one's own; moderators: of their communities; admins: all
POST   /users/{id}/warnings            {reason, community_id?}; without a community: admins only
DELETE /warnings/{id}                  takes a warning back
GET    /users/{id}/mark                instance admin, about others: the mark and the points behind it

GET    /events                         SSE: new messages, deal and listing status changes
GET    /dev/notifications              dev mode only: what the bot would have sent
```

Outside `/api/v1`: `POST /telegram/webhook`, the SPA at `/`, and on the ops listener `/healthz`, `/readyz`, `/metrics`.

Pagination is cursor-based; filtering happens in SQL before the page is cut.

## 7. Frontend: SPA + Telegram Mini App

- **One** SPA: Vue 3 + Vite + TypeScript, Pinia, Vue Router, vue-i18n (ru, en), Vuetify, `@tma.js/sdk-vue` (the successor of the deprecated `@telegram-apps/sdk-vue`).
- Two modes:
  - browser: Login Widget (or the dev user switcher), normal navigation;
  - Telegram (launch parameters present): `initData` sign-in (a stored session of another Telegram account is replaced), the "system" theme follows `themeParams`, native `BackButton` off the feed, `startapp` parameter for invites (`inv_<code>`) and listing deep links (`l_<id>`). The in-page buttons stay; `MainButton` is not used.
  - While `bot_started` is false, a dismissible banner and a Settings card link to `t.me/<bot>` (opened with `openTelegramLink` inside Telegram).
- Screens: feed, listing view, listing editor (photos, visibility, price/currency), my listings, conversations + chat, deal view (contact, complete/cancel, review), community (members tree, invites, reports for moderators), profile/settings, invite landing, admin (create community).
- Vite builds into `internal/webui/dist`, embedded with `//go:embed`. The index HTML is served with `no-store`; hashed assets with `immutable`. A running SPA compares its entry script with the current index when it returns to the foreground or navigates, and reloads into a new release at a moment when no input is lost. Unknown non-API paths fall back to `index.html`. CSP: `default-src 'self'`, scripts also from `https://telegram.org` (Login Widget), frames from `https://oauth.telegram.org`, `frame-ancestors 'self' https://web.telegram.org` (Telegram Web embeds the Mini App), styles `'unsafe-inline'` (Vuetify injects its theme), no `eval`. In development, Vite proxies `/api` and `/telegram` to the Go server.

- **Privacy and trust** (`/privacy`, readable without signing in; linked from sign-in, the first-run screen and the account menu): what is stored, who sees it, how trust and transparency work. The text is `docs/privacy/<language>.md`; the web build renders it to HTML. It describes what the code does: a change to stored data, visibility, retention or what leaves the server changes both files, and `assessment.md` beside them: the administrator's internal record of purposes, legal bases and risks, not shown in the app.

## 8. Telegram bot

- **Modes** (`--telegram-mode`):
  - `webhook` (production): `POST /telegram/webhook`, authenticated with `X-Telegram-Bot-Api-Secret-Token`. every replica calls `setWebhook` (idempotent) when it starts, retrying until Telegram accepts; after a secret rotation the new pods register the new secret and old ones never re-register. No separate command: in Kubernetes only `serve` runs;
  - `polling` (local runs with a real bot): long polling in a single process; any webhook is deleted first. The offset advances once an update is handed over, so an update whose storing failed is lost — acceptable for local runs;
  - `off` (default without a token): nothing is sent; notifications are recorded and shown at `/dev/notifications` (dev mode).
- Inbound updates are stored in `tg_updates` (idempotent on `update_id`) **before** acknowledging, then processed asynchronously.
- Commands: `/start` (creates the account if needed, marks `bot_started`, replies with `bot_welcome`; an `inv_<code>` payload makes its button open the invite). Only private chats from non-bot users count; everything else is stored and ignored. Banned users get no reply and stay `bot_started = false`.
- Messages are HTML; a Mini App `web_app` button is added only when `--public-url` is `https`. 429 → retry after `retry_after`; 403 (bot blocked) → `bot_started = false`, no retry; other 4xx → no retry.
- Config: `--telegram-mode`, `--telegram-token` (env `GORAGE_TELEGRAM_TOKEN`), `--telegram-bot-username`, `--telegram-webhook-secret` (≥ 16 chars, required for `webhook`), `--public-url` (an origin; `https` for `webhook`).
- Notifications: new message / offer, reservation, contact exchange, cancelled reservation, waitlist "available again", review request, membership approved / pending approval (to moderators), suspended or declined (with the moderator's reason and whom to write to; those suspended along with their inviter are told only that). Delivered through the `outbox` (§10.3) with backoff that honours `retry_after`.
- The bot can only message users who pressed `/start`; the UI says so when `bot_started` is false.
- **Contact exchange on reservation.** The bot sends both sides "Listing X is reserved, contact each other directly":
  - if the other side has a `@username`: `https://t.me/<username>`;
  - otherwise a mention by id (`text_mention` / `tg://user?id=`). Whether it works depends on that user's privacy settings, so the message also has an "Open chat in the app" button.
  - In the app the contact is shown only to the parties of an active or completed deal; it is hidden again after a cancellation (what was already sent cannot be recalled).
- Message templates are embedded (ru, en; chosen by the recipient's `language`).

## 9. Currencies

- Price is stored in the seller's currency (`price_amount numeric` + `currency`, ISO 4217).
- Each user has `preferred_currency`, chosen by the user at first sign-in (the app asks before anything else) and editable later. If currencies differ, the UI shows "≈ N <preferred>".
- Valid currency codes are a code-defined list of active ISO 4217 currencies (`internal/money/currencies.json`), shared by the backend and the SPA.
- **Rate source:** `https://open.er-api.com/v6/latest/<BASE>` (ExchangeRate-API, free, no key, ~160 currencies, daily updates, requires an attribution link in the UI). Fallback: Frankfurter (`api.frankfurter.dev`, ECB rates, no key, fewer currencies). Providers sit behind an interface; `--fx-provider=none` disables fetching (tests, offline runs).
- An interval job loads rates every 12 h into `fx_rates` (against USD; other pairs are cross rates), retrying hourly after a failure; user requests never call the external API. If the API is down, the last stored rates are used; rates older than 3 days hide the "≈".
- The price range filter is entered in the viewer's currency and converted using the cache; listings in a currency without a rate are left out. The UI marks conversion as approximate.

## 10. Backend

### 10.1 Stack and conventions

- Go 1.27, `CGO_ENABLED=0`, module `github.com/maniack/gorage`.
- `cmd/gorage/main.go` + `internal/*`. CLI and config via `urfave/cli/v3` + `cli-altsrc/v3`: flag > `GORAGE_*` env > YAML file > default. Subcommands: `serve`, `migrate`, `config-check`, `dev seed`. Everything production needs (migrations, webhook registration, journal verification) happens inside `serve`; the others are for local and manual use.
- HTTP: `go-chi/chi/v5`; explicit `http.Server` with `ReadHeaderTimeout`, `ReadTimeout`, `IdleTimeout`. Two listeners: app (`:8080`) and ops (`:9090`: `/healthz`, `/readyz`, `/metrics`).
- Client addresses are not used, logged or stored, so forwarded headers are ignored. If that changes: trust them only from configured proxy CIDRs.
- Logging: `log/slog` JSON (text in dev). Secrets, tokens, DSNs and message bodies are never logged (sizes only).
- Metrics: `prometheus/client_golang`. Tracing: OpenTelemetry OTLP/HTTP, disabled when no endpoint is set. Spans, like logs and metrics, carry route patterns only: no paths, client addresses or error texts.
- Errors wrapped with `fmt.Errorf("...: %w", err)`; `context.Context` first.
- Graceful shutdown via `signal.NotifyContext`; shutdown never waits on a blocked startup step.
- Layers: `api` (HTTP, validation at the boundary) → `app` (use cases, own transactions) → `store` (persistence).

### 10.2 Database

- **PostgreSQL only** (full-text search for Russian and English, transactional reservation, `SKIP LOCKED`, `LISTEN/NOTIFY`). No SQLite.
- Access: GORM on pgx for CRUD; raw `pgx` for search, queue claims and bulk operations. `AutoMigrate` is **not** used.
- Migrations: `goose`, SQL files embedded in the binary. Run by `gorage migrate` and, by default, at `serve` startup under a Postgres advisory lock. Migrations are backward-compatible (expand → migrate → contract).
- The pool is small (default 8). Replicas × pool must stay below the role's `connectionLimit`.
- The app survives a DB outage of several minutes: `/readyz` fails, `/healthz` does not, pgx reconnects.
- Local: Postgres 17 in `docker compose`. Integration tests: `testcontainers-go` Postgres behind the `integration` build tag.
- Production: the shared in-cluster CloudNativePG with its own `Database` + `DatabaseRole` (`connectionLimit`), `sslmode=require`.

### 10.3 Background work

Runs inside `serve`; any number of replicas is safe.

- **Outbox worker:** claims rows with `SELECT … FOR UPDATE SKIP LOCKED`, sets `lease_until` + `lease_token` (fence), commits, delivers, marks done only if the token still matches. At-least-once; `dedupe_key` prevents duplicates at enqueue; `next_attempt_at` with exponential backoff; panic isolation per item. Outbox rows are inserted in the same transaction as the business change.
- **Telegram inbox processor:** the same pattern over `tg_updates`.
- **Interval jobs** (FX refresh 12 h, session cleanup, deal auto-confirmation, outbox cleanup, moderation journal verification daily → `gorage_mod_journal_broken_communities` gauge and an error log; alert on the maximum across replicas): fire times on a shared grid (`now.Truncate(interval)`), claimed with `INSERT … ON CONFLICT DO NOTHING` into `job_runs`; after an outage only the latest missed fire runs.
- **SSE fan-out:** `LISTEN/NOTIFY`, so an event reaches clients on any replica.

### 10.4 Photos

- Upload through the backend: content sniffing (JPEG, PNG, WebP input), size limit (10 MiB), **pixel budget** checked from the header before full decoding, EXIF orientation applied, then **re-encoded to JPEG** in two sizes (thumb 400 px, full 1600 px). Re-encoding drops all metadata, including GPS.
- Storage behind an app-owned interface on `gocloud.dev/blob`: `file://` locally and on a PVC; `s3://` (MinIO / DO Spaces / AWS S3) later, credentials from `AWS_*` env.
- Photos are private: served by `/api/v1/photos/{pid}/{size}` with the listing visibility check and `Cache-Control: private`. An `<img>` cannot send the bearer token, so listing responses carry photo URLs signed per viewer (HMAC over photo, size, viewer and an expiry of 1–2 h, `--photo-url-secret`); the handler verifies the signature and re-runs the visibility predicate for that viewer, so losing access takes effect immediately.
- Anti-fraud data kept per photo for moderators: a 64-bit perceptual hash (dHash) to find the same picture reused across listings, whether the original had EXIF, the camera make/model and the capture time. GPS is never read or stored: it would map members' homes, and scammers' pictures (screenshots, web images) carry no EXIF anyway. EXIF is read by a minimal own reader (orientation, make, model, DateTimeOriginal) with bounds checks and a fuzz test, not by a general EXIF library.

## 11. Repository layout

```
cmd/gorage/                 main
internal/command/           CLI, config
internal/api/               handlers, middleware, SSE
internal/app/               use cases
internal/store/             GORM models, queries, visibility predicate
internal/store/migrations/  goose SQL (embedded)
internal/telegram/          auth verification, Bot API client, webhook/polling, templates
internal/fx/                rate providers
internal/tracing/           OpenTelemetry export
internal/media/             image processing, blob storage
internal/queue/             outbox, inbox, interval jobs
internal/devmode/           seed data, dev auth, notification sink
internal/webui/             embedded SPA (dist/ is a build artefact)
web/                        Vue 3 sources
deploy/compose/             local Postgres
examples/kubernetes/        reference manifests
docs/
```

## 12. Local run (MVP target)

The MVP is complete when the owner can check every scenario of §3 on a laptop:

```
make db          # Postgres 17 in docker compose
make dev-seed    # migrations + seed: 1 admin, 5 users, 2 communities, invite tree, listings with photos
make dev         # Go server with --dev + Vite dev server with hot reload
# or: make run   # production-like single binary with the embedded SPA, --dev
```

- `--dev` enables the dev sign-in and user switcher, `/dev/notifications`, and text logs. It **refuses to start** unless the app listener is bound to a loopback address.
- Without a bot token, notifications go to the dev sink. With `GORAGE_TELEGRAM_TOKEN` and `--telegram-mode=polling` the real bot works locally. The Login Widget and the Mini App additionally need an HTTPS tunnel and BotFather `/setdomain`; this is documented in the README and optional for the MVP check.
- Photos are stored under `./var/blobs`. FX rates are fetched if the network is available, otherwise seeded rates are used.

## 13. Build, CI, deploy

- **Makefile:** `help`, `build`, `web`, `run`, `dev`, `db`, `dev-seed`, `check` (gofmt, vet, test), `test`, `test-race`, `test-int`, `web-test`, `lint` (`go tool golangci-lint`), `vuln` (`go tool govulncheck`), `docker`. Go tools pinned via the go.mod `tool` directive.
- **Dockerfile:** multi-stage, `--platform=$BUILDPLATFORM`; `node:24-alpine` builds the SPA into `internal/webui/dist`; `golang:1.27` builds with `-trimpath -ldflags "-s -w -X …version"`; final `gcr.io/distroless/static-debian12:nonroot` with `USER 65532:65532`.
- **CI** (GitHub Actions `ci.yaml`): actions pinned by SHA, `permissions: contents: read`, `persist-credentials: false`, concurrency cancellation; the same make targets; integration tests; image smoke test (`--read-only --cap-drop=ALL`). Push to `ghcr.io/maniack/gorage` only from the default branch and `v*` tags.
- **Kubernetes** (post-MVP, reference manifests in `examples/kubernetes/`; the live ones belong to the cluster repo): RollingUpdate `maxSurge 1 / maxUnavailable 0`; hardened pod security context; config Secret mounted as a file; `HTTPRoute` to the cluster Gateway with a raised timeout for uploads; PVC for photos; NetworkPolicy (DNS to `kube-dns`/`node-local-dns` on UDP+TCP 53, CNPG on 5432, `0.0.0.0/0:443` for Telegram and FX); `Database` + `DatabaseRole` examples.
- **Later (DO / AWS):** nothing is provider-specific: DSN, `s3://` URL and env only. No cluster or provider addresses in code or default config.

## 14. Scope

**MVP (local):** everything in §3 — invites and the tree, roles, moderation with cascade, listings with photos / visibility / currency, feeds, filters, search, favourites, conversations and offers, reservation with contact exchange, waitlist, completion, reviews, reports, FX "≈", notifications (dev sink or a real bot via polling), ru/en UI.

**Post-MVP:** production deployment (webhook mode, image publishing, k8s examples, CNPG), category subscriptions and digests, bumping and auto-archive, S3 storage, "yard sale on Saturday" events.

## 15. Decisions

| Topic | Decision |
|---|---|
| SPA framework | Vue 3 |
| Messaging | In-app chat before reservation, direct Telegram contact after |
| Hosting | Own Kubernetes first, DO or AWS if it grows |
| Listing visibility | Chosen by the seller: selected communities or the whole instance |
| Currency | Per listing; approximate conversion via a free API with a local cache |
| Database | Shared CloudNativePG in prod; Postgres in docker compose locally; no SQLite |
| Data access | GORM on pgx + raw pgx where needed; goose migrations; no AutoMigrate |
| Kubernetes | Reference manifests in `examples/kubernetes/`; live manifests in the cluster repo |
| Language | Code, comments, docs and commits in English; UI localized (ru, en) |
| MVP | Fully functional local run; production deployment afterwards |

## 16. Federation (planned)

A community has a main server and backup servers, so that it survives the loss of any of them. The agreed design is in [FEDERATION.md](FEDERATION.md).
