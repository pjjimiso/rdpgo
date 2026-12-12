package conn_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/hosts"
)

var web = hosts.Target{Alias: "web", Address: "web.example.com", Port: 3389, User: `AMR\me`}

// fakeMstsc puts a bash script named mstsc.exe first on PATH.
func fakeMstsc(t *testing.T, body string) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	dir := t.TempDir()
	script := "#!" + bash + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "mstsc.exe"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// next returns the next StateEvent, skipping LogEvents, or fails
// after a timeout.
func next(t *testing.T, m *conn.Manager) conn.StateEvent {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-m.Events():
			switch ev := ev.(type) {
			case conn.StateEvent:
				return ev
			case conn.LogEvent:
			default:
				t.Fatalf("got %T, want StateEvent", ev)
			}
		case <-timeout:
			t.Fatal("timed out waiting for event")
		}
	}
}

func TestDirectExitZero(t *testing.T) {
	fakeMstsc(t, "sleep 0.2; exit 0")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	if ev := next(t, m); ev.Alias != "web" || ev.State != conn.Connected {
		t.Fatalf("got %+v, want web Connected", ev)
	}
	if ev := next(t, m); ev.State != conn.Idle || ev.Err != nil {
		t.Fatalf("got %+v, want Idle", ev)
	}
}

func TestRDPFileWrittenAndDeleted(t *testing.T) {
	out := t.TempDir()
	// Fake saves the file it got and its path. On WSL, $1 is a Windows path.
	fakeMstsc(t, `p="$1"; command -v wslpath >/dev/null && p=$(wslpath -u "$1")
cp "$p" "`+out+`/got.rdp"; printf %s "$p" > "`+out+`/path"`)
	m := conn.New(client.Mstsc{})
	tg := web
	tg.Port = 3390
	if err := m.Connect(tg); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected
	if ev := next(t, m); ev.State != conn.Idle {
		t.Fatalf("got %+v, want Idle", ev)
	}

	data, err := os.ReadFile(filepath.Join(out, "got.rdp"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		got[strings.TrimRight(l, "\r")] = true
	}
	for _, want := range []string{
		"full address:s:web.example.com:3390",
		`username:s:AMR\me`,
		"prompt for credentials:i:1",
		"screen mode id:i:1",    // windowed
		"redirectclipboard:i:1", // clipboard on
		"smart sizing:i:1",      // smart sizing on
		"drivestoredirect:s:",   // no drives
		"use multimon:i:0",      // single monitor
	} {
		if !got[want] {
			t.Errorf("missing line %q in:\n%s", want, data)
		}
	}

	path, err := os.ReadFile(filepath.Join(out, "path"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(string(path)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rdp file %s not deleted: %v", path, err)
	}
}

func TestNoMstscUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); !errors.Is(err, client.ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
	if s := m.State("web"); s != conn.Idle {
		t.Errorf("state %v, want Idle", s)
	}
	select {
	case ev := <-m.Events():
		t.Errorf("unexpected event %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestConnectWhileConnectedRejected(t *testing.T) {
	fakeMstsc(t, "sleep 0.3")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected
	if err := m.Connect(web); !errors.Is(err, conn.ErrAlreadyConnected) {
		t.Fatalf("got %v, want ErrAlreadyConnected", err)
	}
	if ev := next(t, m); ev.State != conn.Idle {
		t.Fatalf("got %+v, want Idle (only one Connection)", ev)
	}
}

func TestJumpHostNotSupportedYet(t *testing.T) {
	fakeMstsc(t, "exit 0")
	m := conn.New(client.Mstsc{})
	tg := web
	tg.JumpHost = "uts1"
	if err := m.Connect(tg); !errors.Is(err, conn.ErrTunnelUnsupported) {
		t.Fatalf("got %v, want ErrTunnelUnsupported", err)
	}
	if s := m.State("web"); s != conn.Idle {
		t.Errorf("state %v, want Idle", s)
	}
}

func TestDirectExitNonZeroFails(t *testing.T) {
	fakeMstsc(t, "exit 1")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected
	ev := next(t, m)
	if ev.State != conn.Failed || ev.Err == nil {
		t.Fatalf("got %+v, want Failed with error", ev)
	}
	if !strings.Contains(ev.Err.Error(), "exit code 1") {
		t.Errorf("error %q lacks exit code", ev.Err)
	}
}
