#!/bin/sh
# Runs examples/compose with IMAGE on free ports, without Telegram, and
# checks HTTPS, a backup, a restore and moving a community.
set -eu

image=${1:?usage: compose-smoke.sh IMAGE}
work=$(mktemp -d)
export COMPOSE_PROJECT_NAME="gorage-compose-smoke-$$"
export COMPOSE_FILE=compose.yaml:smoke.yaml COMPOSE_PATH_SEPARATOR=:

cp -R "$(dirname "$0")/../examples/compose/." "$work"
cd "$work"
rm -rf .env backups

cleanup() {
	docker compose down -v --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$work"
}
fail() {
	echo "compose-smoke: $1" >&2
	docker compose logs --tail 20 >&2 || true
	exit 1
}
trap cleanup EXIT
trap 'exit 1' INT TERM

./init.sh >/dev/null
if ./init.sh 2>/dev/null; then fail "init.sh must not replace .env"; fi
sed -e 's/^DOMAIN=$/DOMAIN=localhost/' -e 's/^TELEGRAM_TOKEN=$/TELEGRAM_TOKEN=1:smoke/' \
	-e 's/^TELEGRAM_BOT_USERNAME=$/TELEGRAM_BOT_USERNAME=smoke_bot/' \
	-e 's/^ADMIN_TG_IDS=$/ADMIN_TG_IDS=100001,100002/' .env >.env.new
echo "GORAGE_IMAGE=$image" >>.env.new
mv .env.new .env
cat >smoke.yaml <<'YAML'
services:
  app:
    environment: {GORAGE_TELEGRAM_MODE: "off", GORAGE_FX_PROVIDER: none}
  caddy:
    # For "localhost" Caddy issues a certificate of its own.
    ports: !override ["127.0.0.1::443"]
YAML

wait_https() {
	port=$(docker compose port caddy 443 | sed 's/.*://')
	i=0
	until curl -fksS "https://localhost:$port/api/v1/config" 2>/dev/null | grep -q '"dev":false'; do
		i=$((i + 1))
		[ "$i" -lt 60 ] || fail "no answer over HTTPS after 60 s"
		sleep 1
	done
}
sql() { docker compose exec -T postgres psql -U gorage -d gorage -v ON_ERROR_STOP=1 -Atqc "$1"; }
# As the application's user: also proves that it can write to the volume.
photos() { docker compose run --rm --no-deps -T --user 65532:65532 photos "$@"; }
wait_schema() {
	i=0
	until [ "$(sql "SELECT to_regclass('fx_rates') IS NOT NULL" 2>/dev/null)" = t ]; do
		i=$((i + 1))
		[ "$i" -lt 60 ] || fail "no schema after 60 s"
		sleep 1
	done
}

docker compose up -d --quiet-pull
wait_https
wait_schema
curl -fksS "https://localhost:$port/" | grep -q '<div id="app"' || fail "no SPA"

sql "INSERT INTO users (tg_id, display_name, language) VALUES (1, 'Before', 'en')"
photos sh -c 'mkdir -p /data/blobs && echo before >/data/blobs/marker'
backup=$(./backup.sh) || fail "backup"

sql "UPDATE users SET display_name = 'After'"
photos sh -c 'echo after >/data/blobs/marker; echo extra >/data/blobs/extra'

if ./restore.sh "$backup" 2>/dev/null; then fail "restore without confirmation"; fi
mkdir backups/broken
head -c 1000 "$backup/db.dump" >backups/broken/db.dump
cp "$backup/photos.tar" backups/broken/
if ./restore.sh backups/broken --replace-all-data >/dev/null 2>&1; then fail "restored a broken backup"; fi
[ "$(sql 'SELECT display_name FROM users')" = After ] || fail "a broken backup destroyed data"

./restore.sh "$backup" --replace-all-data >/dev/null || fail "restore"
wait_https
[ "$(sql 'SELECT display_name FROM users')" = Before ] || fail "the database was not restored"
[ "$(photos cat /data/blobs/marker)" = before ] || fail "photos were not restored"
if photos test -e /data/blobs/extra; then fail "photos newer than the backup are still there"; fi

# A community moves: export, removal, restore from the file.
docker run --rm --user "$(id -u):$(id -g)" -v "$work:/work" "$image" rescue-key create /work/rescue.key >public.key
sql "INSERT INTO communities (slug, title, created_by) SELECT 'smoke', 'Smoke', id FROM users"
sql "INSERT INTO memberships (community_id, user_id, role) SELECT c.id, u.id, 'owner' FROM communities c, users u"
docker compose exec -T app /gorage community export --community smoke --to "$(cat public.key)" >smoke.age || fail "community export"
sql "DELETE FROM communities"
chmod 644 rescue.key # readable for the container's user; on a real server: chown
docker compose run --rm --no-deps -T -v "$work/rescue.key:/rescue.key:ro" app community restore --key /rescue.key <smoke.age || fail "community restore"
[ "$(sql "SELECT count(*) FROM memberships m JOIN communities c ON c.id = m.community_id WHERE c.slug = 'smoke'")" = 1 ] || fail "the community was not restored"
echo "compose-smoke: ok"
