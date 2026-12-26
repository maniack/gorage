#!/bin/sh
# Replaces the database and the photos with a backup made by backup.sh.
set -eu
cd "$(dirname "$0")"

if [ $# -ne 2 ] || [ "$2" != --replace-all-data ]; then
	echo "usage: ./restore.sh backups/<time> --replace-all-data" >&2
	exit 2
fi
dir=$1
photos() { docker compose run --rm --no-deps -T --user 65532:65532 photos "$@"; }
pg() { docker compose exec -T postgres "$@"; }

docker compose up -d --wait postgres
docker compose run --rm --no-deps -T photos

# Read both files to the end before anything is deleted.
pg pg_restore -f /dev/null <"$dir/db.dump"
photos tar -tf - <"$dir/photos.tar" >/dev/null

docker compose stop app
pg dropdb -U gorage --maintenance-db=postgres --force --if-exists gorage
pg createdb -U gorage --maintenance-db=postgres gorage
pg pg_restore -U gorage -d gorage --no-owner --exit-on-error <"$dir/db.dump"
photos find /data -mindepth 1 -delete
photos tar -C /data -xf - <"$dir/photos.tar"

docker compose up -d
echo "Restored $dir"
