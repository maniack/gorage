# Contributing

Bug reports and pull requests are welcome. For anything larger than a fix, open an issue first:
[docs/DESIGN.md](docs/DESIGN.md) is the source of truth, and changes to the database schema, the
API, authorization or privacy need an agreement before code.

## Setup

Go (the version in `go.mod`), Node.js (the major version in `web/.nvmrc`) and Docker. The README
explains the local run.

## Before a pull request

```sh
make check lint      # gofmt, vet, unit tests, golangci-lint
make test-int        # integration tests on a real Postgres (Docker)
make web-test        # type check and tests of the SPA
make vuln            # govulncheck
```

- Tests come with the change and cover refusals (401, 403, 404, validation), not only success.
- One logical change per commit, with a conventional subject: `feat(scope): …`, `fix: …`, `docs: …`.
- Code, comments and docs are in English; UI texts and bot messages in both Russian and English.
- New dependencies must be maintained and permissively licensed (MIT, BSD, ISC, Apache-2.0).
- [CLAUDE.md](CLAUDE.md) lists the remaining rules; they apply to people and coding agents alike.

By contributing you agree that your work is licensed under the [MIT License](LICENSE).
