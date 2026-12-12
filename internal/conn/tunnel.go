package conn

import (
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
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
}

// openTunnel starts ssh forwarding a free loopback port to t.
// ssh stderr goes to stderr.
func openTunnel(ctx context.Context, t hosts.Target, stderr io.Writer) (*tunnel, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "ssh", sshArgs(t, port)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
	cmd.Stderr = stderr
	// Backstop if rdpgo dies without CloseAll (e.g. SIGKILL).
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	tun := &tunnel{port: port, cancel: cancel, done: make(chan struct{})}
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
			return fmt.Errorf("ssh exited: %v", tun.err)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

// close stops ssh and waits for it.
func (tun *tunnel) close() {
	tun.cancel()
	<-tun.done
}
