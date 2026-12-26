# Security policy

Please report vulnerabilities privately through GitHub:
**Security → Report a vulnerability** on the repository page. Do not open a public issue.

Include the version (`gorage --version`), what an attacker needs and what they gain, and steps to
reproduce. You can expect a first answer within a week.

Only the latest release and the default branch receive fixes.

## What counts

gorage holds personal data of closed communities, so besides the usual classes of bugs these are
security issues here: seeing listings, names, avatars or contacts one is not entitled to
([DESIGN §2 and §4](docs/DESIGN.md)), getting around invites or moderation, forging a Telegram
sign-in, and secrets or personal data in logs, metrics or traces.

`--dev` signs anyone in as anyone by design. It refuses to listen on a non-loopback address; a way
around that is a vulnerability.
