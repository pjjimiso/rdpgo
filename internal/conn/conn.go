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

	mu      sync.Mutex // guards states, cancels; orders log lines with events
	states  map[string]State
	cancels map[string]*handle // per running Connection
	logs    *logs.Store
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
		cancels:      map[string]*handle{},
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
	return m.connectLocked(t, false)
}

// ConnectVerbose is Connect with ssh -v. An open Connection is
// disconnected first; the verbose one starts once it is Idle.
func (m *Manager) ConnectVerbose(t hosts.Target) error {
	if err := m.client.Available(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.cancels[t.Alias]
	if h == nil || !m.isOpen(t.Alias) {
		return m.connectLocked(t, true)
	}
	m.logLocked(t.Alias, logs.Rdpgo, "disconnecting for verbose reconnect")
	h.cancel()
	m.wg.Add(1) // old run is still counted, so safe vs CloseAll
	go func() {
		defer m.wg.Done()
		<-h.done // old ssh and client have exited
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.ctx.Err() != nil {
			return // CloseAll
		}
		if err := m.connectLocked(t, true); err != nil {
			m.logLocked(t.Alias, logs.Rdpgo, "verbose reconnect: "+err.Error())
		}
	}()
	return nil
}

// connectLocked starts a Connection. Caller holds mu.
func (m *Manager) connectLocked(t hosts.Target, verbose bool) error {
	if m.isOpen(t.Alias) {
		return ErrAlreadyConnected
	}
	if verbose {
		text := "verbose Connection (ssh -v)"
		if t.JumpHost == "" {
			text = "verbose Connection (direct: no ssh)"
		}
		m.logLocked(t.Alias, logs.Rdpgo, text)
	}
	first := Connected
	if t.JumpHost != "" {
		first = Tunneling
	} else {
		m.logLocked(t.Alias, logs.Rdpgo, fmt.Sprintf("connecting to %s:%d", t.Address, t.Port))
	}
	ctx, cancel := context.WithCancel(m.ctx)
	h := &handle{cancel: cancel, done: make(chan struct{})}
	m.cancels[t.Alias] = h
	m.setLocked(t.Alias, first, nil)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.run(ctx, t, verbose, h)
	}()
	return nil
}

// Disconnect stops the Target's Connection (client and Tunnel).
// It returns at once; Idle arrives on Events. No-op if not open.
func (m *Manager) Disconnect(alias string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.cancels[alias]
	if h == nil || !m.isOpen(alias) {
		return
	}
	m.logLocked(alias, logs.Rdpgo, "disconnecting")
	h.cancel()
}

// isOpen: Tunneling or Connected. Caller holds mu.
func (m *Manager) isOpen(alias string) bool {
	s := m.states[alias]
	return s == Tunneling || s == Connected
}

// Active counts open (Tunneling or Connected) Connections.
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for alias := range m.cancels {
		if m.isOpen(alias) {
			n++
		}
	}
	return n
}

// handle lets run tell its own cancels entry from a newer one.
type handle struct {
	cancel context.CancelFunc
	done   chan struct{} // closed when run has set its end state
}

// CloseAll stops every Connection and waits for its processes to
// exit. The Manager is unusable afterwards.
func (m *Manager) CloseAll() {
	m.cancel()
	m.wg.Wait()
}

// run drives one Connection to its end state. A cancel
// (Disconnect, CloseAll) ends it as Idle, not Failed.
func (m *Manager) run(ctx context.Context, t hosts.Target, verbose bool, h *handle) {
	err := m.open(ctx, t, verbose)
	canceled := ctx.Err() != nil
	m.mu.Lock()
	defer m.mu.Unlock()
	defer close(h.done)
	h.cancel()
	if m.cancels[t.Alias] == h { // a reconnect after Failed may own it
		delete(m.cancels, t.Alias)
	}
	switch {
	case err == errReported:
		return
	case err != nil && !canceled:
		m.setLocked(t.Alias, Failed, err)
		return
	case canceled:
		m.logLocked(t.Alias, logs.Rdpgo, "disconnected")
	case err == nil:
		m.logLocked(t.Alias, logs.Rdpgo, "client exited with exit code 0")
	}
	m.setLocked(t.Alias, Idle, nil)
}

// errReported: open already set the end state.
var errReported = errors.New("reported")

// open runs the client, through a Tunnel if t has a Jump host.
// The Tunnel is stopped and waited for before it returns.
func (m *Manager) open(ctx context.Context, t hosts.Target, verbose bool) error {
	addr, port := t.Address, t.Port
	var tun *tunnel
	var sshExit func() error
	if t.JumpHost != "" {
		since := time.Now()
		sshOut := m.output(t.Alias, logs.SSH)
		defer sshOut.Close() // after tun.close: ssh has exited
		var err error
		tun, err = openTunnel(ctx, t, verbose, sshOut)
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
