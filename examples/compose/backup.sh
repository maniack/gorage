#!/bin/sh
# Saves the database, the photos and .env to backups/<UTC time>/.
# The server keeps running.
set -eu
cd "$(dirname "$0")"
umask 077

dir=backups/$(date -u +%Y%m%dT%H%M%SZ)
tmp=$dir.partial
mkdir -p "$tmp"

# The database first: a photo added in between is then merely an extra file.
docker compose exec -T postgres pg_dump -U gorage -d gorage -Fc >"$tmp/db.dump"
docker compose run --rm --no-deps -T --user 65532:65532 photos tar -C /data -cf - . >"$tmp/photos.tar"
cp .env "$tmp/env"

# Only a complete backup gets its final name.
mv "$tmp" "$dir"
echo "$dir"
