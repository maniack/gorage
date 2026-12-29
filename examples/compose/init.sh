#!/bin/sh
# Creates .env with generated secrets. Never touches an existing one.
set -eu
cd "$(dirname "$0")"

if [ -e .env ]; then
	echo ".env already exists, nothing changed" >&2
	exit 1
fi
umask 077
secret() { openssl rand -hex 32; }
db=$(secret)
photo=$(secret)
hook=$(secret)
sed -e "s/^POSTGRES_PASSWORD=\$/POSTGRES_PASSWORD=$db/" \
	-e "s/^PHOTO_URL_SECRET=\$/PHOTO_URL_SECRET=$photo/" \
	-e "s/^TELEGRAM_WEBHOOK_SECRET=\$/TELEGRAM_WEBHOOK_SECRET=$hook/" \
	.env.example >.env
echo "Created .env. Now fill in DOMAIN, TELEGRAM_TOKEN, TELEGRAM_BOT_USERNAME, ADMIN_TG_IDS, ADMIN_NAME and ADMIN_CONTACT."
