# Your own server with Docker Compose

One small server for your communities: the application, PostgreSQL and
[Caddy](https://caddyserver.com), which takes care of HTTPS.

## What you need

- A Linux server with a public address, 2 GB of memory, ports 80 and 443 open.
- [Docker Engine](https://docs.docker.com/engine/install/) with the Compose plugin, `git`, `openssl`.
- A domain name (or subdomain) with an `A` record pointing to the server. If there is an `AAAA`
  record, it must point there too.
- A Telegram account. People sign in only through Telegram, so the server needs its own bot.

## 1. Create a bot

In [@BotFather](https://t.me/BotFather), with your domain instead of `market.example.org`:

1. `/newbot`: choose a name and a username; keep the token secret.
2. `/setdomain`: `market.example.org`. Needed for signing in on the website.
3. Bot Settings → Configure Mini App: `https://market.example.org`. Needed for opening the app
   inside Telegram and for invite links.

One bot serves one server: do not reuse a bot that already works elsewhere.

You also need your **numeric** Telegram id, which is not your username. Bots such as
`@userinfobot` tell it; they are run by third parties and see that you wrote to them.

## 2. Configure

```sh
git clone https://github.com/maniack/gorage.git
cd gorage/examples/compose
./init.sh        # creates .env with generated secrets
nano .env        # fill in the first four values
```

Anyone who has `.env` controls the server. Do not send it to anybody or commit it.

## 3. Start

```sh
docker compose up -d
docker compose logs -f app      # Ctrl+C stops watching, not the server
```

Wait for `webhook registered`, then open `https://<your domain>`. The first certificate may take
a minute.

## 4. First community

1. Send `/start` to your bot; it replies with a welcome.
2. Sign in on the website or open the app from the bot.
3. Create a community. Only the people in `ADMIN_TG_IDS` can do that.
4. Create an invite link in the community and send it to your neighbours.

## Backups

```sh
./backup.sh      # prints the directory, e.g. backups/20260102T030405Z
```

It holds the database, the photos and `.env`: **personal data and secrets, unencrypted**.
Copy it to another machine, since a backup on the same server is lost together with it, and keep
it as safe as the server itself. Old backups are not deleted automatically.

Every night at 3:30, with `crontab -e`:

```
30 3 * * * /home/you/gorage/examples/compose/backup.sh >/dev/null
```

### Restoring

This **replaces everything** on the server with the backup:

```sh
./restore.sh backups/20260102T030405Z --replace-all-data
```

On a new server: repeat step 2 without `./init.sh`, copy the backup into `backups/`, then

```sh
cp backups/20260102T030405Z/env .env
./restore.sh backups/20260102T030405Z --replace-all-data
```

With the same domain, point its DNS record to the new server first. With another domain, change
`DOMAIN` in `.env` and repeat `/setdomain` and the Mini App step in BotFather. Stop the old server:
a bot can work with one at a time.

Try a restore before you need one.

## Moving one community to another server

A community can move without the rest of the server: members, listings with photos, deals,
reviews, chats, the moderation journal. The file is encrypted, and only your key opens it.

Create the key **on your own computer**, not on the server ([build](../../README.md) `gorage` or
use the image). It prints a public key, a long line that starts with `age1`:

```sh
gorage rescue-key create rescue.key
```

On the old server, with the community's short name and the public key:

```sh
docker compose exec -T app /gorage community export --community maple-house --to age1... > maple-house.age
```

On the new server, already running, with `rescue.key` copied there for this one command
(65532 is the user the application runs as):

```sh
sudo chown 65532 rescue.key
docker compose run --rm --no-deps -T -v "$PWD/rescue.key:/rescue.key:ro" \
  app community restore --key /rescue.key < maple-house.age
sudo rm rescue.key
```

- Members sign in with Telegram as usual and find everything in place. They should press Start in
  the new bot to get notifications.
- What happens on the old server after the export does not reach the new one: agree on a moment,
  or stop the old server first.
- Invite links, favourites and sign-ins do not move. Buyers from other communities appear in deals
  as "Member", and chats with them stay behind.
- Restoring the same community twice changes nothing.

## Updating

```sh
./backup.sh
git pull
docker compose pull
docker compose up -d
```

The database is upgraded at startup. There is no automatic way back: to return to an older
version, set `GORAGE_IMAGE` in `.env` and restore the backup made before the update.

## If something is wrong

| What you see | What to do |
|---|---|
| The browser reports a certificate error | `docker compose logs caddy`. Usually DNS does not point here yet, or port 80 or 443 is closed |
| "Bot domain invalid" on the sign-in page | Repeat `/setdomain` in BotFather with exactly this domain |
| The bot does not answer | `docker compose logs app \| grep -i webhook`. `Unauthorized` means a wrong token |
| No way to create a community | `ADMIN_TG_IDS` must hold your numeric id. After editing `.env`: `docker compose up -d` |
| `password authentication failed` in the log | `POSTGRES_PASSWORD` was changed after the first start; put the old one back |
| 502 right after a start | Wait a few seconds; then `docker compose logs app` |

`docker compose down` stops the server and keeps the data. **`docker compose down -v` deletes
everything**, photos and database included.
