// Package client launches the Remote Desktop client (ADR 0002).
package client

import (
	"context"
	"errors"
	"io"

	"github.com/pjjimiso/rdpgo/internal/hosts"
)

// ErrUnavailable means the client can't run on this machine.
var ErrUnavailable = errors.New("mstsc not available; Linux client not yet supported")

// Client launches a Remote Desktop client.
type Client interface {
	// Available returns ErrUnavailable if the client can't run here.
	Available() error
	// Run opens t at addr:port and blocks until the client exits.
	// Its stdout and stderr go to out. Non-zero exit is an error.
	Run(ctx context.Context, t hosts.Target, addr string, port int, out io.Writer) error
}
