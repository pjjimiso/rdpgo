package conn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pjjimiso/rdpgo/internal/hosts"
)

const (
	loopback  = "127.0.0.1"
	stopGrace = 3 * time.Second // SIGTERM -> SIGKILL
	pollEvery = 50 * time.Millisecond
)

// tunnel is a running ssh port forward to a Target (ADR 0001).
type tunnel struct {
	port   int
	cancel context.CancelFunc
	done   chan struct{} // closed when ssh exits
	err    error         // ssh exit error, set before done closes
	stderr tail          // ssh error output
}

// openTunnel starts ssh forwarding a free loopback port to t.
func openTunnel(ctx context.Context, t hosts.Target) (*tunnel, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs(t, port)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
	tun := &tunnel{port: port, cancel: cancel, done: make(chan struct{})}
	cmd.Stderr = &tun.stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	go func() {
		tun.err = cmd.Wait()
		close(tun.done)
	}()
	return tun, nil
}

// sshArgs builds the Tunnel command line. A chained Jump host
// ("a,b") goes via -J; the last hop is the destination.
func sshArgs(t hosts.Target, port int) []string {
	args := []string{"-N",
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "LogLevel=ERROR",
		"-L", fmt.Sprintf("%s:%d:%s:%d", loopback, port, t.Address, t.Port),
	}
	jump := t.JumpHost
	if i := strings.LastIndex(jump, ","); i >= 0 {
		args = append(args, "-J", jump[:i])
		jump = jump[i+1:]
	}
	return append(args, jump)
}

// freePort asks the OS for a free loopback port.
func freePort() (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(loopback, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// ready blocks until the local port accepts a TCP connection,
// ssh exits, or ctx ends.
func (tun *tunnel) ready(ctx context.Context) error {
	addr := net.JoinHostPort(loopback, strconv.Itoa(tun.port))
	for {
		if c, err := net.DialTimeout("tcp", addr, pollEvery); err == nil {
			c.Close()
			return nil
		}
		select {
		case <-tun.done:
			return tun.exitErr()
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

// exitErr describes ssh's exit, with its error output. Call after done.
func (tun *tunnel) exitErr() error {
	msg := "ssh exited"
	var ee *exec.ExitError
	if errors.As(tun.err, &ee) && ee.ExitCode() >= 0 {
		msg += fmt.Sprintf(" with exit code %d", ee.ExitCode())
	} else if tun.err != nil {
		msg += ": " + tun.err.Error()
	}
	if out := tun.stderr.String(); out != "" {
		msg += ": " + out
	}
	return errors.New(msg)
}

// tail keeps the last tailMax bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 1024

func (w *tail) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	if len(w.buf) > tailMax {
		w.buf = w.buf[len(w.buf)-tailMax:]
	}
	return len(p), nil
}

// String returns the output on one line.
func (w *tail) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(strings.Fields(string(w.buf)), " ")
}

// close stops ssh and waits for it.
func (tun *tunnel) close() {
	tun.cancel()
	<-tun.done
}
