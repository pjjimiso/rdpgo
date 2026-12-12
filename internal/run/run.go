// Package run is the boundary where rdpgo runs external commands.
package run

import (
	"context"
	"os/exec"
	"time"
)

// Timeout bounds short lookup commands like `ssh -G`.
const Timeout = 5 * time.Second

// Stdout runs name with args and returns its stdout. Stderr is discarded.
func Stdout(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
