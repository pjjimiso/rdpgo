// Package conn is the Connection manager: it owns every Connection,
// tracks its state and emits events for the TUI.
package conn

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/hosts"
	"github.com/pjjimiso/rdpgo/internal/logs"
)

// State is a Target's Connection state.
type State int

const (
	Idle State = iota
	Tunneling
	Connected
	Failed
)

func (s State) String() string {
	return [...]string{"Idle", "Tunneling", "Connected", "Failed"}[s]
}

var ErrAlreadyConnected = errors.New("already connected")

// Event is something the Manager reports. Read from Manager.Events.
type Event interface{ isEvent() }

// StateEvent: a Target's state changed. Err is set when State is Failed.
type StateEvent struct {
	Alias string
	State State
	Err   error
}

func (StateEvent) isEvent() {}

// LogEvent: a line was added to a Target's log.
type LogEvent struct {
	Alias string
	Line  logs.Line
}

func (LogEvent) isEvent() {}

// Manager owns all Connections, keyed by Target alias.
type Manager struct {
	// ReadyTimeout bounds the wait for a Tunnel. Set before Connect.
	ReadyTimeout time.Duration

	client client.Client
	events *queue

	ctx    context.Context // canceled by CloseAll
	cancel context.CancelFunc
	wg     sync.WaitGroup // running Connections

	mu     sync.Mutex // guards states; orders log lines with events
	states map[string]State
	logs   *logs.Store
}

// Option configures a Manager.
type Option func(*Manager)

// WithLogs sets the log Store. Default: memory only.
func WithLogs(s *logs.Store) Option { return func(m *Manager) { m.logs = s } }

// New returns a Manager that launches c.
func New(c client.Client, opts ...Option) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		ReadyTimeout: 15 * time.Second,
		client:       c,
		events:       newQueue(),
		states:       map[string]State{},
		logs:         logs.New("", logs.DefaultMax),
		ctx:          ctx,
		cancel:       cancel,
	}
	for _, o := range opts {
		o(m)
	}
	return m
}

// Log returns the Target's in-memory log, oldest first.
func (m *Manager) Log(alias string) []logs.Line { return m.logs.Lines(alias) }

// Events streams StateEvents and LogEvents in order. Never closed.
func (m *Manager) Events() <-chan Event { return m.events.out }

// State returns the Target's current state (Idle if unknown).
func (m *Manager) State(alias string) State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.states[alias]
}

// Connect opens a Connection to t. It returns at once; progress
// arrives on Events. A returned error means nothing changed.
func (m *Manager) Connect(t hosts.Target) error {
	if err := m.client.Available(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.states[t.Alias]; s == Tunneling || s == Connected {
		return ErrAlreadyConnected
	}
	first := Connected
	if t.JumpHost != "" {
		first = Tunneling
	} else {
		m.logLocked(t.Alias, logs.Rdpgo, fmt.Sprintf("connecting to %s:%d", t.Address, t.Port))
	}
	m.setLocked(t.Alias, first, nil)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.run(m.ctx, t)
	}()
	return nil
}

// CloseAll stops every Connection (mstsc and any Tunnel) and waits
// for it to exit. Minimal for #10; #8 owns quit/disconnect.
func (m *Manager) CloseAll() {
	m.cancel()
	m.wg.Wait()
}

// run drives one Connection to its end state. A cancel from
// CloseAll ends it as Idle, not Failed.
func (m *Manager) run(ctx context.Context, t hosts.Target) {
	err := m.open(ctx, t)
	switch {
	case err == errReported:
		return
	case err != nil && ctx.Err() == nil:
		m.set(t.Alias, Failed, err)
		return
	case err == nil:
		m.log(t.Alias, logs.Rdpgo, "client exited with exit code 0")
	}
	m.set(t.Alias, Idle, nil)
}

// errReported: open already set the end state.
var errReported = errors.New("reported")

// open runs the client, through a Tunnel if t has a Jump host.
// The Tunnel is stopped and waited for before it returns.
func (m *Manager) open(ctx context.Context, t hosts.Target) error {
	addr, port := t.Address, t.Port
	var tun *tunnel
	var sshExit func() error
	if t.JumpHost != "" {
		since := time.Now()
		sshOut := m.output(t.Alias, logs.SSH)
		defer sshOut.Close() // after tun.close: ssh has exited
		var err error
		tun, err = openTunnel(ctx, t, sshOut)
		if err != nil {
			return err
		}
		defer tun.close()
		sshExit = func() error { return m.sshExit(t.Alias, tun, sshOut, since) }
		rctx, cancel := context.WithTimeout(ctx, m.ReadyTimeout)
		err = tun.ready(rctx)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("tunnel not ready after %v", m.ReadyTimeout)
		}
		if errors.Is(err, errSSHExited) {
			return sshExit()
		}
		if err != nil {
			return err
		}
		addr, port = loopback, tun.port
		m.log(t.Alias, logs.Rdpgo, fmt.Sprintf("Tunnel ready on local port %d; connecting to %s:%d", port, addr, port))
		m.set(t.Alias, Connected, nil)
	}
	out := m.output(t.Alias, logs.Client)
	defer out.Close()
	run := func() error { return m.client.Run(ctx, t, addr, port, out) }
	if tun == nil {
		return run()
	}
	return m.watch(ctx, t.Alias, tun, run, sshExit)
}

// watch runs the client through tun. If tun dies first, the Target
// is Failed at once and the client is left running.
func (m *Manager) watch(ctx context.Context, alias string, tun *tunnel, run, sshExit func() error) error {
	done := make(chan error, 1)
	go func() { done <- run() }()
	select {
	case err := <-done:
		return err
	case <-tun.done:
		if ctx.Err() != nil {
			return <-done
		}
		m.set(alias, Failed, fmt.Errorf("tunnel died: %w", sshExit()))
		<-done
		return errReported
	}
}

// sshExit describes ssh's exit with the stderr it logged since since.
// Call after ssh exits.
func (m *Manager) sshExit(alias string, tun *tunnel, sshOut io.Closer, since time.Time) error {
	sshOut.Close() // flush a partial last line
	var out []string
	for _, l := range m.logs.Lines(alias) {
		if l.Source == logs.SSH && !l.Time.Before(since) {
			out = append(out, l.Text)
		}
	}
	if len(out) > sshErrLines {
		out = out[len(out)-sshErrLines:]
	}
	return tun.exitErr(strings.Join(out, " "))
}

// sshErrLines caps the ssh output in an error.
const sshErrLines = 5

// output returns a writer that logs each line under src. Close it
// after the process exits to flush a partial last line. The hook
// for process output: client stdout+stderr, ssh stderr.
func (m *Manager) output(alias string, src logs.Source) io.WriteCloser {
	return logs.NewLineWriter(func(s string) { m.log(alias, src, s) })
}

func (m *Manager) log(alias string, src logs.Source, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logLocked(alias, src, text)
}

func (m *Manager) logLocked(alias string, src logs.Source, text string) {
	l := logs.Line{Time: time.Now(), Source: src, Text: text}
	m.logs.Add(alias, l)
	m.events.push(LogEvent{Alias: alias, Line: l})
}

// set records a state and emits it. Push is under mu so events
// stay in state order.
func (m *Manager) set(alias string, s State, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setLocked(alias, s, err)
}

func (m *Manager) setLocked(alias string, s State, err error) {
	text := "state " + s.String()
	if err != nil {
		text += ": " + err.Error()
	}
	m.logLocked(alias, logs.Rdpgo, text)
	m.states[alias] = s
	m.events.push(StateEvent{Alias: alias, State: s, Err: err})
}
