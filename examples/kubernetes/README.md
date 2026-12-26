# Running gorage in Kubernetes

Reference manifests with placeholders; copy them to your cluster repository and adapt.
One Deployment runs `serve`, which also applies migrations and registers the Telegram webhook,
so there are no Jobs and no init containers.

| File | What it is |
|---|---|
| `config-secret.example.yaml` | The configuration file, secrets included |
| `pvc.yaml` | Photo storage |
| `deployment.yaml`, `service.yaml` | The application |
| `httproute.example.yaml` | Gateway API route (an Ingress works too: no request timeout, bodies up to 11 MiB) |
| `networkpolicy.example.yaml` | Allow-list of ingress and egress |
| `cnpg.example.yaml` | Optional: database and role on a shared CloudNativePG cluster |

## What you need

- Kubernetes 1.30+, a default StorageClass, a Gateway (or Ingress) with TLS for a public hostname.
- PostgreSQL 17+ reachable directly (not through a transaction-pooling proxy: the server uses
  `LISTEN/NOTIFY`), with a database owned by the application's role. No extensions are needed.
- A Telegram bot. **Without one nobody can sign in**: the dev sign-in exists only with `--dev`,
  which refuses to run on a non-loopback listener.
- Your Telegram user id for `admin_tg_ids`: only instance admins can create communities.

## 1. Bot

In [@BotFather](https://t.me/BotFather):

1. `/newbot` — keep the token for the Secret. Use a separate bot for a trial: one bot has one webhook.
2. `/setdomain` — the public hostname (sign-in on the website).
3. Bot Settings → Configure Mini App — `https://<hostname>` (opening the app inside Telegram and
   `?startapp=` links).

## 2. Image

Published by CI as `ghcr.io/maniack/gorage`, or built for your own registry:

```sh
make docker IMAGE=registry.example.org/gorage:v0.1.0 PLATFORM=linux/amd64
docker push registry.example.org/gorage:v0.1.0
```

`make docker-smoke IMAGE=…` checks a local image. Use a new tag (or a digest) for every rollout.

## 3. Deploy

```sh
kubectl config current-context   # is this the right cluster?
kubectl create namespace gorage

# Copy the *.example.yaml files outside the repository and replace every REPLACE_*.
kubectl -n gorage apply -f config-secret.yaml -f pvc.yaml -f service.yaml
kubectl -n gorage apply -f deployment.yaml      # after setting the image
kubectl -n gorage rollout status deployment/gorage
kubectl -n gorage apply -f httproute.yaml -f networkpolicy.yaml
```

A changed Secret is read only at startup: `kubectl -n gorage rollout restart deployment/gorage`.

## 4. Check

```sh
kubectl -n gorage logs deployment/gorage | grep -E 'schema is up to date|webhook registered'
curl -fsS https://<hostname>/api/v1/config       # {"telegram_bot_username":"…","dev":false}
```

Then, with your own account: send `/start` to the bot (it replies), sign in on the website, create
a community, add a listing with a photo and open an invite link from a second account.

## Operations

- **Service links.** Keep `enableServiceLinks: false`. For a Service called `gorage` Kubernetes
  injects `GORAGE_PORT` and friends, and the server rejects unknown `GORAGE_*` variables.
- **Memory.** Idle use is tens of MiB; two of the largest photos processed at once peak at about
  850 MiB, hence the 1 GiB limit.
- **Database connections.** Each pod uses up to `db_max_conns` (8) plus one; a rollout runs two pods.
- **Backups.** The database and the photo volume belong together. Migrations only go forward on
  their own: take a backup before an upgrade.
- **Metrics** are on the `ops` port (9090) of the pods and must stay inside the cluster. Alert on
  `max(gorage_mod_journal_broken_communities) > 0`.
- **Proxies.** The server does not use client addresses, so no trusted-proxy setup is needed.
  Whatever injects scripts into HTML in front of it is blocked by its Content-Security-Policy.
  The site must keep one hostname for everyone: the bot's sign-in domain is a single value.
- **Troubleshooting.** `unknown environment variables` — see service links. `/readyz` names the
  failing check (`database`, `migrations`). "Bot domain invalid" — `/setdomain`. No bot replies —
  look for `telegram setWebhook failed` in the log.
