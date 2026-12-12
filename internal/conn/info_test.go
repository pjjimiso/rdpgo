package conn_test

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
)

// waitFailed reads events until alias is Failed.
func waitFailed(t *testing.T, m *conn.Manager, alias string) conn.StateEvent {
	t.Helper()
	for {
		if ev := next(t, m); ev.Alias == alias && ev.State == conn.Failed {
			return ev
		}
	}
}

func TestInfoTunnel(t *testing.T) {
	fakeMstscStays(t)
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	before := time.Now()
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, "prod", conn.Connected)
	info, ok := m.Info("prod")
	if !ok {
		t.Fatal("no Info while Connected")
	}
	port, _ := strconv.Atoi(strings.Split(lines(t, filepath.Join(dir, "tunnels"))[0], ":")[1])
	if info.Port != port {
		t.Errorf("Port %d, want %d", info.Port, port)
	}
	if info.Since.Before(before) || info.Since.After(time.Now()) {
		t.Errorf("Since %v not within Connect", info.Since)
	}
	m.Disconnect("prod")
	waitState(t, m, "prod", conn.Idle)
	if _, ok := m.Info("prod"); ok {
		t.Error("Info after Idle")
	}
}

func TestInfoDirect(t *testing.T) {
	fakeMstscStays(t)
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	info, ok := m.Info("web")
	if !ok || info.Port != 0 || info.Since.IsZero() {
		t.Errorf("got %+v %v, want no Port, Since set", info, ok)
	}
}

func TestErrKeptUntilNextAttempt(t *testing.T) {
	fakeMstsc(t, "exit 1")
	m := conn.New(client.Mstsc{})
	defer m.CloseAll()
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	waitFailed(t, m, "web")
	if err := m.Err("web"); err == nil || !strings.Contains(err.Error(), "exit code 1") {
		t.Fatalf("Err = %v, want exit code 1", err)
	}
	fakeMstscStays(t)
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	if err := m.Err("web"); err != nil {
		t.Errorf("Err = %v after retry, want nil", err)
	}
}

func TestClientLeftOpenAfterTunnelDied(t *testing.T) {
	mstscPids := fakeMstscStays(t)
	fakeSSHBody(t, `$SOCAT TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork OPEN:/dev/null &
sleep 0.3; kill $!; wait; exit 1`)
	m := conn.New(client.Mstsc{})
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	waitFailed(t, m, "prod")
	for _, connect := range []func() error{
		func() error { return m.Connect(prod) },
		func() error { return m.ConnectVerbose(prod) },
	} {
		if err := connect(); !errors.Is(err, conn.ErrClientOpen) {
			t.Errorf("got %v, want ErrClientOpen", err)
		}
	}
	if got := m.Active(); got != 1 {
		t.Errorf("Active() = %d, want 1", got)
	}
	m.Disconnect("prod")
	noEvent(t, m)
	if s := m.State("prod"); s != conn.Failed {
		t.Errorf("state %v, want Failed", s)
	}
	m.CloseAll()
	assertGone(t, mstscPids)
	if got := m.Active(); got != 0 {
		t.Errorf("Active() = %d after CloseAll, want 0", got)
	}
}
