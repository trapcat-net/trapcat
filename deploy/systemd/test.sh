#!/bin/sh
# Tests blocking in the real firewall of a throw-away Linux computer, such as
# a CI runner. Two networks of its own are made, so nothing else is touched.
# Usage, as root: test.sh firewall.test trapcat
set -eu
test=$(realpath "$1"); trapcat=$(realpath "$2")
dir=$(mktemp -d)
clean() {
	[ -z "${pid:-}" ] || kill "$pid" 2>/dev/null || true
	ip netns del server 2>/dev/null || true
	ip netns del visitor 2>/dev/null || true
	rm -rf "$dir"
}
trap clean EXIT

ip netns add server
ip netns add visitor
ip link add s0 netns server type veth peer name v0 netns visitor
on_server() { ip netns exec server "$@"; }
on_server ip addr add 203.0.113.1/24 dev s0
on_server ip addr add 2001:db8:1:1::1/64 dev s0 nodad
on_server ip link set s0 up
on_server ip link set lo up
on_server ip -6 route add 2001:db8:1:2::/64 dev s0
for a in 203.0.113.7/24 203.0.113.8/24 203.0.113.9/24 "2001:db8:1:2::5/64 nodad"; do
	# shellcheck disable=SC2086 # nodad is a word of its own
	ip -n visitor addr add $a dev v0
done
ip -n visitor link set v0 up
ip -n visitor -6 route add 2001:db8:1:1::/64 dev v0
sleep 1

echo "== the package"
on_server env TRAPCAT_NFT_TEST=1 "$test" -test.run 'NFTables|LoggedIn' -test.v

echo "== the program, with the rights it has as a service"
"$trapcat" setup --use server --never-block 203.0.113.9 --config "$dir/config.yaml" --data "$dir"
sed -i 's/block_hours: 0/block_hours: 24/' "$dir/config.yaml"
ask() { "$trapcat" "$@" --config "$dir/config.yaml"; }
ip netns exec server "$trapcat" run --config "$dir/config.yaml" >"$dir/agent.log" 2>&1 &
agent=$! # not through on_server: that would be the number of a shell
ip netns exec server setpriv --bounding-set=-all,+net_admin --inh-caps=-all --no-new-privs \
	"$trapcat" firewall --config "$dir/config.yaml" >"$dir/firewall.log" 2>&1 &
fw=$!
pid="$agent $fw"
clean_pids() { kill $pid 2>/dev/null || true; }
trap 'clean_pids; clean' EXIT

reach() { ip netns exec visitor ping -c1 -W1 -I "$1" 203.0.113.1 >/dev/null 2>&1; }
check() { # what, seconds, command
	what=$1; tries=$2; shift 2
	while ! "$@"; do
		tries=$((tries - 1))
		if [ "$tries" -le 0 ]; then
			echo "FAILED $what"; cat "$dir"/*.log; ip netns exec server nft list ruleset; exit 1
		fi
		sleep 1
	done
	echo "ok    $what"
}
blocked() { ! reach "$1"; }
works() { ask firewall --show | grep -q '^Blocked on the firewall'; }

check "it works" 20 works
check "everybody gets in" 5 reach 203.0.113.7
ask ban 203.0.113.7
ask ban 203.0.113.9
check "a ban blocks" 5 blocked 203.0.113.7
check "but never my own IP" 1 reach 203.0.113.9
check "and nobody else" 1 reach 203.0.113.8
ip netns exec visitor sh -c 'nc -w1 -s 203.0.113.8 203.0.113.1 2222 </dev/null' || true
check "who touches the decoy port is blocked" 5 blocked 203.0.113.8
ip netns exec visitor sh -c 'nc -w1 -s 203.0.113.9 203.0.113.1 2222 </dev/null' || true
sleep 2
check "except my own IP" 1 reach 203.0.113.9
ask firewall --show
ask unban 203.0.113.7
ask unban 203.0.113.8
check "an unban opens again" 5 reach 203.0.113.7
check "for the decoy port too" 5 reach 203.0.113.8
ask ban 203.0.113.7
check "banned again" 5 blocked 203.0.113.7
kill "$fw"
wait "$fw" || true
check "nobody stays blocked when it is stopped" 1 reach 203.0.113.7
cat "$dir/firewall.log"
echo "everything works"
