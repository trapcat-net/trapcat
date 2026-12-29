package firewall

import (
	"fmt"
	"strings"
	"time"
)

// nftTable is trapcat's own table. No rule of anybody else is touched.
const nftTable = "inet trapcat"

const nftClear = "add table " + nftTable + "\ndelete table " + nftTable + "\n"

// nftScript replaces the whole table in one step, so nobody slips through
// in between. It drops packets before the port forwarding of containers.
// The end of each block is in the kernel, which opens it on time even if
// trapcat does not run any more.
func nftScript(b Blocks, now time.Time) string {
	var v4, v6 []string
	for _, p := range b.sorted() {
		e := show(p)
		if until := b[p]; !until.IsZero() {
			left := until.Sub(now)
			if left <= 0 {
				continue
			}
			e += fmt.Sprintf(" timeout %ds", int64((left+time.Second-1)/time.Second))
		}
		if p.Addr().Is4() {
			v4 = append(v4, e)
		} else {
			v6 = append(v6, e)
		}
	}
	elements := func(list []string) string {
		if len(list) == 0 {
			return ""
		}
		return "\t\telements = { " + strings.Join(list, ", ") + " }\n"
	}
	return nftClear + "table " + nftTable + ` {
	set banned4 {
		type ipv4_addr
		flags timeout
` + elements(v4) + `	}
	set banned6 {
		type ipv6_addr
		flags interval, timeout
` + elements(v6) + `	}
	chain incoming {
		type filter hook prerouting priority -300; policy accept;
		iifname "lo" accept
		ip saddr @banned4 counter drop
		ip6 saddr @banned6 counter drop
	}
}
`
}
