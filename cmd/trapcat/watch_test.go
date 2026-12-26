package main

import (
	"strings"
	"testing"
)

func TestWatchNeedsAPIAndWebhook(t *testing.T) {
	api := "api: {listen: '127.0.0.1:8787', token: " + strings.Repeat("x", 32) + "}\n"
	for want, extra := range map[string]string{"needs the API": "", "discord_webhook": api} {
		if code, _, errOut := trapcat("watch", "--config", testConfig(t, extra)); code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("got %d %q, want %q", code, errOut, want)
		}
	}
}
