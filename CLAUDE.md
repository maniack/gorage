# gorage

A garage-sale marketplace for closed communities: Go backend, Vue 3 SPA / Telegram Mini App, Telegram bot, PostgreSQL.

- Design: `docs/DESIGN.md` — the source of truth. Change only with the owner's agreement.
- Implementation plan and progress: `docs/PLAN.md` — start every development session there.

## Workflow

- One PLAN.md step per session unless the owner says otherwise. Tick it and add a Log entry when done.
- Write tests before or alongside the implementation, not after. Cover negative paths (401, 403, 404, validation errors).
- After each step: `make check lint` green (+ `make test-int` if the DB is affected, `make web-test` if `web/` is affected) → local commit. **Never push** without the owner's explicit approval.
- One logical change per commit; conventional subjects (`feat(scope): …`, `fix: …`, `docs: …`).
- A decision that is not in DESIGN.md / PLAN.md and changes the DB schema, API contract, authorization or privacy — stop and ask.
- A library probe failed or a library looks unmaintained — stop and describe it; do not silently work around it.
- If something feels like a patch on a patch, stop and raise it. Pushback on the design is welcome when it is wrong.
- A file growing beyond ~300 lines is a signal to consider splitting it; mention it in the Log.

## Rules

- Code, comments, docs, UI source strings and commit messages are in English. UI text is localized via vue-i18n (ru, en); bot templates in ru and en.
- No CGO: everything builds with `CGO_ENABLED=0`.
- The project is MIT-licensed: dependencies must be permissively licensed (MIT, BSD, ISC, Apache-2.0, …); no copyleft and no freemium/"open core" libraries.
- Prefer ready-made, maintained libraries over own code. Check the latest version and maintenance before adding one (`proxy.golang.org/<module>/@latest`, `gh api repos/<owner>/<repo>`, `npm view`), not from memory.
- Users see the name **Garage Sale** (web UI, Mini App, bot messages); `gorage` is the project, the binary and the technical prefix.
- The project is universal: no addresses of a specific cluster, cloud or provider in code or default configs.
- Secrets, tokens, DSNs and message bodies are never logged or committed. Session tokens are stored only as hashes.
- Money and exchange rates are decimals (`numeric` / `shopspring/decimal`), never `float64`. Instants are UTC.
- Listing visibility is enforced in SQL through the single shared predicate; never filter after fetching.
- Errors are wrapped with `fmt.Errorf("...: %w", err)`; `context.Context` is the first argument.
- Logs: `log/slog` with structured fields; no `fmt.Print*` in production code.
- `_ =` is prohibited for calls that write to the DB, enqueue, or send over the network.
- Validate at system boundaries (HTTP handlers, config loading); trust internal invariants.
- Comments explain *why*, not *what*.
- Go idioms: `any`, `errors.Is` / `errors.As`, `slices` / `maps`, `for i := range n`, `t.Context()` in tests, `wg.Go(fn)`.
- Tests: stdlib `testing` + `go-cmp`, table-driven; integration tests use the `integration` build tag and Postgres via `testcontainers-go`. No DB mocks in integration tests. No golden files for templates.
- `--dev` features (dev sign-in, notification sink) must be impossible to enable on a non-loopback listener.
