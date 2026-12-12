// Package tui is the Bubble Tea UI.
package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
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
	promptStyle  = lipgloss.NewStyle().Bold(true).PaddingLeft(2)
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

var (
	connectKey = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect"))
	editKey    = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit hosts"))
	reloadKey  = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload"))
	disconnKey = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "disconnect"))
	quitKey    = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))
	yesKey     = key.NewBinding(key.WithKeys("y", "Y"))
	noKey      = key.NewBinding(key.WithKeys("n", "N", "esc"))
)

// closedMsg: CloseAll finished.
type closedMsg struct{}

// editedMsg: the editor exited.
type editedMsg struct{ err error }

// eventMsg carries a Connection manager event into Update.
type eventMsg struct{ ev conn.Event }

// quitStep is where a q quit is.
type quitStep int

const (
	notQuitting quitStep = iota
	confirming           // asked to close open Connections
	closing              // CloseAll running
)

// Model is the root TUI model.
type Model struct {
	list          list.Model
	conn          *conn.Manager
	path          string // hosts file
	hint          string // shown when the hosts file is missing
	quit          quitStep
	width, height int
}

// New builds the TUI for the hosts file at path. If missing, the
// list is empty and a hint says how to create it.
func New(path string, targets []hosts.Target, missing bool, mgr *conn.Manager) Model {
	l := list.New(nil, list.NewDefaultDelegate(), 0, 0)
	l.Title = "rdpgo"
	l.SetStatusBarItemName("target", "targets")
	// Default Quit is q+esc; esc must only leave the filter.
	l.KeyMap.Quit = quitKey
	l.AdditionalShortHelpKeys = func() []key.Binding { return []key.Binding{connectKey, disconnKey, editKey, reloadKey} }

	m := Model{list: l, conn: mgr, path: path}
	m.setTargets(targets, missing)
	return m
}

// setTargets replaces the Target list only; Connections are untouched.
func (m *Model) setTargets(targets []hosts.Target, missing bool) {
	m.hint = ""
	if missing {
		m.hint = "No hosts file at " + m.path + ". Press e to create it from an example."
	}
	items := make([]list.Item, len(targets))
	for i, t := range targets {
		items[i] = item{t: t, state: m.conn.State(t.Alias)}
	}
	m.list.SetItems(items)
}

// reload re-reads the hosts file.
func (m *Model) reload() tea.Cmd {
	targets, err := hosts.Load(m.path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return m.list.NewStatusMessage("reload: " + err.Error())
	}
	m.setTargets(targets, missing)
	return m.list.NewStatusMessage("Reloaded hosts file")
}

// edit opens the hosts file in $EDITOR (default vi), creating it
// from the example first if missing.
func (m *Model) edit() tea.Cmd {
	if err := hosts.CreateExample(m.path); err != nil && !errors.Is(err, fs.ErrExist) {
		return m.list.NewStatusMessage("create hosts file: " + err.Error())
	}
	args := strings.Fields(os.Getenv("EDITOR"))
	if len(args) == 0 {
		args = []string{"vi"}
	}
	c := exec.Command(args[0], append(args[1:], m.path)...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editedMsg{err} })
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
	case editedMsg:
		if msg.err != nil {
			return m, m.list.NewStatusMessage("editor: " + msg.err.Error())
		}
		return m, m.reload()
	case closedMsg:
		return m, tea.Quit
	case tea.KeyPressMsg:
		if m.quit != notQuitting {
			return m.updateQuit(msg)
		}
		if m.list.FilterState() != list.Filtering {
			switch {
			case key.Matches(msg, quitKey):
				if m.conn.Active() == 0 {
					return m, tea.Quit
				}
				m.quit = confirming
				return m, nil
			case key.Matches(msg, disconnKey):
				if it, ok := m.list.SelectedItem().(item); ok {
					m.conn.Disconnect(it.t.Alias)
				}
				return m, nil
			case key.Matches(msg, connectKey):
				return m, m.connect()
			case key.Matches(msg, editKey):
				return m, m.edit()
			case key.Matches(msg, reloadKey):
				return m, m.reload()
			}
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

// updateQuit handles keys while quitting. Ctrl+C still quits
// (main closes Connections after exit).
func (m Model) updateQuit(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.list.KeyMap.ForceQuit):
		return m, tea.Quit
	case m.quit != confirming:
	case key.Matches(msg, yesKey):
		m.quit = closing
		mgr := m.conn
		return m, func() tea.Msg { mgr.CloseAll(); return closedMsg{} }
	case key.Matches(msg, noKey):
		m.quit = notQuitting
	}
	return m, nil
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
	switch m.quit {
	case confirming:
		s = m.prompt(s, fmt.Sprintf("Close %d open Connection(s) and quit? (y/n)", m.conn.Active()))
	case closing:
		s = m.prompt(s, "Closing Connections…")
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}

// prompt replaces the last line of s with msg.
func (m Model) prompt(s, msg string) string {
	ls := strings.Split(s, "\n")
	ls[len(ls)-1] = promptStyle.Render(msg)
	return strings.Join(ls, "\n")
}
