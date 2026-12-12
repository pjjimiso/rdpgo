// Package tui is the Bubble Tea UI.
package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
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
	rightStyle   = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true)
	detailsStyle = lipgloss.NewStyle().Padding(1, 2)
	labelStyle   = lipgloss.NewStyle().Faint(true)
	promptStyle  = lipgloss.NewStyle().Bold(true).PaddingLeft(2)
	logTitle     = lipgloss.NewStyle().Padding(0, 2).Faint(true)
	logTitleOn   = lipgloss.NewStyle().Padding(0, 2).Bold(true)
	logStyle     = lipgloss.NewStyle().PaddingLeft(2)
)

// details renders how t will connect and, if open, its Connection.
func details(t hosts.Target, info conn.Info, open bool, now time.Time) string {
	jump := "direct"
	if t.Tunneled() {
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
		{"Local port", "-"},
		{"Open for", "-"},
	}
	if info.Port > 0 {
		rows[5][1] = fmt.Sprint(info.Port)
	}
	if open {
		rows[6][1] = now.Sub(info.Since).Round(time.Second).String()
	}
	var b strings.Builder
	for i, r := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(labelStyle.Render(fmt.Sprintf("%-11s", r[0])) + r[1])
	}
	return b.String()
}

var (
	connectKey = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect"))
	editKey    = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit hosts"))
	reloadKey  = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload"))
	disconnKey = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "disconnect"))
	verboseKey = key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "verbose (re)connect"))
	tabKey     = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch pane"))
	quitKey    = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))
	forceKey   = key.NewBinding(key.WithKeys("ctrl+c"))
	yesKey     = key.NewBinding(key.WithKeys("y", "Y"))
	noKey      = key.NewBinding(key.WithKeys("n", "N", "esc"))
)

// focus is the pane that gets keys.
type focus int

const (
	focusList focus = iota
	focusLog
)

// closedMsg: CloseAll finished.
type closedMsg struct{}

// editedMsg: the editor exited.
type editedMsg struct{ err error }

// eventMsg carries a Connection manager event into Update.
type eventMsg struct{ ev conn.Event }

// tickMsg redraws the "Open for" time.
type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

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
	log           viewport.Model
	logAlias      string // Target whose log is shown
	focus         focus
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
	l.AdditionalShortHelpKeys = func() []key.Binding {
		return []key.Binding{connectKey, disconnKey, verboseKey, editKey, reloadKey, tabKey}
	}

	v := viewport.New()
	v.SoftWrap = true
	// Free d/u for list keys (d = disconnect).
	v.KeyMap.HalfPageDown = key.NewBinding(key.WithKeys("ctrl+d"))
	v.KeyMap.HalfPageUp = key.NewBinding(key.WithKeys("ctrl+u"))

	m := Model{list: l, log: v, conn: mgr, path: path}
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
		items[i] = item{t: t, state: m.conn.State(t.Alias), err: m.conn.Err(t.Alias)}
	}
	m.list.SetItems(items)
	m.syncLog()
}

// reload re-reads the hosts file.
func (m *Model) reload() tea.Cmd {
	targets, missing, err := hosts.Load(m.path)
	if err != nil {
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

func (m Model) Init() tea.Cmd { return tea.Batch(m.waitEvent(), tick()) }

// waitEvent blocks off the UI goroutine for the next manager event.
func (m Model) waitEvent() tea.Cmd {
	return func() tea.Msg { return eventMsg{<-m.conn.Events()} }
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width/2, msg.Height)
		m.log.SetWidth(msg.Width - msg.Width/2 - 1 - logStyle.GetHorizontalFrameSize()) // 1 = border
		detailsH := lipgloss.Height(detailsStyle.Render(details(hosts.Target{}, conn.Info{}, false, time.Time{})))
		m.log.SetHeight(max(msg.Height-detailsH-1, 1)) // 1 = title
		m.syncLog()
	case eventMsg:
		switch ev := msg.ev.(type) {
		case conn.StateEvent:
			m.applyState(ev)
		case conn.LogEvent:
			if ev.Alias == m.logAlias {
				m.syncLog()
			}
		}
		return m, m.waitEvent()
	case tickMsg:
		return m, tick()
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
			case key.Matches(msg, tabKey):
				if m.focus == focusList {
					m.focus = focusLog
				} else {
					m.focus = focusList
				}
				return m, nil
			case key.Matches(msg, forceKey):
				return m, tea.Quit // main closes Connections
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
				return m, m.connect(false)
			case key.Matches(msg, verboseKey):
				return m, m.connect(true)
			case key.Matches(msg, editKey):
				return m, m.edit()
			case key.Matches(msg, reloadKey):
				return m, m.reload()
			case m.focus == focusLog:
				var cmd tea.Cmd
				m.log, cmd = m.log.Update(msg)
				return m, cmd
			}
		}
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	m.syncLog() // highlight may have moved
	return m, cmd
}

// updateQuit handles keys while quitting. Ctrl+C still quits
// (main closes Connections after exit).
func (m Model) updateQuit(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, forceKey):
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

// syncLog shows the highlighted Target's log. It follows new lines
// unless the user scrolled up.
func (m *Model) syncLog() {
	alias := ""
	if it, ok := m.list.SelectedItem().(item); ok {
		alias = it.t.Alias
	}
	follow := alias != m.logAlias || m.log.AtBottom()
	m.logAlias = alias
	lines := m.conn.Log(alias)
	s := make([]string, len(lines))
	for i, l := range lines {
		s[i] = l.String()
	}
	m.log.SetContentLines(s)
	if follow {
		m.log.GotoBottom()
	}
}

// connect opens a Connection to the highlighted Target. verbose:
// ssh -v, reconnecting if open.
func (m *Model) connect(verbose bool) tea.Cmd {
	it, ok := m.list.SelectedItem().(item)
	if !ok {
		return nil
	}
	connect := m.conn.Connect
	if verbose {
		connect = m.conn.ConnectVerbose
	}
	if err := connect(it.t); err != nil {
		return m.list.NewStatusMessage(connectErrMsg(it.t.Alias, err))
	}
	return nil
}

// connectErrMsg is the status text for a Connect error.
func connectErrMsg(alias string, err error) string {
	switch {
	case errors.Is(err, conn.ErrAlreadyConnected):
		return alias + " is already connected"
	case errors.Is(err, conn.ErrClientOpen):
		return alias + ": Remote Desktop still open"
	}
	return err.Error()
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
		title := logTitle.Render("Log")
		if m.focus == focusLog {
			title = logTitleOn.Render("Log")
		}
		right := lipgloss.JoinVertical(lipgloss.Left,
			detailsStyle.Render(m.details(it.t)), title, logStyle.Render(m.log.View()))
		s = lipgloss.JoinHorizontal(lipgloss.Top, s,
			rightStyle.Width(m.width-m.list.Width()).Height(m.height).Render(right))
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

// details renders t with its live Connection info.
func (m Model) details(t hosts.Target) string {
	info, open := m.conn.Info(t.Alias)
	return details(t, info, open, time.Now())
}

// prompt replaces the last line of s with msg.
func (m Model) prompt(s, msg string) string {
	ls := strings.Split(s, "\n")
	ls[len(ls)-1] = promptStyle.Render(msg)
	return strings.Join(ls, "\n")
}
