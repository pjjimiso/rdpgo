package conn_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/logs"
)

// sshArgsIn reads the last ssh args saved by fakeSSH.
func sshArgsIn(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func assertVerboseArgs(t *testing.T, args []string) {
	t.Helper()
	if !slices.Contains(args, "-v") || slices.Contains(args, "LogLevel=ERROR") {
		t.Errorf("args %q: want -v and no LogLevel=ERROR", args)
	}
}

// rdpgoLog joins the Target's rdpgo log lines.
func rdpgoLog(m *conn.Manager, alias string) string {
	var s []string
	for _, l := range m.Log(alias) {
		if l.Source == logs.Rdpgo {
			s = append(s, l.Text)
		}
	}
	return strings.Join(s, "\n")
}

func TestVerboseConnect(t *testing.T) {
	fakeMstsc(t, "exit 0")
	dir := fakeSSHBody(t, `echo "debug1: hello" >&2
exec $SOCAT TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork OPEN:/dev/null`)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.ConnectVerbose(prod); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "prod", conn.Idle)
	assertVerboseArgs(t, sshArgsIn(t, dir))
	if s := rdpgoLog(m, "prod"); !strings.Contains(s, "verbose") {
		t.Errorf("rdpgo log does not say verbose:\n%s", s)
	}
	var ssh bool
	for _, l := range m.Log("prod") {
		ssh = ssh || (l.Source == logs.SSH && l.Text == "debug1: hello")
	}
	if !ssh {
		t.Errorf("verbose ssh line not in log: %v", m.Log("prod"))
	}
}

func TestVerboseConnectFailed(t *testing.T) {
	fakeMstsc(t, "exit 0")
	fakeSSHBody(t, "exit 255")
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	for ev := next(t, m); ev.State != conn.Failed; ev = next(t, m) {
	}
	dir := fakeSSH(t)
	if err := m.ConnectVerbose(prod); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "prod", conn.Idle)
	assertVerboseArgs(t, sshArgsIn(t, dir))
}

func TestVerboseReconnectConnected(t *testing.T) {
	mstscPids := fakeMstscStays(t)
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "prod", conn.Connected)
	waitLines(t, mstscPids, 1)

	if err := m.ConnectVerbose(prod); err != nil {
		t.Fatal(err)
	}
	for _, want := range []conn.State{conn.Idle, conn.Tunneling, conn.Connected} {
		if ev := next(t, m); ev.Alias != "prod" || ev.State != want || ev.Err != nil {
			t.Fatalf("got %+v, want prod %v", ev, want)
		}
	}
	assertVerboseArgs(t, sshArgsIn(t, dir))

	// Only the verbose ssh is left.
	pids := lines(t, filepath.Join(dir, "pids"))
	if len(pids) != 2 {
		t.Fatalf("ssh pids %q, want 2 runs", pids)
	}
	old := filepath.Join(t.TempDir(), "old")
	if err := os.WriteFile(old, []byte(pids[0]), 0o644); err != nil {
		t.Fatal(err)
	}
	assertGone(t, old)
	pid, err := strconv.Atoi(pids[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("verbose ssh pid %d not running: %v", pid, err)
	}
}
