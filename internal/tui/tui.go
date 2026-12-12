// Package tui is the Bubble Tea UI.
package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pjjimiso/rdpgo/internal/hosts"
)

// item adapts a Target to list.DefaultItem.
type item struct{ t hosts.Target }

func (i item) Title() string       { return i.t.Alias }
func (i item) Description() string { return i.t.Address }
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

// Model is the root TUI model.
type Model struct {
	list          list.Model
	hint          string // shown when the hosts file is missing
	width, height int
}

// New builds the TUI. If missingPath is set, the list is empty
// and a hint names the hosts file to create.
func New(targets []hosts.Target, missingPath string) Model {
	items := make([]list.Item, len(targets))
	for i, t := range targets {
		items[i] = item{t}
	}
	l := list.New(items, list.NewDefaultDelegate(), 0, 0)
	l.Title = "rdpgo"
	l.SetStatusBarItemName("target", "targets")
	// Default Quit is q+esc; esc must only leave the filter.
	l.KeyMap.Quit = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))

	m := Model{list: l}
	if missingPath != "" {
		m.hint = "No hosts file. Create " + missingPath
	}
	return m
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = msg.Width, msg.Height
		m.list.SetSize(msg.Width/2, msg.Height)
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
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
