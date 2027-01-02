#!/bin/sh
# Installs and starts the services for real, and checks that they work with the
# few rights they have. For a throw-away Linux computer, such as a CI runner.
# Usage, as root: test-services.sh trapcat
set -eu
cd "$(dirname "$(realpath "$1")")"
[ ! -e /etc/trapcat ] && [ ! -e /var/lib/trapcat ] || { echo "Trapcat is installed here; this test would change it"; exit 1; }
install -m 755 "$(basename "$1")" /usr/local/bin/trapcat
install -m 644 deploy/systemd/trapcat*.service deploy/systemd/trapcat-lists.timer /etc/systemd/system/
mkdir /etc/trapcat
trapcat setup --use server --firewall --never-block 203.0.113.9 --config /etc/trapcat/config.yaml --data /var/lib/trapcat
rm -rf /var/lib/trapcat # the service must make it
systemd-analyze verify /etc/systemd/system/trapcat*.service
systemctl daemon-reload
systemctl start trapcat trapcat-firewall

check() { # what, command
	what=$1; shift
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
		if "$@" >/dev/null 2>&1; then echo "ok    $what"; return; fi
		sleep 1
	done
	echo "FAILED $what"
	journalctl --no-pager -n 40 -u trapcat -u trapcat-firewall -u trapcat-lists
	ls -la /var/lib/trapcat
	exit 1
}
ask() { trapcat "$@" --config /etc/trapcat/config.yaml; }
blocks() { nft list ruleset | grep -q 203.0.113.7; }
private() { ! runuser -u nobody -- ls /var/lib/trapcat && [ "$(stat -c %a /var/lib/trapcat/trapcat.db)" = 600 ]; }
check "the API answers" curl -fsS http://127.0.0.1:8787/v1/health
check "a ban is saved" ask ban 203.0.113.7
check "and blocks in the firewall" blocks
check "other users cannot read the data" private
check "the lists are downloaded" systemctl start trapcat-lists
check "and are not empty" sh -c 'ls /var/lib/trapcat/lists/*'
check "nothing crashed" systemctl is-active trapcat trapcat-firewall

# As in docs/backup.md.
ask backup /root/trapcat-copy.db
check "only root reads the copy" sh -c '[ "$(stat -c %a /root/trapcat-copy.db)" = 600 ]'
ask unban 203.0.113.7
systemctl stop trapcat-firewall trapcat
rm -f /var/lib/trapcat/trapcat.db-wal /var/lib/trapcat/trapcat.db-shm
install -m 600 /root/trapcat-copy.db /var/lib/trapcat/trapcat.db
systemctl start trapcat trapcat-firewall
check "the API answers with the copy" curl -fsS http://127.0.0.1:8787/v1/health
check "the ban is back" sh -c 'trapcat bans --config /etc/trapcat/config.yaml | grep -q 203.0.113.7'
check "and blocks again" blocks
systemctl stop trapcat-firewall trapcat
echo "everything works"
