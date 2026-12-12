package conn_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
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

var prod = hosts.Target{Alias: "prod", Address: "prod.example.com", Port: 3390, User: `AMR\me`, JumpHost: "uts1", JumpSource: hosts.JumpHostsFile}

// fakeSSH puts an ssh script first on PATH that saves its args and
// pid to dir, then becomes a listener on the -L local port.
func fakeSSH(t *testing.T) (dir string) {
	t.Helper()
	return fakeSSHBody(t, "exec $SOCAT TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork OPEN:/dev/null")
}

// fakeSSHBody is fakeSSH with a custom body. The body sees $port
// (the -L local port), $SOCAT and $DIR.
func fakeSSHBody(t *testing.T, body string) (dir string) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	socat, err := exec.LookPath("socat")
	if err != nil {
		t.Skip("socat not found (use nix develop)")
	}
	dir = t.TempDir()
	script := "#!" + bash + `
DIR="` + dir + `" SOCAT="` + socat + `"
printf '%s\n' "$@" > "$DIR/args"
echo $$ > "$DIR/pid"
echo $$ >> "$DIR/pids"
while [ $# -gt 0 ]; do [ "$1" = -L ] && L=$2; shift; done
echo "$L" >> "$DIR/forwards"
IFS=: read -r _ port _ <<< "$L"
` + body + "\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestTunnelTunnelingConnectedIdle(t *testing.T) {
	fakeMstsc(t, "sleep 0.2")
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	for _, want := range []conn.State{conn.Tunneling, conn.Connected, conn.Idle} {
		if ev := next(t, m); ev.Alias != "prod" || ev.State != want || ev.Err != nil {
			t.Fatalf("got %+v, want prod %v", ev, want)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("ssh pid %d still exists (kill -0: %v)", pid, err)
	}
}

// connectTunnel connects tg via fake ssh and waits for Idle.
// Returns the ssh args and the local port from -L.
func connectTunnel(t *testing.T, tg hosts.Target) (args []string, port string) {
	t.Helper()
	dir := fakeSSH(t)
	m := conn.New(client.Mstsc{})
	if err := m.Connect(tg); err != nil {
		t.Fatal(err)
	}
	for ev := next(t, m); ev.State != conn.Idle; ev = next(t, m) {
		if ev.State == conn.Failed {
			t.Fatalf("got %+v", ev)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	args = strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	for i, a := range args {
		if a == "-L" && i+1 < len(args) {
			port = strings.Split(args[i+1], ":")[1]
		}
	}
	return args, port
}

func TestTunnelSSHArgs(t *testing.T) {
	fakeMstsc(t, "exit 0")
	args, port := connectTunnel(t, prod)
	if _, err := strconv.Atoi(port); err != nil || port == "0" {
		t.Fatalf("bad local port %q in %q", port, args)
	}
	want := []string{"-N",
		"-o", "BatchMode=yes",
		"-o", "ExitOnForwardFailure=yes",
		"-o", "LogLevel=ERROR",
		"-L", "127.0.0.1:" + port + ":prod.example.com:3390",
		"uts1"}
	if strings.Join(args, " ") != strings.Join(want, " ") {
		t.Errorf("args\n got %q\nwant %q", args, want)
	}
}

func TestTunnelChainedJumpFromSSHConfig(t *testing.T) {
	fakeMstsc(t, "exit 0")
	tg := prod
	tg.JumpHost, tg.JumpSource = "uts0,uts1", hosts.JumpSSHConfig
	args, _ := connectTunnel(t, tg)
	if got := strings.Join(args[len(args)-3:], " "); got != "-J uts0 uts1" {
		t.Errorf("args end %q, want %q", got, "-J uts0 uts1")
	}
}

func TestTunnelRDPFilePointsAtLoopback(t *testing.T) {
	out := t.TempDir()
	fakeMstsc(t, `p="$1"; command -v wslpath >/dev/null && p=$(wslpath -u "$1")
cp "$p" "`+out+`/got.rdp"`)
	_, port := connectTunnel(t, prod)
	data, err := os.ReadFile(filepath.Join(out, "got.rdp"))
	if err != nil {
		t.Fatal(err)
	}
	want := "full address:s:127.0.0.1:" + port + "\r\n"
	if !strings.Contains(string(data), want) {
		t.Errorf("missing %q in:\n%s", want, data)
	}
}

func TestReloadLeavesConnectionAlone(t *testing.T) {
	out := t.TempDir()
	fakeMstsc(t, `echo $$ > "`+out+`/pid"; exec sleep 30`)
	m := conn.New(client.Mstsc{})
	if err := m.Connect(web); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Connected

	// Reload: web is renamed away.
	reloaded, err := hosts.Parse(strings.NewReader("Host web2\n  HostName web.example.com\n  ProxyJump none\n"))
	if err != nil || len(reloaded) != 1 {
		t.Fatalf("parse: %v %+v", err, reloaded)
	}
	select {
	case ev := <-m.Events():
		t.Fatalf("unexpected event %+v", ev)
	case <-time.After(200 * time.Millisecond):
	}
	if s := m.State("web"); s != conn.Connected {
		t.Fatalf("state %v, want Connected", s)
	}

	pid, err := os.ReadFile(filepath.Join(out, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	m.CloseAll()
	if ev := next(t, m); ev.Alias != "web" || ev.State != conn.Idle || ev.Err != nil {
		t.Fatalf("got %+v, want web Idle", ev)
	}
	if err := exec.Command("kill", "-0", strings.TrimSpace(string(pid))).Run(); err == nil {
		t.Errorf("client pid %s still running", pid)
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

func TestTunnelSSHExitsEarlyFails(t *testing.T) {
	fakeMstsc(t, "exit 0")
	fakeSSHBody(t, "echo 'Permission denied (publickey).' >&2; exit 255")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Tunneling
	ev := next(t, m)
	if ev.State != conn.Failed || ev.Err == nil {
		t.Fatalf("got %+v, want Failed with error", ev)
	}
	for _, want := range []string{"Permission denied (publickey)", "exit code 255"} {
		if !strings.Contains(ev.Err.Error(), want) {
			t.Errorf("error %q lacks %q", ev.Err, want)
		}
	}
}

// gone fails if the pid saved in dir/pid still exists.
func gone(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("pid %d still exists (kill -0: %v)", pid, err)
	}
}

func TestTunnelNotReadyTimesOut(t *testing.T) {
	fakeMstsc(t, "exit 0")
	dir := fakeSSHBody(t, "exec sleep 30")
	m := conn.New(client.Mstsc{})
	m.ReadyTimeout = 300 * time.Millisecond
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Tunneling
	ev := next(t, m)
	if ev.State != conn.Failed || ev.Err == nil {
		t.Fatalf("got %+v, want Failed with error", ev)
	}
	if !strings.Contains(ev.Err.Error(), "not ready") {
		t.Errorf("error %q lacks %q", ev.Err, "not ready")
	}
	gone(t, dir)
}

func TestTunnelDiesWhileConnectedFails(t *testing.T) {
	out := t.TempDir()
	fakeMstsc(t, `echo $$ > "`+out+`/pid"; exec sleep 1`)
	fakeSSHBody(t, `$SOCAT TCP-LISTEN:$port,bind=127.0.0.1,reuseaddr,fork OPEN:/dev/null &
sleep 0.3; kill $!; wait; echo 'Connection reset' >&2; exit 1`)
	m := conn.New(client.Mstsc{})
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Tunneling
	next(t, m) // Connected
	ev := next(t, m)
	if ev.State != conn.Failed || ev.Err == nil || !strings.Contains(ev.Err.Error(), "Connection reset") {
		t.Fatalf("got %+v, want Failed with ssh error", ev)
	}
	b, err := os.ReadFile(filepath.Join(out, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("mstsc pid %d stopped: %v", pid, err)
	}
	// mstsc exits later: Target stays Failed.
	select {
	case ev := <-m.Events():
		t.Fatalf("unexpected event %+v", ev)
	case <-time.After(1500 * time.Millisecond):
	}
	if s := m.State("prod"); s != conn.Failed {
		t.Errorf("state %v, want Failed", s)
	}
}

func TestTunnelRetryAfterFailed(t *testing.T) {
	fakeMstsc(t, "exit 0")
	fakeSSHBody(t, "echo 'Permission denied (publickey).' >&2; exit 255")
	m := conn.New(client.Mstsc{})
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	next(t, m) // Tunneling
	if ev := next(t, m); ev.State != conn.Failed {
		t.Fatalf("got %+v, want Failed", ev)
	}

	fakeSSH(t) // key fixed
	if err := m.Connect(prod); err != nil {
		t.Fatal(err)
	}
	for _, want := range []conn.State{conn.Tunneling, conn.Connected, conn.Idle} {
		if ev := next(t, m); ev.State != want || ev.Err != nil {
			t.Fatalf("got %+v, want %v with no error", ev, want)
		}
	}
}
