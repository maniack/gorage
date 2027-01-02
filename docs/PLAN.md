# gorage — implementation plan

This plan is written for an agent starting in a **fresh session**. It is self-contained together with [DESIGN.md](DESIGN.md) and [../CLAUDE.md](../CLAUDE.md).

## How to work with this plan

1. Read `CLAUDE.md`, then `docs/DESIGN.md` in full, then this file.
2. Find the first step in **Progress** that is not ticked. Read its section below. Do **one step per session** unless the owner says otherwise.
3. Work test-first. At the end of the step, every check listed under "Done when" must pass, plus `make check lint` (and `make test-int` if the step touches the DB, `make web-test` if it touches `web/`).
4. Commit locally (one or more logical commits, conventional subjects like `feat(listings): …`). **Do not push.**
5. Tick the step in **Progress**, add a short entry to **Log** (what was done, deviations, follow-ups), commit that too.
6. Finish with a short summary to the owner: what works now and how to see it.

Stop and ask the owner instead of improvising when:
- a decision is not covered by DESIGN.md/PLAN.md and changes the DB schema beyond §4, the API contract, authorization, or privacy;
- a library probe fails or a library is unmaintained (see "Libraries");
- a step turns out much larger than described or needs to be split differently.

## Libraries

Verify the latest version and maintenance of every new dependency **before** adding it (`curl -s https://proxy.golang.org/<module>/@latest`, `gh api repos/<owner>/<repo>` — last push, open issues, archived flag; `npm view <pkg> version time.modified` for npm). Never pick versions from memory.

| Purpose | Candidate |
|---|---|
| CLI / config | `github.com/urfave/cli/v3`, `github.com/urfave/cli-altsrc/v3` |
| HTTP router | `github.com/go-chi/chi/v5` |
| Postgres | `github.com/jackc/pgx/v5`, `gorm.io/gorm`, `gorm.io/driver/postgres` |
| Migrations | `github.com/pressly/goose/v3` (embedded SQL) |
| Decimal | `github.com/shopspring/decimal` |
| Blob storage | `gocloud.dev/blob` (`fileblob`; `s3blob` post-MVP) |
| Images | stdlib `image/*` + `golang.org/x/image` (`draw`, `webp` decode); an EXIF orientation reader (probe a small pure-Go one) |
| Metrics / tracing | `github.com/prometheus/client_golang`; OpenTelemetry OTLP/HTTP (`otelhttp`) |
| Telegram Bot API | probe `github.com/go-telegram/bot`; if unsuitable, a thin `net/http` client |
| Tests | stdlib `testing`, `github.com/google/go-cmp`, `github.com/testcontainers/testcontainers-go/modules/postgres` |
| Lint / vuln | `golangci-lint` v2, `govulncheck` — pinned via the go.mod `tool` directive |
| Frontend | `vue`, `vite`, `typescript`, `pinia`, `vue-router`, `vue-i18n`, `@telegram-apps/sdk-vue`, `vitest`, `@vue/test-utils` |

## Progress

- [x] 0. Repository bootstrap
- [x] 1. Server skeleton
- [x] 2. Database and migrations
- [x] 3. Web shell (Vue) embedded into the binary
- [x] 4. Authentication and sessions
- [x] 5. Communities, invites, roles, dev seed
- [x] 6. Listings, visibility, feed, search, favourites
- [x] 7. Photos
- [x] 8. Background work: outbox, interval jobs, notifier, SSE
- [x] 9. Conversations and offers
- [x] 10. Deals, waitlist, contact exchange, reviews
- [x] 11. Moderation
- [x] 11a. Privacy and anti-scam (owner's addition)
- [x] 11b. Vouching and invite quota (owner's addition)
- [x] 11c. Transparency without personal data (owner's addition)
- [x] 12. Telegram: bot, Login Widget, Mini App
- [x] 13. Currencies and FX
- [x] 14. MVP acceptance
- [x] P1. Docker image and CI (post-MVP)
- [x] P2. Production mode and Kubernetes examples (post-MVP)

Federation ([FEDERATION.md](FEDERATION.md), read it in full before F2–F6):

- [x] F1. Self-hosting with Docker Compose
- [x] F2. Portable community: export and restore
- [x] F3. Backup servers: pairing, address exchange, locked copies
- [x] F4. Switching the main server and recovering data
- [x] F5. Members' consent and readable copies
- [x] F6. Introductions and the "Known servers" page
- [x] F7. Handing the owner's role over (owner's addition)
- [x] G1. Data export; deleting a listing (owner's addition)
- [x] G2. Deleting an account, with a delay of 7, 14 or 30 days
- [x] G3. Retention: old chats, hashes of banned people; server settings
- [x] G4. Policy: administrator's contact, legal bases, rights

---

## 0. Repository bootstrap

- `git init` (default branch `main`) if the directory is not a repository yet; the first commit contains `CLAUDE.md` and `docs/`.
- `go.mod`: module `github.com/maniack/gorage`, `go 1.27`.
- `.gitignore`: `/bin`, `/var`, `web/node_modules`, `internal/webui/dist/*` (keep a `.gitkeep` so `go:embed` compiles), `.idea/`, `.env`.
- `Makefile` with `help` (self-documenting `##` comments) and the targets from DESIGN §13 (stubs are fine where the feature does not exist yet). Go tools via `go get -tool`.
- `.golangci.yml` v2: `default: standard` + gosec, errorlint, bodyclose, noctx, sqlclosecheck, contextcheck, gocritic, revive; formatters gofmt, goimports. Every exclusion has a comment.
- `README.md`: what it is, local run (filled in over time), docs index.

**Done when:** `make help`, `make check`, `make lint` run green on an empty `cmd/gorage/main.go`.

## 1. Server skeleton

- `internal/command`: root command with global flags (`--config`, `--log-format`, `--log-level`), subcommands `serve`, `config-check` (others are added by later steps). Precedence: flag > `GORAGE_*` env > YAML > default.
- `serve`: app listener (`--listen`, default `:8080`) and ops listener (`--ops-listen`, default `:9090`) with explicit `http.Server` timeouts; `/healthz` (always 200 while the process runs), `/readyz` (aggregates registered readiness checks), `/metrics`.
- `--dev` flag: refuses to start unless `--listen` resolves to a loopback address; switches logs to text.
- Version injected via `-ldflags -X`; `gorage --version`.
- `signal.NotifyContext` graceful shutdown with a timeout.
- Request logging middleware (method, route pattern, status, duration — no query strings, no auth headers), panic recovery, request ID.

**Done when:** unit tests cover config precedence, the dev loopback guard, readiness aggregation; `make run` starts and `curl :9090/healthz` returns 200.

## 2. Database and migrations

- `deploy/compose/compose.yaml`: Postgres 17 with a named volume, healthcheck; `make db` / `make db-down`. Default local DSN in the Makefile, not in code defaults.
- `internal/store`: open GORM on pgx with a bounded pool (`--db-max-conns`, default 8); a readiness check that pings with a short timeout; DSN never appears in errors or logs.
- `internal/store/migrations`: goose with embedded SQL; `gorage migrate [up|down|status]`; `serve` runs `up` at startup under `pg_advisory_lock` unless `--migrate=false`. If the DB is unreachable at startup, `serve` keeps running with `/readyz` failing and retries.
- First migration: `users`, `sessions` (the rest of §4 arrives with the steps that use it).
- `internal/testutil`: an integration helper that starts Postgres via testcontainers once per package and gives each test a fresh database.

**Done when:** `make db && make run` applies migrations; an integration test proves migrations apply on an empty DB and are idempotent; two concurrent `migrate up` calls do not conflict.

## 3. Web shell (Vue) embedded into the binary

- `web/`: Vite + Vue 3 + TS, Pinia, Vue Router, vue-i18n with `ru` and `en` (detect from the browser / Telegram, switchable), a mobile-first layout with light/dark theme, an API client module (fetch wrapper with bearer token, error shape from DESIGN §6).
- Vite `build.outDir` → `../internal/webui/dist`; dev server proxies `/api` and `/telegram` to `localhost:8080`.
- `internal/webui`: `//go:embed all:dist`; SPA handler with `index.html` fallback for non-API paths, `no-cache` for the index, `immutable` for hashed assets, 404 for unknown `/api/*`.
- Make targets: `web` (npm ci + build), `web-test` (vitest), `dev` (runs the Go server with `--dev` and the Vite dev server together), `run` (build web + Go, run with `--dev`).

**Done when:** `make run` serves the SPA at `http://localhost:8080`; deep links (`/listings/123`) load the SPA; a Go test covers caching headers and fallback; a vitest smoke test renders the app shell.

## 4. Authentication and sessions

- `internal/telegram/auth`: verification of Login Widget data and Mini App `initData` (DESIGN §5), `hmac.Equal`, `auth_date` TTL. Table-driven tests with vectors computed in the test from a fake bot token, incl. tampered field, wrong token, expired `auth_date`, missing hash.
- Sessions: random 32-byte token, SHA-256 stored, 30-day TTL, `last_seen_at` updated at most once per hour. Auth middleware puts the user into the context; 401 on missing / invalid / expired.
- Endpoints: `POST /auth/telegram/widget`, `POST /auth/telegram/webapp`, `DELETE /auth/session`, `GET /me`, `PATCH /me`.
- Dev auth: `POST /auth/dev` only with `--dev` (404 otherwise, tested).
- Instance admins: `--admin-tg-ids` (comma-separated).
- SPA: sign-in page (in dev: a user switcher listing seeded users; the Login Widget arrives in step 12), auth store, route guards, profile/settings page (language, preferred currency).

**Done when:** all auth tests pass incl. negative paths (401/404); in the browser you can sign in as a dev user and see `/me`.

## 5. Communities, invites, roles, dev seed

- Migration: `communities`, `memberships`, `invites`.
- Use cases and endpoints from DESIGN §6 (communities, members, invites). Enforce `invite_policy`, invite expiry / max uses / revocation, approval flow (`pending` → `active` by a moderator), role changes (owner only), suspension with `?cascade=true` (recursive CTE over `invited_by` within the community).
- Authorization helper used by every handler: "is active member", "is moderator", "is owner", "is admin". Negative-path tests for each endpoint (401, 403, 404 for invisible objects).
- `gorage dev seed` (`make dev-seed`): idempotent; admin + 5 users with distinct names and languages, 2 communities with an invitation tree (incl. one user in both communities and one pending member), stable dev `tg_id`s.
- SPA: community list and page, member list rendered as a tree, invite creation with a copyable link, invite landing page (`/join/:code`), approval and suspension actions, admin "create community".

**Done when:** integration tests cover policies, cascade suspension and approval; with seeded data the owner can invite user A, accept as A, and suspend A's subtree.

## 6. Listings, visibility, feed, search, favourites

- Migration: `listings`, `listing_communities`, `favorites`; generated `search` tsvector over title + description (`simple` and `russian` configs combined) with a GIN index.
- **One** SQL visibility predicate (DESIGN §4) reused by every listing query, with integration tests for each rule (communities vs instance, suspended member, pending member, hidden listing, seller, moderator).
- Endpoints: create / edit / view / feed with filters (`community`, `q`, `category`, `price_type`, `min`/`max` in the listing currency for now — conversion arrives in step 13, `mine`, `favorites`), cursor pagination (`bumped_at, id`), favourites. Status transitions allowed in this step: `draft ↔ active → archived`.
- Price: `shopspring/decimal`, JSON as string, validation per `price_type`; currency is a valid ISO 4217 code from a code-defined list.
- Fixed category list in code; condition enum.
- Seed: ~20 listings across both communities and both visibility modes.
- SPA: feed with filters and infinite scroll, listing view, editor (visibility selector with community checkboxes, price type, currency), my listings, favourites.

**Done when:** visibility tests pass; search finds Russian word forms (e.g. "стул" finds "стулья"); in the browser two dev users see different feeds according to their memberships.

## 7. Photos

- Migration: `listing_photos`.
- `internal/media`: sniff type, enforce 10 MiB and a pixel budget from the decoded config **before** full decode, apply EXIF orientation, resize to 400 px and 1600 px, JPEG re-encode (no metadata). Tests: a JPEG with GPS EXIF comes out without EXIF; an oversized-dimension image is rejected before decoding; orientation 6 is rotated.
- Blob store interface over `gocloud.dev/blob` with `file://` (`--blob-url`, default `file://./var/blobs` in dev).
- Endpoints: upload (multipart, max 10 per listing), delete, reorder, `GET /photos/{pid}/{size}` with the visibility check and `Cache-Control: private`.
- Seed: generate simple placeholder images in code (coloured canvas with the title), no network downloads.
- SPA: photo picker with preview, reorder, delete; gallery on the listing page; thumbnails in the feed.

**Done when:** media tests pass; an invisible listing's photo returns 404; uploading from a phone-sized JPEG works in the browser.

## 8. Background work: outbox, interval jobs, notifier, SSE

- Migration: `outbox`, `job_runs`, `tg_updates`.
- `internal/queue`: outbox enqueue inside a caller's transaction (with `dedupe_key`), a worker pool claiming with `SKIP LOCKED` + lease + fence token, exponential backoff with a cap, honouring a `RetryAfter` error, panic isolation, metrics (queued, delivered, failed, retries). Interval job runner on a shared grid with `job_runs` claims. Tests: two workers never deliver the same row; an expired lease is re-claimed; a stale worker cannot mark a re-claimed row done; a missed window runs once.
- `Notifier` interface with a **dev sink** implementation: stores rendered notifications in memory (ring buffer) and exposes `GET /api/v1/dev/notifications` (dev only). Telegram delivery comes in step 12.
- Notification templates (ru, en) embedded, rendered by recipient language; tests for every template with both languages.
- SSE `GET /events`: per-user stream; events published via `NOTIFY` on a channel and fanned out from a single dedicated `LISTEN` connection; heartbeat; client reconnect with `Last-Event-ID` is not required.
- SPA: `/dev/notifications` page (dev only) and an SSE client store.

**Done when:** queue tests pass under `-race`; a test notification enqueued in a transaction appears on the dev page.

## 9. Conversations and offers

- Migration: `conversations`, `messages`.
- Endpoints from DESIGN §6. Only the buyer and the seller see a conversation; a seller cannot start one on their own listing; offers carry `offer_amount` in the listing currency. Read markers.
- Every new message → outbox notification to the counterpart + SSE event.
- SPA: "I want it" / "I offer" on the listing page, conversation list with unread counts, chat view with live updates.

**Done when:** integration tests cover access rules; two browser windows with different dev users exchange messages live; notifications appear on the dev page.

## 10. Deals, waitlist, contact exchange, reviews

- Migration: `deals`, `waitlist`, `reviews`.
- Reserve (seller, only for a buyer with a conversation; listing → `reserved`, partial unique index guards concurrency), complete (→ `sold`, review requests), cancel (→ `active`, waitlist notified). Concurrency test: two simultaneous reservations → exactly one succeeds.
- Contact exchange: on reserve, notifications to both sides with the counterpart's contact (username link or id mention + "open in app" button). `GET /deals/{id}` returns the contact only to the parties while `reserved` / `completed`.
- Waitlist join/leave on reserved listings.
- Reviews: one per side per completed deal; profile endpoint `GET /users/{id}` with counters and reviews, visible only with a shared community.
- SPA: reserve action in the conversation, deal page (contact, complete / cancel), review form, user profile page, waitlist button.

**Done when:** the full scenario 4→5→6 from DESIGN §3 works in the browser with two dev users, and the dev notifications page shows the contact exchange for both.

## 11. Moderation

- Migration: `reports`.
- Report a listing or user (any member who can see it); moderators of the relevant community list and resolve reports: hide listing (`hidden`), suspend member (optionally cascade), dismiss. Moderators also approve pending members (from step 5) from the same screen.
- Instance admin: global ban (`users.banned_at`, revokes sessions).
- SPA: report dialog, moderation queue per community.

**Done when:** tests cover who may report / resolve; a hidden listing disappears from other members' feeds but stays visible to the seller.

## 11a. Privacy and anti-scam (added by the owner after step 11)

See DESIGN §2 "Identity and anti-scraping".
- Migration: `users.avatar_url` → `tg_photo_url` (never sent to clients), `name_custom`, `avatar_consent`, `avatar_key`; existing non-custom names shortened to "First L.".
- One SQL identity predicate (like the listing one) deciding whether a viewer may see a person's name/avatar; trust card computed in SQL; every person shown by the API goes through it (listings, feeds, profiles, reviews, conversations, members, notifications before a deal).
- `PATCH /me`: `display_name`, `avatar_consent` (copy the Telegram photo server-side; avatars served with signed URLs and the identity check).
- Member lists: ordinary members get themselves, their inviter and their invitees.
- Rate limits (`golang.org/x/time/rate`, per user, per process) on listing/profile/member reads → 429; scraping signal to moderators.
- Chat safety hints computed server-side per message; newcomer / no-deals marks.

**Done when:** a member without a deal never receives another member's name or avatar from any endpoint (tests per endpoint); a deal reveals both; editing the name survives the next sign-in; a burst of reads gets 429; a scraping pattern notifies moderators; warnings appear on risky chat messages.

## 11b. Vouching and invite quota (added by the owner after step 11a)

See DESIGN §2 "Vouching and invite quota".
- Migration: `communities.invite_quota` (default false), `memberships.suspended_at` (set on active → suspended, cleared on reinstate; backfilled as unknown = null).
- Trust card: `voucher` (inviter's deals and rating, in a community shared with the viewer) and `invitees` (count, their completed deals, violations), computed in SQL with the person.
- Quota: config flags `--invite-quota-base`, `--invite-quota-cap`, `--invite-quota-window`, `--invite-quota-free-members`, `--invite-penalty`; community setting `invite_quota` (owner); checked when creating an invite (409 `invite_quota_exhausted`) and, under a row lock on the inviter's membership, when accepting one (the invite is unavailable); `GET /communities/{id}` tells the caller their allowance, used, left and when the next one frees up.
- SPA: voucher and invitees lines in the trust card; quota line and the owner's switch in the community; a clear message when the quota is exhausted.

**Done when:** tests cover the free-growth threshold, owner/moderator exemption, base + bonus + cap, the anti-farming rules (invite-linked authors, one per author per window), spending on join (not on link creation, concurrent accepts cannot exceed it), the penalty, and the voucher/invitees numbers (incl. violations) without leaking identities.

## 11c. Transparency without personal data (added by the owner after step 11b)

See DESIGN §3 steps 6–7 and "Transparency without personal data".
- Deals: two-sided confirmation (`POST /deals/{id}/confirm` replaces `/complete`), auto-completion job after `--deal-autoconfirm` (flag, default 7 days) marking `auto_completed`; trust cards count only deals both sides confirmed and show auto-completed ones separately; `cancelled_by`, and "cancelled by them / reservations" on the trust card.
- Listings: content edits (incl. photos and visibility) are refused with 409 while reserved or sold.
- Moderation journal with a SHA-256 hash chain, written in the same transaction as every moderator action (report resolution, suspend/reinstate incl. cascade, approve/reject is not a sanction and is not journaled); `GET /communities/{id}/journal` for active members; `gorage audit verify`.
- "Photos taken by the seller" badge (listing detail only); tenure in a shared community on the trust card.
- SPA: confirm buttons and states on the deal page, auto-completed mark, the journal tab, the badge, the new trust lines, a locked editor with an explanation.

**Done when:** tests cover both confirmation orders, auto-completion (and that it does not count as a confirmed deal), cancel attribution, the edit lock (and unlock after a cancellation), journal entries for each action with no names in them, tamper detection by the verifier, the badge conditions, tenure.

**Later (owner's note):** price statistics per category to warn about suspiciously low prices and to suggest a price to sellers, possibly with an LLM.

## 12. Telegram: bot, Login Widget, Mini App

- Bot API client (after the library probe). Config: `--telegram-token`, `--telegram-bot-username`, `--telegram-mode=off|polling|webhook`, `--telegram-webhook-secret`, `--public-url`.
- Inbound: polling loop and `POST /telegram/webhook` (secret header check, constant-time) both write to `tg_updates` idempotently; the inbox processor handles `/start` (sets `bot_started`, `inv_<code>` → reply with an "Open" Mini App button to the invite) and ignores the rest.
- Outbound: Telegram implementation of `Notifier` used by the outbox when `mode != off` (HTML parse mode with escaping, inline keyboard buttons, `retry_after` → `RetryAfter` error; 403 "bot was blocked" → mark `bot_started=false`, no retry).
- ~~`gorage telegram set-webhook` command~~ — replaced by registration at startup (see the Log).
- SPA: Login Widget on the sign-in page when a bot username is configured (exposed via a public `GET /api/v1/config`); Mini App mode: detect `Telegram.WebApp`, sign in with `initData`, theme, BackButton/MainButton on key screens, `startapp` routing (`inv_<code>`, `l_<id>`); a banner "start the bot to get notifications" when `bot_started` is false.
- README: how to test with a real bot locally (BotFather token, polling mode, HTTPS tunnel + `/setdomain` for the Login Widget, Mini App URL in BotFather).

**Done when:** webhook and polling handlers have tests with a fake Bot API server (`httptest`); outbound rendering tests cover escaping and both contact variants; with a real token in polling mode `/start` works and notifications arrive in Telegram.

## 13. Currencies and FX

- Migration: `fx_rates`.
- Providers: open.er-api.com (primary) and Frankfurter (fallback) behind an interface, `--fx-provider=erapi|frankfurter|none`, timeouts, tests against `httptest` fixtures. Interval job (12 h) stores rates; seed inserts a static rate table so offline runs work.
- `GET /fx/rates?base=`; conversion helper in Go (decimal) and in the SPA.
- Feed filter `min`/`max` are now interpreted in the viewer's `preferred_currency` and converted in SQL via `fx_rates`; listings in currencies without a rate are excluded from price-filtered results (documented).
- SPA: "≈ N CUR" next to foreign prices, hidden if rates are older than 3 days; attribution link in the footer; currency selector in settings.

**Done when:** provider and conversion tests pass; with seeded rates a listing in EUR shows "≈ … RUB" for a user preferring RUB and is found by a RUB price filter.

## 14. MVP acceptance

- README "Local run" section complete and tried from a clean clone: `make db`, `make dev-seed`, `make dev` / `make run`.
- `docs/MVP-CHECKLIST.md`: a manual walkthrough of every scenario in DESIGN §3, naming which seeded user to switch to at each step and what to expect (incl. the dev notifications page). Run through it yourself in the browser (or via an API-level Go test that replays the same scenario end to end, tagged `integration`) and fix what fails.
- Review: no TODOs left without an issue note in the Log, no secrets in the repo, `make check lint vuln test-int web-test` green.

**Done when:** the owner can follow `docs/MVP-CHECKLIST.md` without help.

---

## P1. Docker image and CI (post-MVP)

DESIGN §13: Dockerfile (node → golang → distroless, `USER 65532:65532`), `make docker`, `.github/workflows/ci.yaml` (SHA-pinned actions, make targets, integration tests, image smoke test with `--read-only --cap-drop=ALL`, push to GHCR only from the default branch and `v*` tags), Dependabot config.

## P2. Production mode and Kubernetes examples (post-MVP)

Webhook mode end to end, trusted proxy CIDRs, OTel tracing, `examples/kubernetes/` per DESIGN §13 (Deployment, Service, HTTPRoute, PVC, NetworkPolicy, Secret template without values, CNPG `Database` + `DatabaseRole`), README deployment section. Ask the owner for the target namespace, Gateway name and hostname before writing them into examples (use placeholders otherwise).

## F1. Self-hosting with Docker Compose

Independent of the rest of federation. `examples/compose/`: the published image, Postgres 17, a reverse proxy with automatic HTTPS, volumes, an `.env` template without values; a README from a bare VPS to a working bot (BotFather, domain, first admin, first community), backup and restore of the database together with photos, upgrades.

**Done when:** someone who has not seen the project gets a working server from the README alone.

## F2. Portable community

FEDERATION §7. Global ids (expand → migrate → contract), the original journal id, bans carried over; export to an encrypted file and restore on an empty server.

**Done when:** a seeded community restored on another server shows the same listings, photos, deals, reviews, chats, tree and a verifying journal; restoring twice changes nothing.

## F3. Backup servers

FEDERATION §3, §4, and server keys and cards from §6. Likely several sessions. Everything but the settings, journal and member list is locked at this step.

- Integration tests with two servers, each with its own Postgres: connection loss, a changed address, different versions.
- Negative paths: wrong, expired and reused codes, bad signature, a disconnected server, private addresses.

**Done when:** a community is copied automatically, and a test shows that the backup stores nothing readable beyond the table in FEDERATION §4.

## F4. Switching and recovery

FEDERATION §5. First probe Telegram's third-party signature with a real bot; if it does not work as documented, stop and ask.

- Negative paths: a switch by a member or by the backup's admin, a replayed or stale signature, a recovery request for someone else, two competing switches.

**Done when:** with the main server stopped, the owner switches, a member recovers their data and finishes a deal; the old server returns read-only.

## F5. Consent and readable copies

FEDERATION §4. Negative paths: silence, withdrawal, a chat with one consent, a backup claiming consent.

**Done when:** after a switch, a member who allowed the backup continues without any recovery.

## F6. Introductions

FEDERATION §6.

**Done when:** a test with three servers replays Dave's case: Alice's stops, Bob's changes its address, and Carol's shows the new one.

## F7. Handing the owner's role over (added by the owner after F6)

DESIGN §2, FEDERATION §2 and §5.

**Done when:** tests cover the offer, its refusal, withdrawal and expiry, and a switch by the previous owner on a backup that has not heard of the change.

---

## G1–G4. Personal data rights (added by the owner after F7)

The rules are in DESIGN §2, "Personal data rights".

- **G1.** `GET /me/export`, `DELETE /listings/{id}`. Done when: an export has everything the policy lists and no name hidden from the member; a deleted listing leaves no row or file, except the deal of the other side.
- **G2.** Request, cancel, erase by a job. A plain `DELETE FROM users` would cascade into other people's deals and chats: the row stays, nameless, like people outside a restored community (`portable.AnonymousName`). Done when: nothing of the person is left in any table or file, also in `outbox`, `tg_updates` and the next backup copy; signing in again makes a new account.
- **G3.** Settings with defaults of a year. Done when: a job erases what is due and the policy names the periods in force.
- **G4.** Settings for the administrator's name and contact; the missing sections in both languages.

Decided: a backup server keeps getting the member list with Telegram ids. A hash would not hide them from its administrator, who needs the key to recognise people. Members are told, and can delete their accounts.

## Log

<!-- One entry per finished step: date, step, what was done, deviations, follow-ups. -->

### 2026-12-20 — step 0: repository bootstrap

- `go.mod` (`github.com/maniack/gorage`, go 1.27) with `tool` directive: golangci-lint v2.16.0, govulncheck v1.11.0 (both released this month).
- `Makefile`: all DESIGN §13 targets plus `db-down`; targets of later steps (`web`, `run`, `dev`, `db`, `db-down`, `dev-seed`, `web-test`, `docker`) are stubs that **fail** with a pointer to their PLAN step, so nothing silently pretends to work. `check` = gofmt + vet (both tags) + unit tests; `lint` runs with and without the `integration` tag.
- `LDFLAGS` already injects `main.version`; the variable itself arrives in step 1.
- `.golangci.yml` sets `goimports.local-prefixes`; every exclusion is commented.
- `.idea/` is ignored entirely (owner's decision: IDE files stay out of the repository).
- Follow-up: replace stubs as their steps land; `make run` in step 1.

### 2026-12-20 — step 1: server skeleton

- Packages: `internal/command` (CLI, config, wiring), `internal/server` (two listeners, timeouts, dev loopback guard, graceful shutdown), `internal/ops` (`/healthz`, `/readyz` aggregation, `/metrics`), `internal/api` (chi router, request ID, access log + duration histogram, panic recovery, JSON error shape).
- **Deviation (owner's decision):** `cli-altsrc/v3` is pinned to master `v3.1.1-0.20251108135058-b0da8e071c8e`. Release v3.1.0 (Oct 2025) depends on the archived `gopkg.in/yaml.v3`; master uses the maintained `go.yaml.in/yaml/v3`. The repo had no commits after Nov 2025 — revisit when a release appears. Watch out: `go mod tidy` without an altsrc import silently downgraded it to v3.1.0 once.
- Config: all settings are root flags (inherited by subcommands). YAML is flat, key = flag name with `_`; env = `GORAGE_` + upper-snake flag name. Because cli-altsrc ignores missing files and unknown keys, the root `Before` additionally requires the file to exist, rejects unknown/non-scalar YAML keys and unknown `GORAGE_*` variables (names only, values never echoed).
- Extra flag: `--shutdown-timeout` (default 15s).
- Dev guard is two-sided: static (`localhost` or loopback IP, so `config-check` reports it) and authoritative on the bound socket (`RequireLoopback`).
- Shutdown order: readiness → draining, app listener stops, ops listener last (liveness answers during drain). A second signal kills the process. App server has no `WriteTimeout` on purpose (SSE); handlers must bound their own work.
- Request IDs are always generated server-side (inbound `X-Request-Id` is ignored: attacker-controlled log content). Logs and metrics carry the chi route pattern; unmatched paths are labelled `unmatched`.
- `/readyz` returns only the names of failing checks; details go to the log (they may contain DSNs).
- `make run` builds and runs with `--dev` on loopback; it will also build the SPA in step 3.
- Follow-up: request body limits and the JSON decoder with `DisallowUnknownFields` arrive with the first endpoint that takes a body (step 4); the SSE base-context cancellation on shutdown in step 8.

### 2026-12-20 — step 2: database and migrations

- `deploy/compose/compose.yaml` (Postgres 17, named volume, healthcheck, loopback port); `make db` (`up --wait`), `make db-down`, extra `make migrate`. Local DSN lives in the Makefile (`PG_PORT`, `PG_PASSWORD` overridable); recipes that carry it are `@`-silenced.
- `internal/store`: one bounded `pgxpool` (`--db-max-conns`, default 8, validated 1..100) shared by raw pgx and GORM (`stdlib.OpenDBFromPool` → `gorm.io/driver/postgres`). GORM logger discarded (it prints bound values), `DisableAutomaticPing` so `Open` never touches the network, `NowFunc` UTC. Invalid DSN → `ErrInvalidDSN` without the parser's message; `store.Redact` strips the DSN/password from errors as a second guard. pgx connect errors still name user, database and host (never the password) — kept for diagnosability.
- Migrations: goose `Provider` over embedded SQL with goose's own `lock.NewPostgresSessionLocker` (`pg_advisory_lock`) instead of a hand-written lock. `gorage migrate up|down|status` connects once and fails fast; `serve` migrates in the background with capped backoff (1s → 30s) while `/readyz` reports `database` / `migrations`; `--migrate=false` skips it. Shutdown waits for that goroutine at most 5s.
- New flags: `--db-dsn` (secret, redacted in `config-check`, required by `serve`, `migrate`, `config-check`), `--db-max-conns`, `--migrate`.
- Schema choices not fixed by DESIGN §4: `bigint` identity ids; `users.language` CHECK in (`ru`,`en`), `preferred_currency` `char(3)` NOT NULL with an `^[A-Z]{3}$` CHECK (the app derives the default at sign-up, step 4); `sessions.token_hash` `bytea` with a 32-byte CHECK; indexes on `sessions(user_id)` and `sessions(expires_at)` for cleanup.
- `internal/testutil/pgtest` (build tag `integration`): one `postgres:17` container per test binary, `NewDatabase` / `ReserveDatabase` (fresh database per test, dropped `WITH (FORCE)` at cleanup).
- Tests: migrations apply on an empty DB and are idempotent; full rollback and re-apply; 4 concurrent `Up` from separate pools apply each migration exactly once; `UpUntilDone` waits for a database created later and stops on cancel; `serve` without a database stays live/not-ready and shuts down promptly; `serve` becomes ready once the database appears; `migrate up/down/status` end to end.
- Checked by hand: `make db && make run` applies migrations; stopping the Postgres container flips `/readyz` to 503 (`healthz` stays 200) and back to 200 after restart.

### 2026-12-20 — step 3: web shell (Vue) embedded into the binary

- `web/`: Vite 8, Vue 3.5, Pinia 4, Vue Router 5, vue-i18n 11 (ru, en), vitest 5 + jsdom + @vue/test-utils. No component library yet: plain CSS variables, mobile-first, light/dark following the OS unless pinned in settings.
- **TypeScript 6.0, not 7:** `vue-tsc` 3.4 (via `@volar/typescript`) declares `typescript <7`. Move to 7 when Vue tooling supports it.
- **Node ≥ 24.15** (jsdom 31 engines); the IDE-bundled node 24.13 is too old, Homebrew node works. Docker `node:24-alpine` (P1) is fine.
- **Telegram SDK not added yet:** `@telegram-apps/sdk-vue` (named in the plan) is deprecated in favour of `@tma.js/sdk-vue` (1.0.23, maintained); the owner chose it in step 12; step 3 reads the Telegram language from `window.Telegram.WebApp` directly if present.
- Locale: saved choice > Telegram user language > browser languages > `en`; theme and locale persisted in `localStorage` (guarded: storage can throw in WebViews). Account-level settings sync with `/me` in step 4.
- API client: `/api/v1` fetch wrapper with bearer token, JSON/FormData bodies, `ApiError(status, code, message)` from the DESIGN §6 shape, `network` for fetch failures, `204` → `undefined`.
- Two tsconfigs (app/browser and node for `vite.config.ts`) built with `vue-tsc --build`. A small Vite plugin recreates `internal/webui/dist/.gitkeep` after `emptyOutDir`, so a fresh clone without a web build still compiles.
- `internal/webui`: `index.html` with `no-cache` (also served directly at `/index.html`, no redirect), `assets/*` `immutable`, other public files `no-cache`, client routes fall back to the index, missing `assets/*` → 404 (not HTML), `/api` and `/api/*` → JSON 404 via the API handler, non-GET/HEAD → 405, no build → 503 "run make web". `nosniff` + `Referrer-Policy: same-origin`. No `X-Frame-Options`/`frame-ancestors`: Telegram Web embeds the Mini App in an iframe — CSP to be designed in step 12.
- Make: `web` (npm ci only when the lockfile changes), `web-test` (typecheck + vitest), `run` (web + build), `dev` (Go server in background + Vite on :5173, the server is stopped on exit).
- Checked by hand: `make run` serves the SPA; `/listings/123` deep link renders; headers as above; screenshots in light and dark.
- Note: `glob@13` deprecation warning comes from `@vue/test-utils` → `js-beautify` (test-only).

### 2026-12-20 — step 4: authentication and sessions

- **Owner's decisions (DESIGN updated):** the preferred currency is asked at first sign-in instead of being derived from the Telegram language (`users.preferred_currency` nullable, migration 00002); dev identities come from a YAML file (`--dev-users-file`, `deploy/dev/users.yaml`), not code, with a dev-only `GET /api/v1/dev/users` for the switcher. The step 5 seed reuses the file.
- `internal/telegram/auth`: Login Widget and Mini App verification, `hmac.Equal`, `auth_date` TTL plus 1 min future skew. Own code rather than `telegram-mini-apps/init-data-golang`: its latest release (v1.5.0) compares the hash with `!=` (constant-time only on unreleased master) and has no injectable clock. Test vectors are signed by an independent reference implementation in the test (tampered/added/removed field, wrong token, widget↔webapp secret swap, expired, future, missing hash, repeated field).
- `internal/money`: `currencies.json` — 155 active ISO 4217 codes with minor units from the maintenance agency's list one (published 2026-09-17), excluding funds, metals, bond units, SDR, XTS/XXX. `golang.org/x/text/currency` was rejected: no VES, accepts BYR/XXX/XAU. The SPA imports the same JSON (Vite `server.fs.allow` widened to `../internal/money` only).
- Sessions: 32 random bytes, base64url token returned once; SHA-256 stored; 30-day TTL; `last_seen_at` written at most hourly (checked in Go, guarded by a conditional UPDATE). New account language: Telegram `language_code` (Mini App) or `Accept-Language` (widget, it sends none) → `ru`/`en`. Telegram profile fields refresh on every sign-in; the user's settings are kept. Banned users: 403 `banned` on sign-in and on every request.
- API: `POST /auth/telegram/widget` (the widget object as is; numbers keep their literal for the signature), `POST /auth/telegram/webapp` (`{"init_data"}`), `POST /auth/dev` + `GET /dev/users` (registered only with `--dev`, otherwise 404 like any unknown path), `DELETE /auth/session`, `GET /me`, `PATCH /me`. Telegram endpoints 404 without `--telegram-token`. Strict JSON decoding: unknown fields, trailing data, wrong types → 400 `invalid_request`; > 64 KiB → 413 `too_large`; invalid values → 422 `validation_failed`.
- Config: `--telegram-token` (secret, redacted), `--telegram-auth-ttl` (24h), `--admin-tg-ids` (list; YAML lists of scalars are now accepted), `--dev-users-file` (requires `--dev`). `make run`/`make dev` now use `deploy/dev/gorage.yaml` instead of flags.
- SPA: auth store (token in `localStorage`, global 401 → signed out), sign-in page with the dev user switcher ("Telegram sign-in not available yet" otherwise — Login Widget in step 12), first-sign-in currency screen, route guards with a same-origin-only `?redirect=`, settings with account language and currency (`PATCH /me`; UI language follows the account), device theme, sign out. `i18n` became a module singleton because stores may now be created by route guards outside component setup.
- Tests: Go integration suite over HTTP for every endpoint incl. 401/403/404/400/413/422 paths, session expiry, hourly `last_seen_at`, hash-only storage; vitest with an in-memory fake API for sign-in → currency → feed, deep-link redirect, stale/banned sessions, settings and sign-out.
- Checked by hand with `make run`: dev sign-in, `/me`, `PATCH /me`, 401 without a token, no token in logs.
- Follow-ups: expired-session cleanup job (step 8 interval jobs); instance-admin ban revoking sessions (step 11); Login Widget / Mini App UI and CSP (step 12).

### 2026-12-20 — UI shell rework (owner's feedback, before step 5)

- **Owner's decisions:** component library — Vuetify 4 (MIT); the project is MIT and must avoid freemium/"open core" libraries (rule added to CLAUDE.md, `LICENSE` added). Dependency licenses checked: npm tree is MIT/ISC/BSD/Apache-2.0/BlueOak, plus MPL-2.0 `lightningcss` (build-time only); `@mdi/js` icons are Apache-2.0 (last release 2023-12, static icon data, Vuetify's documented SVG iconset).
- Standard web layout: app bar with brand, primary sections, search (Enter → `/?q=`, results arrive in step 6) and an account menu (name, settings, sign out) on wide screens; on phones search collapses to an icon and primary sections go to a bottom navigation (shown once there are ≥ 2 sections; Communities arrives in step 5). Settings left the tab bar for the account menu.
- Settings page: account card and a preferences card with label/hint rows, segmented toggles for language and theme, currency autocomplete (popular first); saving shows a snackbar.
- Vuetify wiring: `vite-plugin-vuetify` auto-import, SVG icons (no font, no CDN), `$vuetify` messages through the vue-i18n adapter, theme `system|light|dark` driven by the ui store through the module-level Vuetify instance.
- Tests: jsdom needed `ResizeObserver`/`visualViewport` stubs and a width-aware `matchMedia` (jsdom's ignores `innerWidth`); the shared Vuetify instance loses its resize listener when a test app unmounts, so tests call `display.update()`.
- Checked by hand with headless Chrome (puppeteer-core outside the repo) at 1280 and 390 px: sign-in, first-run currency, feed, account menu, settings.

### 2026-12-20 — step 5: communities, invites, roles, dev seed

- Migration 00003: `communities` (slug/title/description/policy CHECKs), `memberships` (index for walking the tree), `invites`. Additions to DESIGN §4: `invites.created_at` (listing order). Invite `expires_at` and `max_uses` are mandatory (API defaults 7 days / 10 uses; limits 1 h–30 days, 1–100).
- Authorization in one place (`internal/app/access.go`): visible = active or pending member or instance admin, everyone else 404; moderator/owner checks; `canActOn` — nobody acts on the owner or themselves, only the owner on moderators. Pending members see the community but not its members or invites.
- Invites: 16-char lowercase base32 codes (80 bits); malformed codes → 404 without a lookup. Preview `GET /invites/{code}` is public (the code is the permission) and adds the caller's membership when a token is sent. Accept is transactional: an existing active/pending member gets their membership back without using the invite, a suspended member gets 403, the use is taken with an atomic conditional UPDATE (concurrent accepts of the last use → exactly one wins, tested). An invite stops working (410 `invite_unavailable`) when revoked, expired, used up, or when its creator is no longer active or no longer allowed to invite under the current policy — so suspension disables a member's outstanding links.
- Moderation: role member↔moderator (owner only, active members only); status pending→active/suspended, active→suspended, suspended→active; `?cascade=true` (only with suspension) suspends the whole subtree via a recursive CTE (UNION, terminates on cycles), skipping members the caller may not act on but walking through them; the response lists who was cascaded.
- Privacy: member lists carry only display name and avatar — no Telegram id or username (contacts are disclosed through deals only).
- Dev seed: `gorage dev seed` (`make dev-seed`, requires `--dev`, `--dev-users-file`, new `--dev-seed-file`) applies migrations and upserts users, currencies, communities and memberships from `deploy/dev/seed.yaml` in one transaction; idempotent (tested by running twice). Kept in a file per the owner's "no dev data in code".
- SPA: Communities section (tabs on desktop, bottom navigation on phones), community cards, admin "New community" dialog with slug suggestion, community page with tabs in the URL (`?tab=`): members as the invitation tree with pending approvals and a per-member action menu (promote/demote, suspend, suspend with everyone they invited — the confirmation states how many people), invites (create with duration and uses, copy link, revoke, state chips), owner settings; `/join/:code` preview before sign-in with sign-in redirect, approval notice and pending state. Shared `UserAvatar`, app-wide snackbar, Russian plural rules for counts.
- Checked by hand in headless Chrome: Anna creates an invite → Emma joins via the link and invites Fyodor (on a phone; he is then asked for a currency) → Anna suspends Emma with her subtree; the tree shows both suspended and the toast says "Emma and 1 more".
- Notifications to moderators about pending members, and to members about approval, arrive with the outbox in step 8 (follow-up).
- File size note: `internal/api/communities_integration_test.go` (~450 lines) and `auth_integration_test.go` (~430) are long but flat test lists; split by topic if they grow further.

### 2026-12-20 — step 6: listings, visibility, feed, search, favourites

- Migration 00004: `listings` (price CHECK: free ⇔ no amount/currency, otherwise amount > 0 and a 3-letter code), generated `search` tsvector over title (weight A) + description (B) in both `simple` and `russian` configs with a GIN index, a partial feed index on `(bumped_at DESC, id DESC)` for active/reserved, `listing_communities`, `favorites` (adds `created_at`, not in DESIGN §4). Category list in code (`internal/catalog/catalog.json`, shared with the SPA like the currencies); condition also has a DB CHECK.
- **The** visibility predicate is one SQL fragment (`internal/store/visibility.go`) used by every listing query, documented with its rules. Decisions beyond DESIGN §4, made to keep the rules consistent: the *seller* must also be an active member of the shared community (suspending a seller removes their listings there; for instance listings the seller needs any active membership); banned sellers' listings disappear; sold and hidden listings are reachable by link but never in a feed; hidden ones only for the seller and active moderators/owners of the listing's communities (for instance listings: of any community the seller belongs to).
- Feed: `community` (requires active membership, else 404; shows listings posted there plus instance listings of its active members), `q` (`websearch_to_tsquery` in both configs, OR-ed), `category`, `price_type`, `min`/`max` (compared in the listing's own currency until step 13), `mine` (+ `status`, only with mine), `favorites`, opaque base64url cursor over `(bumped_at, id)`, limit ≤ 50 (one extra row fetched to know whether a next page exists).
- Prices: `shopspring/decimal` (MIT; GitHub reports NOASSERTION, the file is MIT), JSON strings, formatted with the currency's minor units (`1500.00 RUB`, `1500 JPY`); too many decimal places for the currency → 422. Status transitions in this step: draft ↔ active, draft/active → archived; publishing a draft bumps it; reserved/sold/archived/hidden listings are not editable (409).
- Seed: 21 listings in `deploy/dev/seed.yaml` across both communities and both visibility modes, incl. a draft and an archived one, upserted by seller + title. **Bug found by hand and fixed:** GORM fills `CreatedAt`/`UpdatedAt` by convention but not `BumpedAt`, so seeded listings had year-1 bump times; the seed now spreads times over the last days and `CreateListing` refuses a zero `bumped_at` (tested).
- SPA: feed with community chips, collapsible filters (category, price type, range) kept in the URL, search title, infinite scroll (`v-infinite-scroll`; jsdom needed an `IntersectionObserver` stub), listing cards with a category icon until photos (step 7), exact price formatting via `Intl.NumberFormat` on the decimal string, favourite toggle; listing page; editor (create/edit, price type toggle, currency defaulting to the preferred one, visibility with community checkboxes, publish / save draft / archive); My listings with status tabs (Active includes hidden so a seller notices moderation); Favourites; "Post a listing" in the app bar, a FAB on phones; nav: Feed, Favourites, My listings, Communities.
- Done-when checked in headless Chrome: Anna sees 14 listings (Maple House + instance), Emma 11 (Old Friends + instance); `q=стул` finds «Стулья деревянные, 4 шт».
- Follow-ups: price filter conversion (step 13); "contact the seller" (step 9); photos (step 7).

### 2026-12-20 — step 7: photos

- **Owner's decisions (DESIGN §4/§10.4 updated):** own minimal EXIF reader instead of a library (`goexif` abandoned since 2019, `dsoprea/go-exif` stale since 2022/23 with panic-based errors and stale deps, `imagemeta` maintained but compiles a full maker-note parser plus msgp/pkg/errors for one tag); keep anti-fraud metadata — perceptual hash, had-EXIF flag, camera, capture time — and **never GPS**; signed per-viewer photo URLs (the owner asked for "images through Go logic": every image is served by the Go handler after a signature and visibility check).
- `internal/media`: sniff (JPEG/PNG/WebP), 10 MiB, pixel budget (50 MP, side ≤ 20 000) checked from `DecodeConfig` before decoding (a header-only 15 000² PNG is rejected), scale with Catmull-Rom first and apply EXIF orientation to the small image, white background for transparency, JPEG q82 re-encode at 1600/400 px (no metadata survives — tested with a GPS segment and with exiftool on a real-like phone file). EXIF reader: APP1 → TIFF → IFD0 (orientation, make, model) → Exif IFD (DateTimeOriginal), every offset bounds-checked, ≤ 512 entries, printable ASCII ≤ 64; `FuzzReadExif` ran ~10M inputs clean. dHash (64 bit) over the oriented image. Processing is limited to two concurrent uploads (a 50 MP decode is ~200 MB).
- Storage: `gocloud.dev/blob` with `fileblob` (`--blob-url`, default `file://./var/blobs`; relative paths resolved by us because gocloud's opener reads `./` as a host), no sidecar metadata files, temp files next to the target (PVC-safe rename). Only `file://` is accepted until S3 (post-MVP). Cost noted: gocloud's core package compiles in gRPC and OpenTelemetry even for fileblob; accepted because DESIGN chose it for the S3 path. Fixing `go mod tidy` needed `cloud.google.com/go/compute` bumped to v1.77 (ambiguous `compute/metadata` import from an old version in the graph).
- Migration 00005 `listing_photos` (deferred unique `(listing_id, position)` for reorders, `phash` index, `taken_at` as `timestamp` — EXIF wall-clock time is not an instant). Upload takes the listing row lock to enforce ≤ 10 photos; blobs written first and removed if the insert fails; delete renumbers positions and removes blobs (failures only logged).
- API: `POST /listings/{id}/photos` (streamed multipart field `photo`; 413/422 `invalid_image`), `DELETE /listings/{id}/photos/{pid}`, `PATCH /listings/{id}/photos` `{"photo_ids"}` (must be a permutation), `GET /photos/{pid}/{size}?u=&e=&s=` without a bearer token: HMAC (truncated to 128 bit, `hmac.Equal`) over photo|size|viewer|expiry, expiry rounded to hour windows so URLs are stable for the browser cache, then the visibility predicate for the signed viewer; `Cache-Control: private, max-age=<until expiry>`, ETag/304. Photos only for draft/active listings of the seller. Listing JSON: `photos[]` with signed `thumb_url`/`full_url` (detail), `cover_url` (feed). New flag `--photo-url-secret` (≥ 32 chars; random per process with a warning outside dev).
- Seed: placeholder photos drawn in code (Go Bold font, BSD, covers Cyrillic) through the same processing; `photos:` per listing in `seed.yaml` (default 1), only for listings without photos.
- SPA: photo manager in the editor (add several, client-side type/size checks, previews, cover marker, move left/right, remove; for a new listing files are queued and uploaded right after creation), covers on feed cards, gallery with thumbnails on the listing page.
- **Bug found by hand and fixed (from step 6):** the editor's community checkboxes sat inside `v-radio-group`, inherited its model and always rendered unchecked; moved out, regression test checks the rendered state. Tests also found a `defineModel` pitfall (the model does not update inside a synchronous loop).
- Checked by hand: a 1600×1200 JPEG with EXIF orientation 6, GPS, make/model and date uploaded through the browser is stored as 1200×1600 with no EXIF at all; the DB row has camera "Apple iPhone 15 Pro" and the capture time.
- Follow-ups for step 11 (moderation): show photo-hash matches across sellers; ignore degenerate hashes (0 / −1 from flat or gradient images); orphan blob cleanup job if needed.

### 2026-12-20 — step 8: background work, outbox, interval jobs, notifier, SSE

- Migration 00006: `outbox` (nullable unique `dedupe_key`, `lease_token uuid` as the fence, partial due index), `job_runs`, `tg_updates`. No extra "failed" column: a job given up on gets `done_at` with `last_error` kept.
- `internal/queue`: `Enqueue` in the caller's GORM transaction (+ `pg_notify` on commit); `Worker` claims with one `UPDATE … FROM (SELECT … FOR UPDATE SKIP LOCKED)` that sets a lease and a fresh `gen_random_uuid()` token per row (raw pgx), runs handlers concurrently with panic isolation, finishes only `WHERE lease_token = $token` (a stale worker cannot touch a re-claimed row), exponential backoff 5 s → 1 h, `*RetryAfter` honoured, `Permanent` and exhausted attempts (12) end the job. Metrics: claimed/delivered/retried/failed by kind. `Scheduler`: fire time = `now.Truncate(every)`, claimed by `INSERT … ON CONFLICT DO NOTHING`; jobs: session cleanup (1 h), outbox/job_runs cleanup (6 h). Tests (race): 3 workers × 200 rows → each delivered once; expired lease re-claimed and the stale worker's finish ignored; transactional enqueue and dedupe; backoff/RetryAfter/permanent/panic; two replicas → one run per fire time; a 5-hour outage → exactly one catch-up run; a panicking job does not stop the others.
- `internal/notify`: `html/template` per language (`templates/en.tmpl`, `ru.tmpl`, `missingkey=error`), output valid for Telegram's HTML mode; a `Specs` registry with sample data and button paths; tests render every template in every language, check escaping and the English fallback. Outbox handler: loads the recipient, skips banned users, renders in their language, sends via a `Notifier`, then publishes a best-effort live event. Notifiers: `DevSink` (in-memory ring of 200, `GET /api/v1/dev/notifications`, dev only) and `Discard` (Telegram off, non-dev); the Telegram notifier comes in step 12.
- First real notifications (step 5 follow-up): a pending join notifies every active moderator/owner in the accept transaction (deduped per moderator); approving notifies the member.
- `internal/events`: `Publish` = `pg_notify` (in a tx: only on commit; payload ≤ 7900 bytes, ids not documents); `Hub` with one dedicated LISTEN connection per process (outside the pool), reconnect with backoff, fan-out to per-user buffered channels (slow clients drop events rather than block), outbox channel wakes the worker (also after each reconnect, since NOTIFYs are lost while disconnected). `GET /api/v1/events` SSE with a 25 s heartbeat and `X-Accel-Buffering: no`. The SPA reads it with `fetch` (EventSource cannot send the bearer token) — no new auth mechanism needed. `server.OnShutdown(hub.Close)` ends streams: shutdown with an open stream measured at 0.1 s instead of the 15 s timeout.
- Background starts only once the schema is ready (it needs the tables) and stops with a bounded wait.
- SPA: SSE parser (tested: chunks, CRLF, comments, multi-line data), live store with backoff that stops on 4xx, notifications as toasts with an action button (rendered as plain text, never HTML — tested with an `<img onerror>` payload), dev notifications page (polls; it shows every user's notifications) and a menu entry when the server is in dev mode.
- Checked by hand in three browser sessions: Emma creates an invite, Dmitry joins Old Friends → Emma's open tab shows "Dmitry wants to join…" (English) live; Emma approves Dmitry → his tab shows «Вы приняты в Old Friends…» (Russian); the dev page lists both. (A first attempt "failed" because the script approved the seeded pending Fyodor instead — the notification correctly went to him.)
- Note for headless UI scripts: an open SSE stream means `networkidle0` never happens; use `networkidle2`.

### 2026-12-20 — step 9: conversations and offers

- Migration 00007: `conversations` (unique `(listing_id, buyer_id)`), `messages` (body ≤ 2000, `offer_amount numeric > 0`, a message needs a body or an offer; partial index on unread).
- Access: a conversation is visible to its buyer and the listing's seller **through the shared visibility predicate** (`ConversationFor`, inbox query), so a suspended buyer loses the chat with the listing. Starting requires a visible, active or reserved listing that is not one's own (403 for the seller); a second "I want it" continues the same conversation (`INSERT … ON CONFLICT DO UPDATE … RETURNING`). Third parties who can see the listing get 404.
- Offers in the listing's currency, validated like prices (minor units); free listings take none; both sides may offer (counter-offer) — DESIGN §3 updated.
- Read markers: the first page of `GET …/messages` marks the counterpart's messages read; the inbox computes unread counts. Pagination by message id (newest first, `cursor` = the last id).
- Notifications: `new_message` / `new_offer` (ru/en) to the counterpart through the outbox in the same transaction — only for the first unread message of a batch (no spam per line), always for offers; `message` live event to both sides.
- API additions (DESIGN §6 updated): `GET /conversations/{id}` for the chat header; listing detail carries the buyer's `conversation_id` so "I want it" becomes "Open the chat".
- SPA: "I want it" (prefilled, editable) and "Make an offer" on the listing page with a privacy note; Messages section with an unread badge (refreshed by live events), inbox (cover, title, price, counterpart and their role, last message, unread), chat (bubbles, highlighted offers formatted in the listing's currency, read marks, older messages, Enter to send, offer toggle, live updates).
- Fixed after looking at it: the inbox showed the viewer's role next to the counterpart's name; a notification toast popped up for the chat already open; with five sections the medium-width app bar squeezed the search field — sections are icon buttons with tooltips below 1280 px.
- Checked by hand in two browsers: Clara "wants" Boris's drill → Boris sees the badge and the chat, replies with a counter-offer → Clara's open chat updates live and shows the toast elsewhere; her reply appears in Boris's chat with read marks; the dev page lists the notifications.

### 2026-12-20 — step 10: deals, waitlist, contact exchange, reviews

- Migration 00008: `deals` (partial unique index: one `reserved` per listing; price and currency both or neither), `waitlist`, `reviews` (PK deal+author, text ≤ 1000).
- Reserve: seller only, listing `active`, buyer must have a conversation about it; listing row lock + the partial unique index → two concurrent reservations: exactly one 201, the other 409 (tested five times per run). Agreed price defaults to the listing price, validated in the listing currency; the buyer leaves the waitlist.
- Contact exchange (DESIGN §8): `deal_reserved_buyer` / `deal_reserved_seller` notifications with the counterpart's link — `https://t.me/<username>` or `tg://user?id=<tg_id>` (Telegram HTML mention) — plus "Open in the app". `html/template` rewrites `tg://` to `#ZgotmplZ`, so `*URL` fields are checked (Telegram links only) and then trusted (tested, incl. `javascript:` rejected). `GET /deals/{id}`: parties only (others 404), contact only while reserved or completed.
- Complete: seller only → listing `sold`, waitlist dropped, `review_request` to both. Cancel: either side (DESIGN §3 updated) → listing `active`, `deal_cancelled` to the other side, `listing_available` to everyone waiting, waitlist cleared. Deal events go to both sides live.
- Waitlist: visible reserved listings only, not the seller (403), not the buyer of the deal (409).
- Reviews: one per side per completed deal (409 on repeat), 422 without a verdict. Profile `GET /users/{id}`: visible to oneself and users sharing an active community (others 404); counters of completed deals as seller/buyer and of positive/negative reviews, latest 50 reviews with author and role; no contacts.
- Listing detail adds `deal_id` (caller's reserved/completed deal) and `waitlisted`; conversation detail adds `buyer_id` and `deal_id`.
- SPA: "Reserve for <buyer>" in the seller's chat (price prefilled from the buyer's last offer), deal page (status, agreed price, counterpart linked to their profile, "Write in Telegram" with a note when there is no username, "Mark as sold", cancel with confirmation, 👍/👎 review, the other side's review), waitlist toggle on reserved listings, profile page, seller/counterpart names link to profiles.
- Checked by hand with two dev users: Clara offers 3000 for Boris's drill → Boris reserves from the chat → both deal pages show each other's `t.me` link → Boris marks it sold → Clara's review appears on Boris's profile; the dev page shows the offer, both contact exchanges (ru for Boris, en for Clara) and both review requests.
- Follow-up: "забронировал(а)" in the ru template is a placeholder for gendered wording (users have no gender field).

### 2026-12-20 — step 11: moderation

- Migration 00009 `reports` (adds `resolved_at` to DESIGN §4; one open report per reporter and target via a partial unique index → 409).
- Reporting: the reporter must see the target. A listing report goes to a community where the reporter meets the listing (posted there, or an instance listing whose seller is active there), falling back to the seller's communities; a user report to a shared community (no shared community → 404). Optional `community_id` must be one of those. Own listing / oneself → 422. Moderators of that community get `report_new` (not the reporter).
- Queue `GET /communities/{id}/reports?status=open|closed`: active moderators/owner only (members 403, others 404); rows carry the target, seller, reporter, resolver and the target's membership status/role.
- **Photo-hash matches** (step 7 follow-up): open listing reports list other sellers' listings whose photos are within 6 of 64 bits (`bit_count(int8send(a # b))`), ignoring degenerate hashes 0/−1, and only listings the moderator may see (the shared visibility predicate) — moderators never learn about other communities' listings. Quadratic scan, fine at community scale.
- Resolution (`PATCH /reports/{id}`; non-moderators 404, already resolved 409): `hide_listing` (active/reserved → hidden, seller gets `listing_hidden`; already hidden just closes), `suspend_user` (the user, or a listing's seller; reuses the membership rules incl. cascade and "moderators only act on members"), `dismiss` (this report only). Acting closes every open report on the same target in the community.
- A hidden listing stays hidden: deal cancel/complete now change the listing only from `reserved` (`SetListingStatus(..., from...)`), tested.
- Global ban: `PUT/DELETE /users/{id}/ban`, instance admins only, not oneself or another admin (422); sets `banned_at` and deletes all sessions in one transaction (the next request is 401, sign-in 403); listings disappear through the predicate. Admins may open any profile; profiles show `banned`.
- SPA: "Report" in a listing's menu and on profiles (community picker when there are several), Moderation tab for moderators (pending members — "approve from the same screen" — open/closed reports, photo matches with links, hide / suspend seller or user with optional cascade / dismiss), admin ban/unban on profiles.
- Checked by hand: Clara reports Boris's wardrobe → Anna gets a toast and the report in the Moderation tab → hides it → it is gone from Clara's feed and shown to Boris as "Hidden by a moderator".

### 2026-12-20 — step 11a: privacy and anti-scam (owner's addition)

- Migration 00010: `users.avatar_url` → `tg_photo_url` (never sent to clients), `name_custom`, `avatar_consent`, `avatar_key`, display name 1..64; existing names shortened to "First L.".
- One SQL identity predicate (`store.identityVisible`): self, moderators/owners of the person's communities, inviter/invitee, a reserved/completed deal. Trust card (deals, listings, rating, since, newcomer < 14 days) computed in SQL with the person. Every person in the API goes through it: listings and feeds, profile and its reviews, conversations, deals (counterpart hidden again after a cancellation), report photo matches. Instance admins see names, not avatars. `new_message`/`new_offer` say "A buyer"/"The seller" instead of a name.
- Bug found by the tests: with `embeddedPrefix:seller_` the person's `seller_id` column collided with `listings.seller_id` and the seller id arrived as 0 (same for `author_` in reviews) — prefixes are now `sp_`/`ap_`.
- Names: "First L." by default, `PATCH /me {display_name}` (1–40 chars, whitespace collapsed) sets `name_custom`, and sign-in no longer overwrites it. Avatars: `PATCH /me {avatar_consent}` copies the Telegram photo (`https://t.me/` only, redirects only within Telegram, 10 s timeout) through the photo pipeline; `GET /avatars/{uid}` checks the signature, consent and the identity predicate on every request; withdrawing consent deletes the copy.
- Member lists: ordinary members get themselves, their inviter and their invitees.
- Rate limits: `golang.org/x/time/rate` per user and process on listing/profile/member reads (120/min, burst 60, flags `--read-rate`, `--read-burst`), 429 `rate_limited` + `Retry-After`; a refused request does not consume budget. Scraping signal: distinct listings+profiles per user per hour ≥ `--scrape-threshold` (150) → `suspicious_activity` to the moderators of the reader's communities, deduped per moderator per day through the outbox key. Admins exempt. In memory, so a restart or another replica starts counting afresh — fine for a signal.
- Chat safety hints (`app.SafetyHints`): links, card numbers (13–19 digits passing Luhn), prepayment words (ru/en), and before a deal phone numbers and messengers/@handles; on the counterpart's messages only; table test + fuzz.
- SPA: hidden people shown by role with a neutral avatar and trust chips (feed cards show the track record instead of a name), chat warning box under risky messages, settings for the display name and the Telegram photo switch, a note for ordinary members about the partial invite tree, quiet retry of rate-limited GETs (≤ 2, honouring `Retry-After`).

### 2026-12-20 — step 11b: vouching and invite quota (owner's addition)

- Migration 00011: `communities.invite_quota` (default off), `memberships.suspended_at` (set only on active → suspended, cleared on reinstate; rejected requests and pre-migration suspensions stay null and penalise nobody), an index on `memberships(invited_by, joined_at)`.
- Trust card: `voucher` {deals, rating} — the inviter in a community the viewer shares (the one with most deals; none for founders) — and `invitees` {count, deals, violations} over one level of the tree in any community; violations = invitee banned + suspensions after being active + listings hidden by moderators. Two LATERAL joins in `personJoin`, so every place that shows a person gets them.
- Quota (`app.QuotaConfig`, all flags: `--invite-quota-base` 3, `--invite-quota-cap` 10, `--invite-quota-window` 720h, `--invite-quota-free-members` 50, `--invite-penalty` 720h): applies when the owner turned it on and the community has ≥ free-members active members; owners/moderators exempt; allowance = min(cap, base + distinct authors of positive reviews in the window without a direct invite link to the member), 0 during a penalty; used = joins through the member's invites in this community within the window (joins before the threshold count too). Creating a link with nothing left → 409 `invite_quota_exhausted`; preview/accept of such a link → 410 like any unusable invite; accepts lock the inviter's membership row, so concurrent joins cannot exceed it (tested under `-race`, 5 runs). `GET /communities/{id}` returns the caller's `invites` {allowance, used, left, next_at}.
- SPA: voucher and invitees lines on the listing's seller card and profiles (violations in red), quota box on the Invites tab (create disabled at 0, the date the next one frees up), the owner's switch in community settings.
- Fixed on the way: Russian plurals added in 11a had three forms while the rule expects four (zero first), so "1 сделка" read "1 сделки"; a test now checks every plural message in ru.json.
- Checked by hand: Anna turns the quota on → Clara sees "2 of 3" (she invited Dmitry in the seed); Dmitry sees Boris's card with the voucher and invitees lines and no names; the setting was turned back off afterwards.

### 2026-12-20 — step 11c: transparency without personal data (owner's addition)

- Migration 00012: `deals.seller_confirmed_at / buyer_confirmed_at / auto_completed / cancelled_by` (deals completed before it count as confirmed by both), a partial index for half-confirmed deals, `mod_journal`.
- Deals: `POST /deals/{id}/confirm` replaces `/complete`; either side first, once each (409 again); the other side gets `deal_confirm_seller` / `deal_confirm_buyer`; both → completed, listing sold, review requests. Interval job `deal-autoconfirm` (every 15 min, `--deal-autoconfirm` 168h, ≥ 1h) completes half-confirmed deals as `auto_completed`; `GET /deals/{id}` returns `autoconfirm_at` so the UI shows the date instead of "in a week". Trust cards, profiles, vouching numbers and the journal count only deals both confirmed; `auto_deals`, `cancelled`, `reservations`, `tenure` are new trust fields.
- Edit lock: the rule existed (only draft/active are editable) but was checked before the write; now `UpdateListing`, `AddPhoto`, `DeletePhoto`, `ReorderPhotos` re-check the status under `SELECT … FOR UPDATE`, so an edit cannot slip past a concurrent reservation. The dev seed bypasses it to reset listings.
- Journal: one entry per sanction in the action's transaction — `listing_hidden`, `member_suspended` (with the cascade count), `member_reinstated`, `report_dismissed`; approving/rejecting pending members is not journaled. Target = {kind, deals, positive, negative, since, invitees}. Hash = SHA-256(prev_hash ‖ canonical JSON of a fixed struct, times UTC in microseconds); appends are serialised per community with `pg_advisory_xact_lock`. `PATCH /reports/{id}` and `PATCH …/members/{uid}` take an optional `reason` (≤ 1000). The suspend-via-report path is now one transaction with closing the reports (it was two). `gorage audit verify` exits non-zero on a broken chain; tested with an edited and a deleted entry.
- Badge `own_photos` (listing detail only): photos exist, all had EXIF, one non-empty camera, no photo within 6 bits of another seller's photo in any listing (a yes/no, so the visibility predicate is not needed).
- SPA: deal page confirmation states, auto-completed mark, who cancelled; trust lines for tenure, cancellations (red when over a third) and unconfirmed deals; the badge; a lock note on the listing and a locked editor; the Journal tab for active members; a reason field in every moderator dialog (reinstating now asks too).
- Checked by hand: Boris reserves a lamp for Clara → editor locked; Boris confirms → "waiting … Dec 27"; Clara sees "the seller says…" and confirms → completed; Clara reports an iPhone, Anna hides it with a reason → Clara's Journal tab shows the entry without names and "intact".
- Postponed (owner): price statistics, suggested prices, possibly an LLM.


### 2026-12-20 — step 12: Telegram bot, Login Widget, Mini App

- Libraries (owner's choice): `github.com/go-telegram/bot` v1.32.0 (MIT, no dependencies) and `@tma.js/sdk-vue` 1.0.23 (MIT; the successor of the deprecated `@telegram-apps/sdk-vue`; its dependency tree is MIT too). The library's own webhook handler acknowledges before the handler runs, so the webhook handler is ours: constant-time secret check (401), 1 MiB limit, malformed/no `update_id` → 400, store failure → 503 (Telegram retries), stored → 200.
- Inbound: polling (`api.Start` with the last stored `update_id`, any webhook deleted first, restarted with backoff when it cannot start) and the webhook both store into `tg_updates` and enqueue a `tg_update` outbox job in one transaction (`app.Bot.Store`; it lives in `app` because `store` → `queue` made an import cycle with queue's integration tests). Residual risk in polling: the library advances the offset once it hands an update over, so an update whose storing failed is lost — logged, acceptable for local runs.
- `/start [inv_<code>]` in a private chat from a non-bot user: account created if needed (name "First L.", language from `language_code`), `bot_started = true` (not for banned users, who get no reply), `bot_welcome` with a button to the invite or the app. Everything else is stored and ignored.
- Outbound: `notify.Tee` — Telegram first (skips users without `bot_started`, HTML, link previews off, a `web_app` button only for an `https` `--public-url`; 429 → `RetryAfter`, 403 → `bot_started = false` and no retry, other 4xx → no retry, 5xx/network → retry; the token is redacted from errors), then the dev sink in dev mode.
- Config: `--telegram-mode off|polling|webhook` (default off), `--telegram-bot-username`, `--telegram-webhook-secret` (≥ 16 of `[A-Za-z0-9_-]`, webhook only), `--public-url` (bare origin; https for webhook); `gorage telegram set-webhook` (tested against a fake Bot API). `GET /api/v1/config` (public) gives the SPA the bot username and the dev flag — it replaces probing `/dev/users`.
- Bug found by the tests: the welcome template is rendered with `missingkey=error`, and without an invite the data map had no `InviteCode` key — every plain `/start` failed to render. The key is now always present.
- CSP on the SPA (planned in step 3): `default-src 'self'`, `script-src 'self' https://telegram.org`, `frame-src https://oauth.telegram.org`, `frame-ancestors 'self' https://web.telegram.org`, `style-src 'self' 'unsafe-inline'` (Vuetify's theme), no eval. The first manual run found the Login Widget turning `data-onauth` into a function with `eval`; it now runs in redirect mode (`data-auth-url` → `/signin?redirect=…&id=…&hash=…`, the SPA posts all query fields but `redirect` as strings, the backend already accepted strings).
- SPA: Login Widget on the sign-in page next to the dev switcher; Mini App mode — automatic sign-in with `initData` (a stored session of another Telegram account is replaced), "system" theme follows Telegram, native BackButton off the feed (history back, or the feed after a deep link), viewport expanded, `startapp` `inv_<code>` / `l_<id>` set the first URL before the router starts; a dismissible "start the bot" banner and a Settings card (opened with `openTelegramLink` inside Telegram), `bot_started` refreshed when the tab becomes visible again.
- Deviation: no `MainButton` — the screens keep their own buttons, and a second copy at the bottom adds nothing for now.
- The SDK adds ~40 kB (13 kB gzip) to the first load for everyone; it could be loaded only inside Telegram later.
- Checked by hand: sign-in page renders Telegram's widget iframe under the CSP with no console errors ("Username invalid" for the fake bot name), the banner links to the bot after a dev sign-in; polling with a fake token keeps the server ready, retries with backoff and never logs the token. With a real token: left to the owner (README "Telegram").

### 2026-12-20 — operations inside serve (owner's decision)

- In Kubernetes only `serve` runs, so the operational subcommands moved into it: in webhook mode every replica calls `setWebhook` at startup and retries with backoff (5 s → 5 min) until accepted; the moderation journal is verified by a daily interval job (`journal-verify`) that logs broken chains as errors and sets `gorage_mod_journal_broken_communities` (alert on the max across replicas — only the replica that ran the job updates it). `gorage telegram set-webhook` and `gorage audit verify` are removed; `migrate`, `config-check` and `dev seed` stay for local and manual use (serve already migrates at startup).
- Polling and webhook registration share one `retry` helper.

### 2026-12-26 — steps P1 and P2 (part): image, CI, Kubernetes manifests (owner's request, ahead of steps 13–14)

- A trial deployment came up, so packaging was done before FX (13) and the MVP walkthrough (14); both are still open, and prices are shown without "≈" until step 13.
- `Dockerfile` per DESIGN §13, `.dockerignore` as an allow-list, `make docker` (`IMAGE`, `PLATFORM`), `make docker-smoke` (`scripts/docker-smoke.sh`: hardened container next to a throwaway Postgres — readiness, SPA present, dev mode off, exit code 0 on SIGTERM). The image is about 10 MB compressed.
- `.github/workflows/ci.yaml`: make targets as a matrix, the smoke test, GHCR publishing only from the default branch and `v*` tags; Dependabot. **Not run yet**: it needs the repository on GitHub.
- Go directive raised to 1.27.5: `govulncheck` reported 20 reachable standard library vulnerabilities in 1.27.0.
- `examples/kubernetes/`: placeholders only. Tried as documented on a throwaway k3s 1.37 with Postgres 17: rollout, migrations, a writable photo volume as uid 65532, NetworkPolicy (a foreign namespace refused, the gateway's allowed), a rolling restart. `cnpg.example.yaml` was not applied (no operator there), and Telegram was only exercised up to "Unauthorized" with a fake token, which does not take the server down.
- Found on the way: a Service called `gorage` makes Kubernetes inject `GORAGE_PORT` etc., which the strict environment check rejects → CrashLoopBackOff; hence `enableServiceLinks: false` (reproduced with it on).
- Memory: two 50 MP photos processed at once (the limit of `app.Photos`) peak at about 850 MiB, hence the 1 GiB limit; `GOMEMLIMIT` does not lower that peak, it is live data.
- Trusted proxy CIDRs are not implemented: nothing reads the client address (rate limits are per user). Add them together with the first use.

### 2026-12-26 — step 13: currencies and FX

- `internal/fx`: ExchangeRate-API, then Frankfurter (`api.frankfurter.dev`, the current host; no RUB, KZT, GEL there). Rates are stored against USD only, everything else is a cross rate. `fetched_at` is per currency, so a fallback answer does not make the currencies it lacks look fresh.
- The job runs hourly and fetches when the rates are 12 h old: a plain 12 h job would leave a failed attempt for another half a day.
- `GET /fx/rates?base=` (signed in; 422 for an unknown code) returns `{base, rates, as_of}` without rates older than 3 days. The price filter converts in SQL and keeps using older rates; listings without a rate fall out of it. A user without a preferred currency compares amounts as they are.
- SPA: `ApproxPrice` on cards, listings, chats, offers and deals; whole units from 100 up; the attribution link under every page while there are rates.
- Seed: a static table dated 12 h back, so that offline runs show estimates and online ones refresh at once.

### 2026-12-26 — step P2 (rest): tracing and hardening

- `internal/tracing`, `--otlp-endpoint`, `--trace-sample-ratio`. **Deviation:** no `otelhttp`; its spans carry URL paths (invite codes), client addresses and, for the Bot API, the token. Spans cover requests, outbox deliveries and interval jobs; errors are marked without their text; access log lines carry `trace_id`.
- Metric and span method labels are limited to the known HTTP methods: a client could create a time series per made-up method.
- `nosniff` and `Referrer-Policy: same-origin` on every response, `no-store` on JSON.
- `tg_updates` are deleted after 30 days (they hold what people wrote to the bot).

### 2026-12-26 — step 14: MVP acceptance

- `docs/MVP-CHECKLIST.md` and the same path as `TestMVPWalkthrough`, which runs the real `serve` over the dev seed.
- README followed in a clean clone (`make db`, `make dev-seed`, `make run`), then the feed, a listing, filters, settings, communities and chats opened in headless Chrome: no console or CSP errors, live rates fetched.
- For publishing: README rewritten, `SECURITY.md`, `CONTRIBUTING.md`, issue template; the history squashed into one release commit; gitleaks reports only made-up test constants; all Go dependencies in the binary are MIT, BSD or Apache-2.0.
- Not covered: a real bot (sign-in widget, Mini App, webhook) and the CI workflow on GitHub (checked with actionlint only).

### 2026-12-26 — visible name (owner's decision)

- Users see **Garage Sale** in the web UI, the Mini App and the bot's messages, in both languages. The project, binary, configuration, metrics and storage keys keep `gorage`, so nobody is signed out.

### 2026-12-26 — first trial deployment: the profile photo switch

- Telegram sends Mini Apps an SVG with initials as `photo_url` for people whose photo is missing or hidden from the bot. It counted as a photo, so the switch was active and failed with 422. `app.HasTelegramPhoto` now ignores `.svg` (also those already stored), the hint explains the privacy setting, and a failed download is logged without its URL.

### 2026-12-26 — first trial deployment: picking up new releases

- A Mini App left open (or minimised) kept running the release it was opened with, and after a deploy a screen not visited before could not load its file. `web/src/update.ts` compares the running entry script with the current `index.html` (at most once a minute, on return to the foreground and on navigation) and reloads: at once on screens without input, otherwise on the next navigation; a missing chunk reloads into the target screen. No API change; one reload a minute at most, so a stale cache cannot cause a loop.
- `index.html` is `no-store` instead of `no-cache`. The `startapp` link is followed once per launch, so a reload does not jump back to the invite.
- Checked in headless Chrome by swapping the binary under an open page; not in Telegram's own web views.
- The Mini App now signs in once per launch, as DESIGN §5 says; it used to skip that with a stored session, so a new username or photo never arrived. Refused launch data keeps one's own stored session and drops anyone else's. A failed photo switch reloads the profile and says what went wrong.
- For a hidden photo the Login Widget sends a `.jpg` link that answers 404 (seen in the trial). A 404 or 410 now clears `tg_photo_url`, so the switch turns off with the privacy hint; other failures keep it for another try.

### 2026-12-27 — step F1: self-hosting with Docker Compose

- `examples/compose/`: the published image, Postgres 17 on a network without a way out, Caddy for HTTPS; `init.sh` (generates secrets, never replaces `.env`), `backup.sh`, `restore.sh` (reads both archives to the end before deleting anything), a README from an empty server to the first community.
- The photo volume belongs to root when created and the image has no shell, so a one-off `photos` service (the Postgres image) hands it to uid 65532; the backup scripts reuse it.
- `make compose-smoke` runs all of it on free ports, also in CI: HTTPS with Caddy's local certificate, backup, a refused broken backup, restore.
- **Not covered:** a real domain with Let's Encrypt, a real bot, and somebody who has not seen the project following the README, which is what "done when" asks for.
- Backups are plain files with personal data and secrets; the README says so. Encryption comes with F2.

### 2026-12-27 — step F2: portable community

- `internal/portable`: an age-encrypted tar with one JSON document and the photos. `gorage rescue-key create`, `gorage community export`, `gorage community restore`. Migration 14: `uid` columns, `communities.journal_id`, `users.tg_id` nullable.
- Restore only adds: existing accounts stay as they are, a community that is already here is left alone. The database is written only after the whole file has been read and authenticated.
- Buyers from other communities become a nameless "Member" (a user without `tg_id`), and chats with them are not exported. When their own community arrives, the nameless user becomes the real one, unless that person already has an account here: then the old deals stay with the nameless one. **Follow-up:** merge the two.
- Listings for the whole old server become listings of the community. A ban becomes a suspension.
- Not exported: invite links, favourites, sessions. A test lists every column left behind, so a new one needs a decision.
- Keys are age's hybrid (post-quantum) ones: exports may be kept for years. The key file has no passphrase.
- Checked by re-exporting a restored community and comparing it with the original, by signing in to the new server over HTTP, and in containers (`make compose-smoke`).

### 2026-12-27 — step F3, part 1: connecting servers

- `internal/federation`: Ed25519 server key, signed card, one-time pairing code, signed requests and answers. Only https to public addresses unless `--dev`; no redirects. Migration 15: `server_identity`, `servers`, `backup_links`.
- The flow of FEDERATION §3 for the owner (community → Backup) and the admins (Settings). An owner who is the admin needs no second approval, which today is the usual case: only admins create communities.
- Connected servers greet each other hourly and on every change, saying where they are and which links are alive. Repeating it is harmless, so a lost message needs no queue. A new address counts once the same key answers there.
- `--server-name`; without `--public-url` all of this is absent.
- Tested with two servers and two databases: wrong, expired, replaced, reused and stolen codes, a stranger's requests, disconnecting from either side, a move.
- **Nothing is copied yet**: that is part 2.

### 2026-12-27 — step F3, part 2: locked copies

- A copy is a set of items: `index` (settings, member list with Telegram ids, journal; readable) and one locked file per person, avatar, photo and chat. The index does not say whose the photos and chats are, only how many there are and how large. A person's file also has what they bought, without the seller's description.
- Each locked item is signed by the main server inside the encryption: anybody can encrypt to a public key, so without it a backup could make items up or pass one person's off as another's. The backup in turn refuses anything readable except the index.
- Every `--backup-interval` (1 h) only what changed is sent, in batches of about 4 MiB; an interrupted copy goes on where it stopped. What was sent is remembered as digests on the main server only.
- The backup keeps replaced and deleted items for 7 days, one version a day. `--backup-max-size` (5 GiB per community) guards its disk; after disconnecting its admin can delete the copy.
- Rescuers and their public keys: migration 16, community → Backup. Without a key nothing is copied and the page says so. A new or dismissed rescuer means that everything is locked and sent again.
- Requests are now authenticated before their body is read, and only connected servers may send large ones.
- Copies, greetings and the cleanup run in a scheduler of their own: jobs run one after another, and a first copy must not delay deals.
- **For F4:** the rescuer's program needs the main server's public key to check items; it has to get it from somewhere other than the backup.

### 2026-12-27 — step F4: the probe

- Telegram's third-party signature works as documented: a real launch from a `?startapp=probe` link, in Telegram Web, verified with Telegram's public key and the bot's id alone, `start_param` included. With another bot's id it fails. `auth.VerifyProof`; repeat with `TG_PROOF_FILE` and `TG_PROOF_BOT_ID`.
- **Open question for the owner:** the signature proves that somebody opened a link, not that they pressed a button. A backup's admin who gets the community's owner to open a prepared link has a valid "switch". Decided for the switch: a main server that is alive gives way only after the owner confirms there (FEDERATION §5). For "Recover my data" the rescuer's program reminds them to ask the person first (FEDERATION §8).

### 2026-12-27 — step F4: switching and recovery

- Migrations 17 (who leads, with a term number) and 18 (recovery requests, rescue codes). A community that has moved is read-only by a database trigger, not by checks in every handler; the API answers 409 `community_moved`.
- The proof is Telegram's launch data without its `hash`, so whoever receives it cannot sign in with it. It names the action, the community, the server and the term, and is good for 10 minutes.
- **"Alive" means:** a main server gives way by itself only if it had been down for at least an hour around the switch. A restart is therefore not a disaster. Refusing a claim disconnects the backup, and it steps down.
- `/kept`: communities this server keeps for others, the switch, "Recover my data", and for the owner and rescuers the requests and the command. `gorage rescue open` does the opening; the main server's key comes from the key file (`rescue-key create --server`), not from the backup.
- **Not covered:** the whole flow with real bots on two servers; that is for the trial after F6.
- **Limits:** a server that has, or had, a community cannot become its backup again yet; other backups hear of a switch only from the old main server until F6; the rescue key file has no passphrase.

### 2026-12-27 — step F5: consent and readable copies

- Migration 19. The answer is a row on the main server, per member and backup; it goes with the membership, so whoever comes back is asked again. No message from a backup can set it. The bot asks at once, after 3 and after 6 days; the community page asks until there is an answer.
- An item is either locked or readable, never both; both kinds are signed by the main server, and a backup refuses anything else. A chat is readable if both sides allowed.
- **Hidden people:** in the readable items of others they have a different random-looking id in every deal (HMAC with the server's key: the backup knows the real ids). When they recover their own item, the merge puts them in place of the nameless one. Reports about them are left out and do not reach the new server that way.
- After a switch, readable data is added at once and photos within a minute (a job, repeatable). Before a switch, `/kept` shows those who allowed it their listings and deals with contacts.
- **Deviation:** copies are renewed every 5 minutes instead of going through the outbox. A copy already is a comparison of everything with what was sent, and a second path for the same data would have to agree with it.
- **Limit:** what a backup received before a withdrawal stays there as a replaced version for up to 7 days, longer if its admin is dishonest. The UI says so.

### 2026-12-27 — step F6: introductions

- Migration 20. A server that agreed (`introduce` in its signed card) is named in the hourly answers of those who know it. A new or newer card counts after the server at that address has proved its key. `/servers`: names, current and former addresses, for signed-in members; the admin also sees who introduced whom and can block.
- A change of name, address or consent is announced within a minute to everybody known. A server that did not agree never shows itself to servers it only heard of.
- Limits: 200 cards per answer, 10 new addresses tried per greeting, 100 servers per source, 1000 in all; forgotten after 90 days of silence.
- Dave's case is a test with three servers (`TestFindAMovedServerThroughAnother`).
- **Limits left:** a second backup hears of a switch only from the old main server, so with that one gone for good it still offers the switch itself (the higher term, then the owner, wins once they meet). Servers that were unreachable when an admin withdrew consent keep the old card for up to 90 days.
- Tried with three real processes and databases: pairing, the first copy, consent, introductions; then Alice's stopped, Bob's moved, and Carol's showed the new address within a minute. Seen there: servers get to know each other at the hourly greeting, so if the one in between disappears within the first hour, they may not have met.
- **Not covered:** switching and recovery with real bots (Telegram's signature needs one per server); so far only tests with a stand-in key, and the probe of F4.

### 2026-12-27 — federation: trial with real bots

- Two servers behind Cloudflare, each with its own bot. The owner connected them, declined to let the backup read their data, and made a rescue key. The main server was stopped (its uptime record moved back three hours to stand for a long outage); the owner switched to the backup in Telegram, asked for their data and opened it with `gorage rescue open`; the listing and its photo arrived.
- The old main server gave way two seconds after it was started again, became read-only and points to the new one. No unexpected warnings on either side.
- Migrations 14–20 on the real (small) database: 60 ms.
- **Not tried with real bots:** a switch while the main server is alive, a rescuer who is not the owner, a chat between two people. Covered by tests.

### 2026-12-27 — step F7: handing the owner's role over

- Owner's decisions: the other person has to accept; the previous owner stays as a moderator and a rescuer; an owner who has disappeared cannot be replaced; a switch by the previous owner on a backup with an old copy waits for the new owner.
- Migration 21, `ownership_transfers`: the waiting offer and the accepted ones, needed to recognise such a switch. `ownership_offer` in the community's JSON for its two sides; notifications for the offer and both answers.
- Changes of role and status now lock the community's row: otherwise a moderator's action at the moment of accepting could leave it without an active owner.
- A change of owner makes the next copy due at once.
- **Limits:** the history of changes does not travel to a new main server, so there a third backup with a copy older than the change gets no such question. Loading the dev seed again after a hand-over leaves two owners in the dev community.
- `internal/app/leads.go` is over 440 lines; worth splitting into the backup's and the main server's side.

### 2026-12-29 — web: fixes from a review of the UI and of production logs

- Phones: the unread badge is in the bottom bar too; the floating "+" no longer covers the chat's send button; the inbox shows a short date, so titles are readable.
- The inbox and the Moderation tab showed a progress bar forever when loading failed; now a message with a retry (`components/LoadError.vue`). A failed refresh keeps the inbox that is already shown.
- The brand colour in the light theme is darker (`#a84f12`) and the dark theme has dark text on orange: at least 4.5:1, checked by a test. The logo is unchanged.
- Logs of the running server, 2026-12-27 to 29: no 5xx, panics or restarts; little traffic and no photo uploads, so a weak check.
- Follow-ups found on the way: see the entry "owner's decisions after the review".

### 2026-12-29 — web: signing in from a phone

- A tester needed several attempts. By the logs the server refused nothing: from an iPhone they opened the invite in Safari four times in two minutes, and no widget sign-in reached the server. Then they started the bot and got into the Mini App, which knew nothing of the invite. The widget worked at 16:52, about four and a half minutes after the first visit. Starting the bot is not required for the widget.
- What went wrong in the browser is not known: the widget's steps happen between the browser and Telegram. The likely cause is its way on a phone (a second tab, a phone number, a confirmation in Telegram and back).
- The sign-in page now has "Open in Telegram" with the invite or listing in the link (`miniAppLink`), first on phones, and says how the widget's confirmation works.
- **Not tried:** the button with a real invite in Telegram on a phone.

### 2026-12-29 — owner's decisions after the review

- **Lost connection:** the live store announces a stream that came back (`RECONNECTED`); the unread badge, an open chat and an open deal reload then. A chat that missed more than a page starts over instead of hiding the gap.
- **Retry:** every main screen says that loading failed and offers a retry (`loadErrors.test.ts`). The chat, the deal and the profile used to load forever, and the listing editor offered an empty form that could be saved over the listing. Not covered: the smaller backup and rescue cards, which only show a toast.
- **API:** `GET /communities/{id}/lead-claim` answers 204 when there is nothing to decide; 403 and 404 for others as before. Tabs with the old code read 204 as "nothing" too.
- **Logs and metrics:** `job done` is at DEBUG. The SPA is labelled `web:page` and `web:file`; `unmatched` is left for a missing asset or a wrong method. The server cannot tell a page that does not exist from one that does, so probes for `/wp-admin` count as `web:page`.
- **Sign-in events** (`web/src/rum.ts`): if the operator adds Grafana Faro, the page reports `signin_shown`, `signin_widget_loaded` / `_failed` / `_opened`, `signin_open_miniapp`, `signin_ok`, `signin_failed` with fixed words and error codes only. Without Faro nothing is sent. "Loaded" means that Telegram's frame answered, even with an error text inside; what happens in Telegram's own window stays unseen.
- Checked in headless Chrome: the events with the real Faro scripts under our CSP; a message sent while the server was restarting appeared in the open chat by itself.

### 2026-12-29 — members by invite: grouped, suspended together (owner's request)

- Migration 22: `invites.uid`, a random public number, and `memberships.invite_uid`. The tree shows "Invite #…" between the inviter and the people who came by it; the Invites tab shows the same number. The code is never in the member list.
- Members who joined earlier get their invite where only one invite of their inviter was usable at that moment; the others stay directly under the inviter, as do members of restored communities (invites are not copied).
- An ordinary member does not see by which invite their inviter came.
- `POST /communities/{id}/invites/{uid}/suspend`: a moderator suspends everyone who came by an invite with everyone they brought in, and the invite is revoked (`internal/app/invite_group.go`). Reinstating is still one person at a time.

### 2026-12-29 — accepting an offer, price history (owner's request)

- Migration 23. The other side can accept the last offer in a chat (`internal/app/offers.go`); a newer offer or a change of the listing's currency voids that. The reservation dialog starts from the accepted price and says whether there is one; before, it took the buyer's last offer even after a counter-offer. The seller can still type another price.
- `listing_price_history`: the previous price is kept in the transaction of the edit. Changes before the migration are unknown. The owner decided that everyone who sees the listing sees it, on the listing page. Migration 24 marks the prices that were published; those only a draft had are never returned. The page draws them as a step line (`PriceHistory.vue`, plain SVG, no library) with the list beneath; prices in several currencies are only listed. The line starts at the first publication (migration 25, `listings.published_at`; for earlier listings an estimate: the last publication, or the first change of a published price if that was sooner).
- Both travel with exports and backups (`past_prices`, `accepted_at`; the format number is unchanged, older servers ignore them). A buyer's own item does not contain the past prices.
- `ChatView.vue` is over 300 lines; the offer moved to `OfferLine.vue`. The reservation dialog is the next candidate.

### 2026-12-29 — privacy and trust page (owner's request)

- `/privacy` shows `docs/privacy/{ru,en}.md`. A small Vite plugin renders them with `marked` (MIT, build only), so the browser gets HTML and no parser. The Docker build context now includes `docs/privacy`.
- The text was checked against the code. It says openly that chats are not end-to-end encrypted, that an account cannot be deleted or exported from the app, and that most data has no retention limit.
- The page names no operator: it says "the server's administrator". Contact details would need a setting.

### 2026-12-29 — step G1: data export, deleting a listing

- Migration 26 (`listings.deleted_at`): a listing with deals, or hidden by moderators, keeps its row without content; the visibility predicate excludes it. Everything else is deleted for real, files included.
- Deleting is refused while a report is open: otherwise a fraudster could erase the evidence first.
- `GET /me/export` (`internal/store/personal.go`). `TestExportCoversEveryTable` fails when a new table refers to people and nobody decided whether it belongs in the export. Reports about the person are not included; the policy says so.
- In Telegram's own browser the download may not start; the page says to use an ordinary one.
- Decided by the owner: hashes of banned people are kept for a year, as a setting.

### 2026-12-29 — steps G2–G4: deleting an account, retention, policy

- Migration 27. `internal/store/account.go` erases a person in one transaction; an hourly job does it when due. The row stays nameless only if deals, reviews or messages of others refer to it. `refuse_moved()` lets erasure through in communities that moved away.
- `TestErasedAccountLeavesNothing` looks through every table for the person's id, name and username.
- `erased_bans` keeps the HMAC of a banned or suspended person's Telegram id. Its key is in the same database: it protects a leaked table, not from the administrator.
- Retention: a daily job (`--chat-retention`, `--ban-retention`, 8760h each).
- A backup without any rescue key used to stop copying completely, so deletions did not reach it. Now they do; new locked data still waits for a key.
- Policy: contact and periods come from the server's settings; legal bases, rights, 18+, local laws. The author of a hidden listing now gets the moderator's reason.
- Not covered: a disconnected backup keeps its last copy until its administrator deletes it. Listings and photos have no retention period on purpose: their owners decide (and the policy says so).
- Afterwards: a suspended member, or somebody whose request was declined, is told so with the reason. A disclaimer in the policy. A ban on the whole server needs a reason: it goes to the person (last notification, and at sign-in) and into the journals of the communities they are active in. Migration 28.
- The buyer is warned when the seller reserves at another price than the accepted one (`deals.accepted_price`). Cancelling for that still counts as the buyer's cancellation.

### 2026-12-30 — deletion requests of banned people (owner's request)

- Migration 29, `deletion_requests`. A banned person now gets a session that opens only `requireAccount` routes; every other route answers 403 `banned`. After an erasure the sign-in itself is refused, by the hash.
- A ban holds an erasure scheduled before it. A person who is only reported is held for up to 30 days (below).
- The policy asks people not to trade what the law of either side's country forbids.
- Migration 30. Unresolved reports put an erasure off (`internal/app/holds.go`); staff and the person are told.
- Cancelling over a raised price counts as the seller's (`internal/store/consent_price.go`). Closed ways around it: a lower or unchanged price gives no free cancellation; it is the seller's mark rather than nobody's, so raising the price is no way to drop a buyer; neither an unanswered newer offer nor a last-minute edit of the listing changes the consent; the seller's own "handed over" does not end the buyer's right; the buyer's "received" or 3 days do.
- Known: if both agree on a higher price outside the app, the buyer can still cancel at the seller's expense. The seller avoids it with a new offer in the chat that the buyer accepts.

### 2026-12-30 — hand-over code (owner's idea)

- Migration 31. One code, shown by the buyer: it means "I have the item". The seller enters it, so the buyer cannot confirm by themselves, and the seller cannot without the buyer.
- The QR code is a link for the phone's own camera (`t.me/<bot>?startapp=d_<id>_<code>`, or the website without a bot): the app asks for no camera access. `uqr` (MIT, no dependencies) draws it.
- Optional on purpose: things are left at the door or handed over through relatives. It does not prevent two accomplices from faking a deal.

### 2026-12-30 — experienced members and warnings (owner's request)

- Migration 32. `app.TrustMarks`, a daily job; `--trust-weights`, `--trust-threshold`.
- The holder does not see the mark, and the export leaves it out on purpose: the policy says so and sends people to the administrator. A person has the right to be told when they ask.
- `POST /users/{id}/warnings`; a report can also end with a warning.
- Known: a friend can tell somebody about their mark. Warnings and marks do not move to another server with the community; the marks are computed anew there.
- Afterwards (migration 33): renamed to "experienced member", since next to "reliable" everybody else looked unreliable; an opt-out in the settings; the calculation for the administrator.
- `docs/privacy/assessment.md`: a template for whoever runs a server, covering all processing, not only the mark.

### 2026-12-30 — search, fixed prices, footer (owner's requests)

- Migration 34. With the "C" locale, which CloudNativePG gives databases, Postgres does not fold the case of Cyrillic: the search was case-sensitive in production and not in tests. Text and query now go through `search_norm` (ICU), and test databases have the "C" locale.
- Search also finds parts of words, English word forms, "ё" as "е" and category names (`internal/store/search.go`, `internal/catalog/names.go`). Still by date, not by relevance; typing mistakes are not corrected.
- A fixed price takes no offers, on the server too; waiting offers cannot be accepted once the seller fixes the price.
- The desktop footer has the copyright and the version (`version` in `GET /config`).
- Layout pass over every screen and dialog (about 75) on a phone and a desktop, with long names and prices. Vuetify 4 has no `text-h5`, `text-body-2` and the like, and they failed silently: headings and small print had the browser's sizes. Replaced by the new names; `web/src/styles/classes.test.ts` keeps the old ones out. Titles and names wrap instead of being cut, status chips and row buttons go below the text on phones, labels stand above the values.
- A listing's own status ("Reserved") is worded apart from the tabs of "My listings" (plural in Russian).
- The credit of the rates API is in the desktop footer, without the "approximate" sentence (it is the link's tooltip now, "≈" says the same); phones keep it at the end of the page. `ChatView.vue` is still over 300 lines.
- Dependencies: what Dependabot proposed, except TypeScript 7 (`vue-tsc` 3.4.5 still loads `typescript/lib/tsc`, which 7 does not export; try again with a later `vue-tsc`). Node 26 for the image and CI. The `overrides` in `web/package.json` lift `glob` and `minimatch` under `js-beautify` past their advisories; drop them once `js-beautify` does it itself.
- Whoever switches their "experienced member" mark off no longer sees the marks of others (owner's decision). Known: somebody may switch it on for a look, but their own mark then has to be earned back with the usual delay.

### 2027-01-02 — a comma in prices (owner's report)

- Phones with a comma region have no point on the numeric keypad, so a price with cents could not be typed. Every price field and the price filter take a comma now (`web/src/listings/amount.ts`); the API still gets a point.
- A comma counts only before one or two digits, three for currencies that have them (KWD, BHD, …): "1,500" euros stay an error rather than becoming 1.5.
