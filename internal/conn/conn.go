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

var (
	ErrAlreadyConnected  = errors.New("already connected")
	ErrTunnelUnsupported = errors.New("Tunnels not supported yet") // until #5
)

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

	mu     sync.Mutex
	states map[string]State
}

// New returns a Manager that launches c.
func New(c client.Client) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{client: c, events: newQueue(), states: map[string]State{}, ctx: ctx, cancel: cancel}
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
	if t.JumpHost != "" {
		return ErrTunnelUnsupported
	}
	if err := m.client.Available(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.states[t.Alias]; s == Tunneling || s == Connected {
		return ErrAlreadyConnected
	}
	m.setLocked(t.Alias, Connected, nil)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		err := m.client.Run(m.ctx, t, t.Address, t.Port)
		if err != nil && m.ctx.Err() == nil {
			m.set(t.Alias, Failed, err)
			return
		}
		m.set(t.Alias, Idle, nil)
	}()
	return nil
}

// CloseAll stops every Connection and waits for it to exit.
// Minimal for #10; #8 owns quit/disconnect.
func (m *Manager) CloseAll() {
	m.cancel()
	m.wg.Wait()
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
