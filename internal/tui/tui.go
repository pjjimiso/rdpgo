// Package tui is the Bubble Tea UI.
package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pjjimiso/rdpgo/internal/conn"
	"github.com/pjjimiso/rdpgo/internal/hosts"
)

// item adapts a Target and its state to list.DefaultItem.
type item struct {
	t     hosts.Target
	state conn.State
	err   error // last error while Failed
}

var markers = map[conn.State]string{
	conn.Idle:      "○",
	conn.Tunneling: "…",
	conn.Connected: "●",
	conn.Failed:    "✗",
}

func (i item) Title() string { return markers[i.state] + " " + i.t.Alias }
func (i item) Description() string {
	if i.state == conn.Failed && i.err != nil {
		return i.t.Address + " · " + i.err.Error()
	}
	return i.t.Address
}
func (i item) FilterValue() string { return i.t.Alias }

var (
	hintStyle    = lipgloss.NewStyle().Padding(1, 2).Faint(true)
	detailsStyle = lipgloss.NewStyle().Padding(1, 2).Border(lipgloss.NormalBorder(), false, false, false, true)
	labelStyle   = lipgloss.NewStyle().Faint(true)
)

// details renders how t will connect.
func details(t hosts.Target) string {
	jump := "direct"
	if t.JumpHost != "" {
		jump = fmt.Sprintf("%s (%s)", t.JumpHost, t.JumpSource)
	}
	user := t.User
	if user == "" {
		user = "-"
	}
	rows := [][2]string{
		{"Alias", t.Alias},
		{"Address", t.Address},
		{"Port", fmt.Sprint(t.Port)},
		{"User", user},
		{"Jump host", jump},
	}
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(labelStyle.Render(fmt.Sprintf("%-10s", r[0])) + r[1])
	}
	return b.String()
}

var connectKey = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect"))

// eventMsg carries a Connection manager event into Update.
type eventMsg struct{ ev conn.Event }

// Model is the root TUI model.
type Model struct {
	list          list.Model
	conn          *conn.Manager
	hint          string // shown when the hosts file is missing
	width, height int
}

// New builds the TUI. If missingPath is set, the list is empty
// and a hint names the hosts file to create.
func New(targets []hosts.Target, missingPath string, mgr *conn.Manager) Model {
	items := make([]list.Item, len(targets))
	for i, t := range targets {
		items[i] = item{t: t, state: mgr.State(t.Alias)}
	}
	l := list.New(items, list.NewDefaultDelegate(), 0, 0)
	l.Title = "rdpgo"
	l.SetStatusBarItemName("target", "targets")
	// Default Quit is q+esc; esc must only leave the filter.
	l.KeyMap.Quit = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))
	l.AdditionalShortHelpKeys = func() []key.Binding { return []key.Binding{connectKey} }

	m := Model{list: l, conn: mgr}
	if missingPath != "" {
		m.hint = "No hosts file. Create " + missingPath
	}
	return m
}

func (m Model) Init() tea.Cmd { return m.waitEvent() }

// waitEvent blocks off the UI goroutine for the next manager event.
func (m Model) waitEvent() tea.Cmd {
	return func() tea.Msg { return eventMsg{<-m.conn.Events()} }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width/2, msg.Height)
	case eventMsg:
		if ev, ok := msg.ev.(conn.StateEvent); ok {
			m.applyState(ev)
		}
		return m, m.waitEvent()
	case tea.KeyPressMsg:
		if m.list.FilterState() != list.Filtering && key.Matches(msg, connectKey) {
			return m, m.connect()
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

// connect opens a Connection to the highlighted Target.
func (m *Model) connect() tea.Cmd {
	it, ok := m.list.SelectedItem().(item)
	if !ok {
		return nil
	}
	if err := m.conn.Connect(it.t); err != nil {
		msg := err.Error()
		if err == conn.ErrAlreadyConnected {
			msg = it.t.Alias + " is already connected"
		}
		return m.list.NewStatusMessage(msg)
	}
	return nil
}

// applyState updates the item for ev.Alias, if listed.
func (m *Model) applyState(ev conn.StateEvent) {
	for i, li := range m.list.Items() {
		if it, ok := li.(item); ok && it.t.Alias == ev.Alias {
			it.state, it.err = ev.State, ev.Err
			m.list.SetItem(i, it)
			return
		}
	}
}

func (m Model) View() tea.View {
	s := m.list.View()
	if m.hint != "" {
		title := m.list.Styles.TitleBar.Render(m.list.Styles.Title.Render(m.list.Title))
		s = lipgloss.JoinVertical(lipgloss.Left, title, hintStyle.Width(m.width).Render(m.hint))
	} else if it, ok := m.list.SelectedItem().(item); ok {
		pane := detailsStyle.Width(m.width - m.list.Width()).Height(m.height).Render(details(it.t))
		s = lipgloss.JoinHorizontal(lipgloss.Top, s, pane)
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}
