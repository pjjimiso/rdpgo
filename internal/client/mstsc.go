package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/pjjimiso/rdpgo/internal/hosts"
)

const mstscExe = "mstsc.exe"

// Mstsc runs the Windows Remote Desktop client from WSL.
type Mstsc struct{}

// Available reports whether mstsc.exe is on PATH.
func (Mstsc) Available() error {
	if _, err := exec.LookPath(mstscExe); err != nil {
		return ErrUnavailable
	}
	return nil
}

// Run writes a temp .rdp file, launches mstsc.exe on it, waits for
// exit, then deletes the file.
func (Mstsc) Run(ctx context.Context, t hosts.Target, addr string, port int, out io.Writer) error {
	f, err := os.CreateTemp("", "rdpgo-*.rdp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(rdpFile(t.User, addr, port))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	path, err := winPath(ctx, f.Name())
	if err != nil {
		return err
	}

	// ctx cancel kills mstsc.exe (WSL interop proxy). Unverified (#8):
	// that this closes the Windows window. If not, use taskkill.exe
	// /PID <windows pid> in cmd.Cancel.
	cmd := exec.CommandContext(ctx, mstscExe, path)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second // don't hang on pipes held by children
	err = cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // exited 0; output may be cut short
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("mstsc exited with exit code %d", exit.ExitCode())
	}
	return err
}

// rdpFile renders .rdp settings. CRLF for Windows.
func rdpFile(user, addr string, port int) string {
	lines := []string{
		"full address:s:" + addr + ":" + strconv.Itoa(port),
		"username:s:" + user,
		"prompt for credentials:i:1",
		"screen mode id:i:1", // windowed
		"redirectclipboard:i:1",
		"smart sizing:i:1",
		"drivestoredirect:s:", // no drives
		"use multimon:i:0",
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// winPath maps a WSL path to a Windows one via wslpath -w.
// Without wslpath (tests, plain Linux), p is returned as is.
// Unverified: that mstsc opens \\wsl.localhost\... paths (issue #3).
func winPath(ctx context.Context, p string) (string, error) {
	if _, err := exec.LookPath("wslpath"); err != nil {
		return p, nil
	}
	out, err := exec.CommandContext(ctx, "wslpath", "-w", p).Output()
	if err != nil {
		return "", fmt.Errorf("wslpath: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
