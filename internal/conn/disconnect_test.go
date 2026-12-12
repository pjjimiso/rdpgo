package conn_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/hosts"
	"github.com/pjjimiso/rdpgo/internal/logs"
)

// lines reads a file of one value per line.
func lines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

// waitLines waits until path has at least n lines.
func waitLines(t *testing.T, path string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && len(strings.Fields(string(b))) >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: fewer than %d lines", path, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// assertGone fails if any pid in the file still exists.
func assertGone(t *testing.T, path string) {
	t.Helper()
	for _, p := range lines(t, path) {
		pid, err := strconv.Atoi(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("pid %d still exists (kill -0: %v)", pid, err)
		}
	}
}

// waitState reads events until alias reaches want.
func waitState(t *testing.T, m *conn.Manager, alias string, want conn.State) {
	t.Helper()
	for {
		ev := next(t, m)
		if ev.Alias != alias {
			continue
		}
		if ev.State == want {
			return
		}
		if ev.State == conn.Failed {
			t.Fatalf("got %+v, want %v", ev, want)
		}
	}
}

// fakeMstscStays: mstsc.exe that records its pid and stays up.
func fakeMstscStays(t *testing.T) (pids string) {
	t.Helper()
	pids = filepath.Join(t.TempDir(), "pids")
	fakeMstsc(t, `echo $$ >> "`+pids+`"; exec sleep 30`)
	return pids
}

// prodAs is prod under another alias.
func prodAs(alias string) hosts.Target {
	t := prod
	t.Alias = alias
	return t
}

func TestTwoTunnelsAtOnce(t *testing.T) {
	fakeMstscStays(t)
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	for _, tg := range []hosts.Target{prod, prodAs("db")} {
		if err := m.Connect(tg); err != nil {
			t.Fatal(err)
		}
	}
	connected := map[string]bool{}
	for len(connected) < 2 {
		ev := next(t, m)
		if ev.State == conn.Failed {
			t.Fatalf("got %+v", ev)
		}
		if ev.State == conn.Connected {
			connected[ev.Alias] = true
		}
	}
	if m.State("prod") != conn.Connected || m.State("db") != conn.Connected {
		t.Fatalf("states %v %v, want both Connected", m.State("prod"), m.State("db"))
	}
	fw := lines(t, filepath.Join(dir, "forwards"))
	if len(fw) != 2 {
		t.Fatalf("forwards %q, want 2", fw)
	}
	if p0, p1 := strings.Split(fw[0], ":")[1], strings.Split(fw[1], ":")[1]; p0 == p1 {
		t.Errorf("both Tunnels on local port %s", p0)
	}
	if got := m.Active(); got != 2 {
		t.Errorf("Active() = %d, want 2", got)
	}
}

func TestDisconnectStopsTunnelAndClient(t *testing.T) {
	mstscPids := fakeMstscStays(t)
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "prod", conn.Connected)
	waitLines(t, mstscPids, 1)

	m.Disconnect("prod")
	if ev := next(t, m); ev.Alias != "prod" || ev.State != conn.Idle || ev.Err != nil {
		t.Fatalf("got %+v, want prod Idle", ev)
	}
	assertGone(t, filepath.Join(dir, "pids"))
	assertGone(t, mstscPids)
	if got := m.Active(); got != 0 {
		t.Errorf("Active() = %d, want 0", got)
	}
	var log []string
	for _, l := range m.Log("prod") {
		if l.Source == logs.Rdpgo {
			log = append(log, l.Text)
		}
	}
	if s := strings.Join(log, "\n"); !strings.Contains(s, "disconnecting") || !strings.Contains(s, "disconnected") {
		t.Errorf("rdpgo log lacks disconnect lines:\n%s", s)
	}
	if err := m.Connect(prod); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
}

func TestDisconnectDirect(t *testing.T) {
	mstscPids := fakeMstscStays(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected
	waitLines(t, mstscPids, 1)
	m.Disconnect("web")
	if ev := next(t, m); ev.State != conn.Idle || ev.Err != nil {
		t.Fatalf("got %+v, want Idle", ev)
	}
	assertGone(t, mstscPids)
}

func TestCloseAllLeavesNoChildren(t *testing.T) {
	mstscPids := fakeMstscStays(t)
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	for _, tg := range []hosts.Target{prod, prodAs("db"), web} {
		if err := m.Connect(tg); err != nil {
			t.Fatal(err)
		}
	}
	waitLines(t, mstscPids, 3)
	m.CloseAll()
	assertGone(t, filepath.Join(dir, "pids"))
	assertGone(t, mstscPids)
	if got := m.Active(); got != 0 {
		t.Errorf("Active() = %d, want 0", got)
	}
}

// noEvent fails if an event arrives soon.
func noEvent(t *testing.T, m *conn.Manager) {
	t.Helper()
	select {
	case ev := <-m.Events():
		t.Errorf("unexpected event %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestDisconnectIdleNoop(t *testing.T) {
	m := conn.New(client.Mstsc{})
	m.Disconnect("web")
	if s := m.State("web"); s != conn.Idle {
		t.Errorf("state %v, want Idle", s)
	}
	noEvent(t, m)
}

func TestDisconnectFailedNoop(t *testing.T) {
	fakeMstsc(t, "exit 1")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "web", conn.Failed)
	m.Disconnect("web")
	if s := m.State("web"); s != conn.Failed {
		t.Errorf("state %v, want Failed", s)
	}
	noEvent(t, m)
}
