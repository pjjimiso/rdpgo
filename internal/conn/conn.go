// Package conn is the Connection manager: it owns every Connection,
// tracks its state and emits events for the TUI.
package conn

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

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
	// ReadyTimeout bounds the wait for a Tunnel. Set before Connect.
	ReadyTimeout time.Duration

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
	return &Manager{ReadyTimeout: 15 * time.Second, client: c, events: newQueue(), states: map[string]State{}, ctx: ctx, cancel: cancel}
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
	case err != nil && ctx.Err() == nil:
		m.set(t.Alias, Failed, err)
	default:
		m.set(t.Alias, Idle, nil)
	}
}

// errReported: open already set the end state.
var errReported = errors.New("reported")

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
		rctx, cancel := context.WithTimeout(ctx, m.ReadyTimeout)
		err = tun.ready(rctx)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("tunnel not ready after %v", m.ReadyTimeout)
		}
		if err != nil {
			return err
		}
		m.set(t.Alias, Connected, nil)
		return m.watch(ctx, t, tun)
	}
	return m.client.Run(ctx, t, addr, port)
}

// watch runs the client through tun. If tun dies first, the Target
// is Failed at once and the client is left running.
func (m *Manager) watch(ctx context.Context, t hosts.Target, tun *tunnel) error {
	done := make(chan error, 1)
	go func() { done <- m.client.Run(ctx, t, loopback, tun.port) }()
	select {
	case err := <-done:
		return err
	case <-tun.done:
		if ctx.Err() != nil {
			return <-done
		}
		m.set(t.Alias, Failed, fmt.Errorf("tunnel died: %w", tun.exitErr()))
		<-done
		return errReported
	}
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
