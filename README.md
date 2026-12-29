<p align="center"><img src="logo.png" alt="gorage logo" width="200"></p>

# gorage

[![CI](https://github.com/maniack/gorage/actions/workflows/ci.yaml/badge.svg)](https://github.com/maniack/gorage/actions/workflows/ci.yaml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A self-hosted garage-sale marketplace for closed communities: neighbours and trusted people list
things they no longer need; other members buy them, take them for free, or negotiate a price.
It works in a phone browser and inside Telegram as a Mini App.

<p align="center">
  <img src="docs/images/feed.png" alt="The feed" width="640">
  <img src="docs/images/mobile.png" alt="The feed on a phone" width="184">
</p>

- **Closed by design.** Invite-only communities with an invitation tree; a member vouches for those
  they bring in, and a moderator can suspend someone together with their invitees.
- **Private until a deal.** Names, photos and contacts stay hidden behind a trust card until the
  seller reserves an item for the buyer; then both get each other's contact.
- **The whole path of a sale.** Photos, search, filters, favourites, in-app chat with offers,
  reservations with a waitlist, two-sided confirmation, reviews.
- **Any currency.** The seller's price stays as it is; others see an estimate in their own.
- **Moderation in the open.** Reports, and a tamper-evident journal without personal data.
- **Simple to run.** One Go binary with the web app inside, plus PostgreSQL. Russian and English.

There are no payments, escrow or delivery: people settle the money and the hand-over themselves.

**Status:** feature-complete for a first release, not yet proven by long use. The design is in
[docs/DESIGN.md](docs/DESIGN.md), the history of decisions in [docs/PLAN.md](docs/PLAN.md).

## Local run

Requirements: Go 1.27.5+, Docker (for Postgres and integration tests), Node.js ≥ 24.15 (for the SPA).

```sh
make help      # list of targets
make check     # gofmt, go vet, unit tests
make lint      # golangci-lint
```

Run the server locally in dev mode (app on `127.0.0.1:8080`, ops on `127.0.0.1:9090`):

```sh
make db        # Postgres 17 in docker compose on 127.0.0.1:5432 (PG_PORT=... to change)
make dev-seed  # migrations + dev data: 6 users, 2 communities with an invitation tree
make run       # builds the SPA and the binary, applies migrations, serves http://localhost:8080
curl localhost:9090/healthz   # liveness
curl localhost:9090/readyz    # readiness (fails while dependencies are down)
curl localhost:9090/metrics   # Prometheus metrics
```

`make db-down` stops the database (data stays in the `gorage_pgdata` volume).
Migrations can also be run explicitly: `gorage migrate up|down|status`.

Sign in by picking a dev user on the start page. [docs/MVP-CHECKLIST.md](docs/MVP-CHECKLIST.md) walks
through every feature with them.

For frontend work, `make dev` runs the Go server and the Vite dev server with hot reload together;
open http://localhost:5173 (Vite proxies `/api` and `/telegram` to the Go server).
`make web-test` type-checks the SPA and runs its unit tests.


## Configuration

Every setting is a flag of the root command; values resolve as
**flag > `GORAGE_*` env > YAML file > default**. The YAML file (`--config` / `GORAGE_CONFIG`)
is flat, with keys equal to flag names using `_` instead of `-`:

```yaml
listen: 127.0.0.1:8080
ops_listen: 127.0.0.1:9090
log_level: debug
```

Secrets — the database DSN and the Telegram bot token (`GORAGE_TELEGRAM_TOKEN`, enables
Telegram sign-in) — are redacted by `config-check`. The DSN in particular: pass it as `GORAGE_DB_DSN` rather than a flag (flags are visible
in the process list); `config-check` prints it redacted. With the database down at startup,
`serve` keeps running with `/readyz` failing and applies migrations once it is reachable
(`--migrate=false` disables that).

Photos are stored under `--blob-url` (default `file://./var/blobs`). Photo URLs are signed with
`--photo-url-secret` (≥ 32 characters, `GORAGE_PHOTO_URL_SECRET`); without it a random secret is
generated per process, which is fine for one local instance but breaks URLs on restart and across
replicas.

Exchange rates come from [ExchangeRate-API](https://www.exchangerate-api.com) with
[Frankfurter](https://frankfurter.dev) as a fallback; users never cause a request to them.
`--fx-provider none` turns fetching off: prices are then shown without estimates.

`--admin-name` and `--admin-contact` (an e-mail address or an https link) are shown on the privacy
page as whoever answers for people's data; set them on every server that others use. Chats are
erased `--chat-retention` (8760h, a year) after their listing was closed; `--ban-retention` (8760h)
is how long a ban outlives a deleted account.

Members with a good record are marked as experienced. What counts, and how much, is in
`--trust-weights` and `--trust-threshold`. The defaults are public like this code, so set your own if
the mark is to be hard to game. The policy tells members what counts; an administrator sees the points
on a profile and must explain them to a member who asks.

Traces are exported over OTLP/HTTP when `--otlp-endpoint` is set (the full URL, e.g.
`http://collector:4318/v1/traces`); `--trace-sample-ratio` (0.1) is the share of requests recorded.
Spans, logs and metrics name routes only: no paths, client addresses or message texts.

Unknown YAML keys and unknown `GORAGE_*` variables are errors. `gorage config-check` validates
the configuration and prints the effective non-secret values; `gorage --help` lists all flags.

`--dev` enables local-only features and refuses to start unless `--listen` is a loopback address.

## Telegram

`--telegram-mode` is `off` (default: notifications go to the dev sink only), `polling` or `webhook`.

**A real bot on a laptop** (polling; no public address needed):

```sh
export GORAGE_TELEGRAM_TOKEN=...   # from @BotFather; never put it in a file under git
make run DEV_FLAGS='--config deploy/dev/gorage.yaml --telegram-mode polling --telegram-bot-username <your_bot>'
```

Send `/start` to the bot: it creates your account, replies with a welcome and from then on
delivers your notifications (they also stay visible in the dev sink). The web app on `localhost`
cannot use Telegram sign-in, so to act as yourself there, add yourself as a dev user in an
untracked copy of the users file and sign in through the dev switcher:

```sh
mkdir -p var && cp deploy/dev/users.yaml var/users.yaml   # /var is gitignored
# append: - {tg_id: <your Telegram id>, display_name: Me, language: ru}
make run DEV_FLAGS='--config deploy/dev/gorage.yaml --dev-users-file var/users.yaml --telegram-mode polling --telegram-bot-username <your_bot>'
```

The fake dev users never reach Telegram: they have not started the bot.

The Login Widget and the Mini App need an HTTPS address that Telegram can reach: run a tunnel to
`localhost:8080`, set it as `--public-url`, register the domain with `/setdomain` in @BotFather
(widget) and as the Mini App URL (`/newapp`). Without that the widget shows "Bot domain invalid".

**Production** (webhook): set `--public-url https://…`, `--telegram-webhook-secret` (≥ 16 of
`A–Z a–z 0–9 _ -`, `GORAGE_TELEGRAM_WEBHOOK_SECRET`), and every replica registers the
webhook itself when it starts — no separate command or Job is needed.

## Your own server

**One server, step by step, no Kubernetes needed: [examples/compose](examples/compose/README.md)** —
HTTPS, backups and updates included.

`make docker` builds the image (distroless, non-root, runs with a read-only root filesystem);
`make docker-smoke` starts it next to a throwaway Postgres and checks it, `make compose-smoke` does the
same for the Compose setup. For a cluster: [examples/kubernetes](examples/kubernetes/README.md).

## Documentation

- [docs/DESIGN.md](docs/DESIGN.md) — design, the source of truth.
- [docs/privacy](docs/privacy) — what is stored and who sees it, as shown in the app. Whoever runs a server fills in
  the [assessment](docs/privacy/assessment.md) there and keeps it; it is not shown.
- [docs/PLAN.md](docs/PLAN.md) — implementation plan and progress log.
- [CONTRIBUTING.md](CONTRIBUTING.md), [SECURITY.md](SECURITY.md) — how to take part, how to report a vulnerability.
- [CLAUDE.md](CLAUDE.md) — development rules (humans and agents).

## License

[MIT](LICENSE). Dependencies must use permissive licenses (MIT, BSD, ISC, Apache-2.0 and similar);
no copyleft or "open core" UI kits.

The logo was generated with an AI image tool and depicts the Go gopher, a character designed by
Renée French and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
