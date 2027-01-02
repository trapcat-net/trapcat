#!/bin/sh
# Builds the container and tries it. Usage: deploy/docker/test.sh
set -eu
cd "$(dirname "$0")/../.."
name=trapcat-test-$$
clean() { docker rm -f "$name" >/dev/null 2>&1 || true; docker volume rm "$name" >/dev/null 2>&1 || true; }
trap clean EXIT
docker build -q -t "$name" .
start() {
	docker run -d --name "$name" --read-only --cap-drop ALL --security-opt no-new-privileges -v "$name:/data" -p 127.0.0.1:28787:8787 "$name" >/dev/null
}
check() { # what, command
	what=$1; shift
	for _ in $(seq 40); do
		if "$@" >/dev/null 2>&1; then echo "ok    $what"; return; fi
		sleep 1
	done
	echo "FAILED $what"; docker logs "$name"; exit 1
}
ask() { docker exec "$name" trapcat "$@"; }
banned() { ask bans | grep -q 203.0.113.7; }
answers() {
	curl -fsS http://127.0.0.1:28787/v1/simple/connection -d "token=$token" -d ip=203.0.113.7 | grep -q '^flag'
}
healthy() { [ "$(docker inspect -f '{{.State.Health.Status}}' "$name")" = healthy ]; }
start
check "it runs" curl -fsS http://127.0.0.1:28787/v1/health
token=$(docker exec "$name" sed -n 's/^  token: //p' /data/config.yaml)
check "a ban" ask ban 203.0.113.7
check "another program asks" answers
check "the lists are downloaded" docker exec "$name" test -s /data/lists/vpn.txt
check "not as root" sh -c "[ \"\$(docker exec $name id -u)\" = 10001 ]"
check "only Trapcat reads the config" sh -c "docker exec $name stat -c %a /data/config.yaml | grep -q 600"
check "docker sees that it is healthy" healthy
start_time=$(date +%s); docker stop "$name" >/dev/null
[ $(($(date +%s) - start_time)) -lt 9 ] || { echo "FAILED it does not stop by itself"; exit 1; }
echo "ok    it stops when asked"
docker rm "$name" >/dev/null; start
check "bans and token stay with a new container" banned
check "and the token is the same" answers

# As in docs/backup.md.
ask backup /data/copy.db
copy=$(mktemp); docker cp "$name:/data/copy.db" "$copy" >/dev/null
ask unban 203.0.113.7
docker rm -f "$name" >/dev/null
docker run --rm -i -v "$name:/data" "$name" sh -c 'rm -f /data/trapcat.db-wal /data/trapcat.db-shm; cat > /data/trapcat.db' < "$copy"
rm -f "$copy"; start
check "it runs with the copy" curl -fsS http://127.0.0.1:28787/v1/health
check "the ban is back" banned
echo "everything works"
