// Package allowloopback is imported by tests whose servers listen on this
// machine.
package allowloopback

import "go.orx.me/apps/butter/internal/netguard"

func init() {
	if err := netguard.Configure([]string{"127.0.0.0/8", "::1"}); err != nil {
		panic(err)
	}
}
