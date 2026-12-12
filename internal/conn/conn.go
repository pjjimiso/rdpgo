// Package conn is the Connection manager: it owns every Connection,
// tracks its state and emits events for the TUI.
package conn

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	client client.Client
	events *queue

	ctx    context.Context // canceled by CloseAll
	cancel context.CancelFunc
	wg     sync.WaitGroup // running Connections

	mu      sync.Mutex // guards states, cancels; orders log lines with events
	states  map[string]State
	cancels map[string]context.CancelFunc // per open Connection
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
		client:  c,
		events:  newQueue(),
		states:  map[string]State{},
		cancels: map[string]context.CancelFunc{},
		logs:    logs.New("", logs.DefaultMax),
		ctx:     ctx,
		cancel:  cancel,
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
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancels[t.Alias] = cancel
	m.setLocked(t.Alias, first, nil)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.run(ctx, t)
	}()
	return nil
}

// Disconnect stops the Target's Connection (client and Tunnel).
// It returns at once; Idle arrives on Events. No-op if not open.
func (m *Manager) Disconnect(alias string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cancel := m.cancels[alias]; cancel != nil {
		m.logLocked(alias, logs.Rdpgo, "disconnecting")
		cancel()
	}
}

// Active counts open (Tunneling or Connected) Connections.
func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cancels)
}

// CloseAll stops every Connection and waits for its processes to
// exit. The Manager is unusable afterwards.
func (m *Manager) CloseAll() {
	m.cancel()
	m.wg.Wait()
}

// run drives one Connection to its end state. A cancel
// (Disconnect, CloseAll) ends it as Idle, not Failed.
func (m *Manager) run(ctx context.Context, t hosts.Target) {
	err := m.open(ctx, t)
	canceled := ctx.Err() != nil
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancels[t.Alias]()
	delete(m.cancels, t.Alias)
	switch {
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

// open runs the client, through a Tunnel if t has a Jump host.
// The Tunnel is stopped and waited for before it returns.
func (m *Manager) open(ctx context.Context, t hosts.Target) error {
	addr, port := t.Address, t.Port
	if t.JumpHost != "" {
		sshOut := m.output(t.Alias, logs.SSH)
		defer sshOut.Close() // after tun.close: ssh has exited
		tun, err := openTunnel(ctx, t, sshOut)
		if err != nil {
			return err
		}
		defer tun.close()
		if err := tun.ready(ctx); err != nil {
			return err
		}
		addr, port = loopback, tun.port
		m.log(t.Alias, logs.Rdpgo, fmt.Sprintf("Tunnel ready on local port %d; connecting to %s:%d", port, addr, port))
		m.set(t.Alias, Connected, nil)
	}
	out := m.output(t.Alias, logs.Client)
	defer out.Close()
	return m.client.Run(ctx, t, addr, port, out)
}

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
