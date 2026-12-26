package selector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ErrCanceled is returned when the picker is left without a choice.
var ErrCanceled = errors.New("canceled")

// Update is one source's items arriving, or its failure. A failure with no
// items keeps the source's cached items rather than emptying its part.
type Update struct {
	Source string
	Items  []Item
	Err    error
}

// Options is what differs between the commands that open the picker.
type Options struct {
	// Action is what enter does, as shown in the key help.
	Action string
	// Multi lets tab mark several items.
	Multi bool
}

type sourceState int

const (
	loading sourceState = iota
	loaded
	failed
)

type model struct {
	opts     Options
	state    *State
	input    textinput.Model
	sources  map[string]sourceState
	height   int
	width    int
	chosen   []string
	canceled bool
}

var (
	faint    = lipgloss.NewStyle().Faint(true)
	bold     = lipgloss.NewStyle().Bold(true)
	marked   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	errStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

func (m *model) Init() tea.Cmd { return textinput.Blink }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(msg.Width-4, 10))
		return m, nil
	case Update:
		if msg.Err != nil {
			m.sources[msg.Source] = failed
		} else {
			m.sources[msg.Source] = loaded
		}
		if msg.Err == nil || len(msg.Items) > 0 {
			m.state.SetSource(msg.Source, msg.Items)
		}
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.canceled = true
			return m, tea.Quit
		case "enter":
			m.chosen = m.state.Chosen()
			if len(m.chosen) == 0 {
				return m, nil
			}
			return m, tea.Quit
		case "up", "ctrl+p":
			m.state.Move(-1)
			return m, nil
		case "down", "ctrl+n":
			m.state.Move(1)
			return m, nil
		case "tab":
			if m.opts.Multi {
				m.state.Toggle()
			}
			m.state.Move(1)
			return m, nil
		case "shift+tab":
			if m.opts.Multi {
				m.state.Toggle()
			}
			m.state.Move(-1)
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.state.SetQuery(m.input.Value())
	return m, cmd
}

func (m *model) View() tea.View {
	var b strings.Builder
	width := max(m.width, 20)
	b.WriteString(m.input.View())
	b.WriteString("\n")
	b.WriteString(faint.Render(ansi.Truncate(m.status(), width, "…")))
	b.WriteString("\n")

	// Two lines above, the preview and the key help below.
	rows := max(m.height-4, 1)
	matches := m.state.Matches()
	start := 0
	if c := m.state.Cursor(); c >= rows {
		start = c - rows + 1
	}
	for i := start; i < len(matches) && i < start+rows; i++ {
		it := matches[i]
		mark := "  "
		if m.state.IsSelected(it.Key) {
			mark = marked.Render("● ")
		}
		line := ansi.Truncate(it.Key, width-4, "…")
		if i == m.state.Cursor() {
			b.WriteString(bold.Render("> ") + mark + bold.Render(line))
		} else {
			b.WriteString("  " + mark + line)
		}
		b.WriteString("\n")
	}
	for i := len(matches) - start; i < rows; i++ {
		b.WriteString("\n")
	}
	if it, ok := m.state.Current(); ok {
		b.WriteString(faint.Render(ansi.Truncate(it.Detail, width, "…")))
	}
	b.WriteString("\n")
	help := "enter: " + m.opts.Action
	if m.opts.Multi {
		help += "  tab: mark"
	}
	b.WriteString(faint.Render(ansi.Truncate(help+"  esc: cancel", width, "…")))

	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

func (m *model) status() string {
	parts := []string{fmt.Sprintf("%d/%d", m.state.MatchCount(), m.state.Total())}
	if n := m.state.SelectedCount(); n > 0 {
		parts[0] += fmt.Sprintf(" (%d marked)", n)
	}
	for _, n := range slices.Sorted(maps.Keys(m.sources)) {
		switch m.sources[n] {
		case loading:
			parts = append(parts, n+": loading…")
		case failed:
			parts = append(parts, errStyle.Render(n+": failed (shown on exit)"))
		}
	}
	return strings.Join(parts, "  ")
}

// Run draws on tty, which is /dev/tty rather than stdout: stdout carries
// the chosen paths, so `dir=$(rpo get)` captures only those. initial is what
// is shown at once (from the cache); updates replace it source by source.
// Every source in pending is shown as loading until its update arrives.
func Run(ctx context.Context, in io.Reader, out io.Writer, opts Options, initial []Item, pending []string, updates <-chan Update) ([]string, error) {
	ti := textinput.New()
	ti.Prompt = "> "
	ti.Placeholder = "filter"
	ti.Focus()
	m := &model{opts: opts, state: NewState(), input: ti, sources: map[string]sourceState{}}
	bySource := map[string][]Item{}
	for _, it := range initial {
		bySource[it.Source] = append(bySource[it.Source], it)
	}
	for s, its := range bySource {
		m.state.SetSource(s, its)
	}
	for _, s := range pending {
		m.sources[s] = loading
	}

	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithContext(ctx))
	go func() {
		for u := range updates {
			p.Send(u)
		}
	}()
	if _, err := p.Run(); err != nil {
		return nil, err
	}
	// SIGTERM also ends the program without an error or a choice.
	if m.canceled || len(m.chosen) == 0 {
		return nil, ErrCanceled
	}
	return m.chosen, nil
}
