#!/bin/sh
# Tests nginx.conf with a real nginx and a real Trapcat. Needs nginx and curl.
# Usage: test-nginx.sh trapcat
set -eu
trapcat=$(realpath "$1"); here=$(dirname "$(realpath "$0")")
dir=$(mktemp -d)
pids=""
clean() {
	# shellcheck disable=SC2086 # several numbers
	[ -z "$pids" ] || kill $pids 2>/dev/null || true
	rm -rf "$dir"
}
trap clean EXIT
mkdir "$dir/www"; echo "the site" >"$dir/www/index.html"

"$trapcat" setup --use app --no-lists --listen 127.0.0.1:18787 --config "$dir/config.yaml" --data "$dir"
printf '\ndetection:\n  vpn_check: false\n  banned_ip_blocks: true\n' >"$dir/detection"
sed -i -e '/^detection:/,/^$/d' "$dir/config.yaml"; cat "$dir/detection" >>"$dir/config.yaml"
token=$(sed -n 's/^  token: //p' "$dir/config.yaml")
sed -e "s/PUT-THE-TOKEN-HERE/$token/" -e 's/:8787/:18787/' "$here/nginx.conf" >"$dir/trapcat.conf"
cat >"$dir/nginx.conf" <<CONF
pid $dir/nginx.pid;
error_log $dir/error.log;
events {}
http {
	access_log off;
	client_body_temp_path $dir/t1; proxy_temp_path $dir/t2; fastcgi_temp_path $dir/t3; uwsgi_temp_path $dir/t4; scgi_temp_path $dir/t5;
	server {
		listen 127.0.0.1:18080;
		set_real_ip_from 127.0.0.1; # so that the test can be several visitors
		real_ip_header X-Test-IP;
		root $dir/www;
		include $dir/trapcat.conf;
		location / {
			auth_request /_trapcat;
			auth_request_set \$trapcat_code \$upstream_http_x_trapcat_code;
			error_page 403 = @trapcat_blocked;
		}
		location /open/ { alias $dir/www/; }
	}
}
CONF
"$trapcat" run --config "$dir/config.yaml" >"$dir/agent.log" 2>&1 &
agent=$!; pids="$agent"
nginx -c "$dir/nginx.conf" -g 'daemon off; master_process off;' &
pids="$pids $!"

visit() { curl -s --max-time 5 -w '%{http_code}' -H "X-Test-IP: $1" -H 'X-Real-IP: 203.0.113.99' "http://127.0.0.1:18080$2"; }
check() { # what, wanted text, IP, path
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		got=$(visit "$3" "$4" | tr '\n' ' ') || true
		# shellcheck disable=SC2254 # a pattern
		case $got in $2) echo "ok    $1"; return ;; esac
		sleep 0.5
	done
	echo "FAILED $1: got $got"; cat "$dir"/*.log; exit 1
}
check "a visitor" 'the site 200' 203.0.113.7 /
"$trapcat" ban 203.0.113.7 --config "$dir/config.yaml"
check "a banned one gets a code" 'You cannot use this site. To appeal, send us this code: ???-??? 403' 203.0.113.7 /
check "but not on open pages" 'the site 200' 203.0.113.7 /open/
check "others get in" 'the site 200' 203.0.113.8 /
# From outside, the check says the same to everybody, so nobody can ask it about an IP.
check "the check tells a banned one nothing" '204' 203.0.113.7 /_trapcat
check "nor anybody else" '204' 203.0.113.8 /_trapcat
"$trapcat" unban 203.0.113.7 --config "$dir/config.yaml"
check "an unban" 'the site 200' 203.0.113.7 /
"$trapcat" ban 203.0.113.7 --config "$dir/config.yaml"
kill "$agent"; wait "$agent" || true
check "without Trapcat the site stays open" 'the site 200' 203.0.113.7 /
sed -i "s/^  token: .*/  token: 00000000000000000000000000000000/" "$dir/config.yaml"
"$trapcat" run --config "$dir/config.yaml" >>"$dir/agent.log" 2>&1 &
pids="$pids $!"
sleep 2
check "and with a wrong token" 'the site 200' 203.0.113.7 /
grep -q 'token is missing or wrong' "$dir/agent.log" || { echo "FAILED the log does not warn"; exit 1; }
echo "everything works"
