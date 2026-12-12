// Package conn is the Connection manager: it owns every Connection,
// tracks its state and emits events for the TUI.
package conn

import (
	"context"
	"errors"
	"sync"

	"github.com/pjjimiso/rdpgo/internal/client"
	"github.com/pjjimiso/rdpgo/internal/hosts"
)

// State is a Target's Connection state.
type State int

const (
	Idle State = iota
	Tunneling
	Connected
	Failed
)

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

// Manager owns all Connections, keyed by Target alias.
type Manager struct {
	client client.Client
	events *queue

	ctx    context.Context // canceled by CloseAll
	cancel context.CancelFunc
	wg     sync.WaitGroup // running Connections

	mu      sync.Mutex
	states  map[string]State
	cancels map[string]context.CancelFunc // per open Connection
}

// New returns a Manager that launches c.
func New(c client.Client) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{client: c, events: newQueue(), ctx: ctx, cancel: cancel,
		states: map[string]State{}, cancels: map[string]context.CancelFunc{}}
}

// Events streams StateEvents in order. Never closed.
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
	if err != nil && !canceled {
		m.setLocked(t.Alias, Failed, err)
		return
	}
	m.setLocked(t.Alias, Idle, nil)
}

// open runs the client, through a Tunnel if t has a Jump host.
// The Tunnel is stopped and waited for before it returns.
func (m *Manager) open(ctx context.Context, t hosts.Target) error {
	addr, port := t.Address, t.Port
	if t.JumpHost != "" {
		tun, err := openTunnel(ctx, t)
		if err != nil {
			return err
		}
		defer tun.close()
		if err := tun.ready(ctx); err != nil {
			return err
		}
		addr, port = loopback, tun.port
		m.set(t.Alias, Connected, nil)
	}
	return m.client.Run(ctx, t, addr, port)
}

// set records a state and emits it. Push is under mu so events
// stay in state order.
func (m *Manager) set(alias string, s State, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.setLocked(alias, s, err)
}

func (m *Manager) setLocked(alias string, s State, err error) {
	m.states[alias] = s
	m.events.push(StateEvent{Alias: alias, State: s, Err: err})
}
