//go:build !windows

package main

import (
	"context"
	"errors"
)

// asService reports whether Windows started this program as a service.
func asService() bool { return false }

func runService(env, string, func(context.Context, env) error) error { return nil }

func cmdService(env, []string) error {
	return errors.New("this command is only for Windows; on Linux use deploy/systemd/trapcat.service")
}
