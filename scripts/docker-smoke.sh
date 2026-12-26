#!/bin/sh
# Runs the image the way a hardened pod does (read-only root, no
# capabilities) next to a throwaway Postgres and checks the endpoints.
set -eu

image=${1:?usage: docker-smoke.sh IMAGE}
id=gorage-smoke-$$
hardened="--read-only --cap-drop=ALL --security-opt=no-new-privileges"

cleanup() {
	docker rm -f "$id-app" "$id-db" >/dev/null 2>&1 || true
	docker network rm "$id" >/dev/null 2>&1 || true
}
fail() {
	echo "smoke: $1" >&2
	docker logs "$id-app" 2>&1 | tail -20 >&2 || true
	exit 1
}
trap cleanup EXIT
trap 'exit 1' INT TERM

# shellcheck disable=SC2086 # a list of flags
docker run --rm $hardened "$image" --version

docker network create "$id" >/dev/null
docker run -d --name "$id-db" --network "$id" -e POSTGRES_USER=gorage -e POSTGRES_PASSWORD=smoke postgres:17 >/dev/null
# shellcheck disable=SC2086
docker run -d --name "$id-app" --network "$id" $hardened \
	-p 127.0.0.1::8080 -p 127.0.0.1::9090 --tmpfs /data:uid=65532,gid=65532 \
	-e GORAGE_DB_DSN="postgres://gorage:smoke@$id-db:5432/gorage?sslmode=disable" \
	-e GORAGE_BLOB_URL=file:///data/blobs "$image" >/dev/null
app=$(docker port "$id-app" 8080/tcp | head -1)
ops=$(docker port "$id-app" 9090/tcp | head -1)

# Ready means the migrations ran.
i=0
until curl -fsS "http://$ops/readyz" >/dev/null 2>&1; do
	i=$((i + 1))
	[ "$i" -lt 60 ] || fail "not ready after 60 s"
	sleep 1
done
curl -fsS "http://$ops/healthz" >/dev/null || fail "healthz"
curl -fsS "http://$app/" | grep -q '<div id="app"' || fail "the SPA is not in the image"
curl -fsS "http://$app/api/v1/config" | grep -q '"dev":false' || fail "dev mode must be off"

docker stop -t 30 "$id-app" >/dev/null
code=$(docker inspect -f '{{.State.ExitCode}}' "$id-app")
[ "$code" = 0 ] || fail "exit code $code after SIGTERM"
echo "smoke: ok"
