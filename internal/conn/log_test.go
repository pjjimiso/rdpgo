package conn_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/logs"
)

// connectOnce runs one Connection to web and waits for it to end.
func connectOnce(t *testing.T, m *conn.Manager) {
	t.Helper()
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected
	next(t, m) // Idle or Failed
}

// texts returns the Target's log line texts from src.
func texts(m *conn.Manager, alias string, src logs.Source) []string {
	var out []string
	for _, l := range m.Log(alias) {
		if l.Source == src {
			out = append(out, l.Text)
		}
	}
	return out
}

// stateDir points XDG_STATE_HOME at a temp dir; returns the log dir.
func stateDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("XDG_STATE_HOME", d)
	return filepath.Join(d, "rdpgo")
}

func newManager(t *testing.T, max int) *conn.Manager {
	t.Helper()
	dir, err := logs.Dir()
	if err != nil {
		t.Fatal(err)
	}
	return conn.New(client.Mstsc{}, conn.WithLogs(logs.New(dir, max)))
}

func TestClientOutputLogged(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, `echo out; printf 'err\r\npartial' >&2`)
	m := newManager(t, 100)
	connectOnce(t, m)
	got := texts(m, "web", logs.Client)
	want := []string{"out", "err", "partial"}
	slices.Sort(got) // stdout/stderr interleave freely
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("client lines %q, want %q", got, want)
	}
}

func TestSSHStderrLogged(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, "exit 0")
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	bin := t.TempDir()
	script := "#!" + bash + "\necho 'Permission denied (publickey).' >&2; exit 255\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	m := newManager(t, 100)
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Tunneling
	if ev := next(t, m); ev.State != conn.Failed {
		t.Fatalf("got %+v, want Failed", ev)
	}
	if got := texts(m, "prod", logs.SSH); !slices.Equal(got, []string{"Permission denied (publickey)."}) {
		t.Errorf("ssh lines %q", got)
	}
}

func TestTunnelLocalPortLogged(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, "exit 0")
	fakeSSH(t)
	m := newManager(t, 100)
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	for ev := next(t, m); ev.State != conn.Idle; ev = next(t, m) {
		if ev.State == conn.Failed {
			t.Fatalf("got %+v", ev)
		}
	}
	got := strings.Join(texts(m, "prod", logs.Rdpgo), "\n")
	want := regexp.MustCompile(`(?s)state Tunneling.*local port \d+.*state Connected.*exit code 0.*state Idle`)
	if !want.MatchString(got) {
		t.Errorf("rdpgo lines:\n%s\nwant match %s", got, want)
	}
}

func TestStateChangesLoggedInOrder(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, "exit 1")
	m := newManager(t, 100)
	connectOnce(t, m)
	got := strings.Join(texts(m, "web", logs.Rdpgo), "\n")
	want := regexp.MustCompile(`(?s)state Connected.*state Failed: mstsc exited with exit code 1`)
	if !want.MatchString(got) {
		t.Errorf("rdpgo lines:\n%s\nwant match %s", got, want)
	}
}

func TestExitCodeZeroLogged(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, "exit 0")
	m := newManager(t, 100)
	connectOnce(t, m)
	got := strings.Join(texts(m, "web", logs.Rdpgo), "\n")
	want := regexp.MustCompile(`(?s)state Connected.*exit code 0.*state Idle`)
	if !want.MatchString(got) {
		t.Errorf("rdpgo lines:\n%s\nwant match %s", got, want)
	}
}

func TestLogFileWrittenToXDGStateHome(t *testing.T) {
	dir := stateDir(t)
	fakeMstsc(t, "echo hello")
	m := newManager(t, 100)
	connectOnce(t, m)
	data, err := os.ReadFile(filepath.Join(dir, "web.log"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3} \[client\] hello$`)
	if !line.Match(data) {
		t.Errorf("log file lacks timestamped client line:\n%s", data)
	}
}

func TestLogDirDefaultsToLocalState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	got, err := logs.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".local", "state", "rdpgo"); got != want {
		t.Errorf("Dir() = %s, want %s", got, want)
	}
}

func TestLogFileAppended(t *testing.T) {
	dir := stateDir(t)
	fakeMstsc(t, "exit 0")
	m := newManager(t, 100)
	connectOnce(t, m)
	connectOnce(t, m)
	connectOnce(t, newManager(t, 100)) // after a restart
	data, err := os.ReadFile(filepath.Join(dir, "web.log"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "[rdpgo] state Connected"); n != 3 {
		t.Errorf("%d Connections in log file, want 3:\n%s", n, data)
	}
}

func TestLogCapDropsOldest(t *testing.T) {
	stateDir(t)
	fakeMstsc(t, "for i in $(seq 1 20); do echo $i; done")
	m := newManager(t, 5)
	connectOnce(t, m)
	if n := len(m.Log("web")); n != 5 {
		t.Fatalf("%d lines, want 5", n)
	}
	got := texts(m, "web", logs.Client)
	for i := 1; i <= 15; i++ {
		if slices.Contains(got, strconv.Itoa(i)) {
			t.Errorf("old line %d kept: %q", i, got)
		}
	}
	if !slices.Contains(got, "20") {
		t.Errorf("newest line 20 dropped: %q", got)
	}
}
