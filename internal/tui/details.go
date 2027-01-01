package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

type detailsLoadedMsg struct {
	path string
	data vcs.Details
	err  error
}

func loadDetailsCmd(repo model.Repo) tea.Cmd {
	return func() tea.Msg {
		data, err := vcs.ReadDetails(repo)
		return detailsLoadedMsg{path: repo.Path, data: data, err: err}
	}
}

func (m Model) enterDetailsMode() (tea.Model, tea.Cmd) {
	repo := m.GetSelectedRepo()
	if repo == nil {
		m.statusMsg = "No repo selected"
		return m, nil
	}
	m.state = StateDetails
	m.details = detailsState{repo: *repo, loading: true}
	return m, loadDetailsCmd(*repo)
}

// reloadDetails updates the open details if their repository was refreshed.
func (m *Model) reloadDetails(refreshed []model.Repo) tea.Cmd {
	if m.state != StateDetails {
		return nil
	}
	for _, repo := range refreshed {
		if repo.Path == m.details.repo.Path {
			m.details.repo = repo
			return loadDetailsCmd(repo)
		}
	}
	return nil
}

func (m Model) handleDetailsMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	loaded, ok := msg.(detailsLoadedMsg)
	if !ok {
		return m, nil, false
	}
	if m.state == StateDetails && loaded.path == m.details.repo.Path {
		m.details.loading = false
		m.details.data, m.details.err = loaded.data, loaded.err
		m.scrollDetails(0)
	}
	return m, nil, true
}

func (m Model) handleDetailsMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "d", "q":
		m.state = m.homeState()
	case "enter":
		m.enterOpenRepoMode(m.details.repo)
	case "a":
		m.enterGitActionMode(actionTargets{[]model.Repo{m.details.repo}, "highlighted"})
	case "up", "k":
		m.scrollDetails(-1)
	case "down", "j":
		m.scrollDetails(1)
	case "pgup":
		m.scrollDetails(-m.detailsVisibleRows())
	case "pgdown":
		m.scrollDetails(m.detailsVisibleRows())
	}
	return m, nil
}

func (m *Model) scrollDetails(delta int) {
	last := max(0, len(m.detailLines())-m.detailsVisibleRows())
	m.details.offset = max(0, min(m.details.offset+delta, last))
}

func (m Model) detailsVisibleRows() int {
	return m.modalRows(4, 20)
}

func (m Model) detailsWidth() int {
	return max(78, min(110, m.width-appPaddingX))
}

// detailLines is everything below the title.
func (m Model) detailLines() []string {
	s := m.details.repo.Status
	var lines []string
	field := func(name, value string) {
		if value != "" {
			lines = append(lines, mutedStyle.Render(fmt.Sprintf("%-11s", name))+textStyle.Render(plain(value)))
		}
	}
	field("Path", m.details.repo.Path)
	field("Branch", s.Branch)
	field("Upstream", upstreamText(m.details.repo))
	field("Sync", syncText(s))
	field("Unpushed", strings.Join(s.UnpushedBranches, ", "))
	field("Merged?", strings.Join(s.StaleBranches, ", "))
	if s.Stashes > 0 {
		field("Stashes", fmt.Sprint(s.Stashes))
	}
	if s.Operation != "" {
		field("Unfinished", s.Operation)
	}
	if m.details.repo.VCS == model.Git {
		field("Last fetch", fetchedText(s.LastFetch))
	}
	if s.ScanError != "" {
		lines = append(lines, errorStyle.Render("✗ "+plain(s.ScanError)))
	}

	switch {
	case m.details.loading:
		return append(lines, "", mutedStyle.Render("Loading..."))
	case m.details.err != nil:
		return append(lines, "", errorStyle.Render("✗ "+plain(m.details.err.Error())))
	}
	lines = append(lines, "", labelStyle.Render(fmt.Sprintf("Changes (%d)", len(m.details.data.Files))))
	for _, file := range m.details.data.Files {
		lines = append(lines, "  "+warningStyle.Render(plain(file)))
	}
	lines = append(lines, "", labelStyle.Render("Recent commits"))
	for _, c := range m.details.data.Commits {
		lines = append(lines, "  "+logBranchStyle.Render(c.ID)+" "+
			mutedStyle.Render(fmt.Sprintf("%-8s", formatAge(c.Time, time.Now())))+" "+textStyle.Render(plain(c.Subject)))
	}
	return lines
}

// plain removes escape sequences and control characters, which file names and
// commit messages may contain.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, ansi.Strip(s))
}

func upstreamText(repo model.Repo) string {
	switch s := repo.Status; {
	case repo.VCS != model.Git:
		return ""
	case s.Upstream == "":
		return "none"
	case s.UpstreamGone:
		return s.Upstream + " (it does not exist)"
	default:
		return s.Upstream
	}
}

func syncText(s model.RepoStatus) string {
	if s.Ahead == 0 && s.Behind == 0 {
		return "nothing to push or pull"
	}
	return fmt.Sprintf("↑ %d to push  ↓ %d to pull", s.Ahead, s.Behind)
}

func fetchedText(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return formatAge(t, time.Now())
}

func (m Model) renderDetailsModal() string {
	width := m.detailsWidth()
	all := m.detailLines()
	start := min(m.details.offset, len(all))
	end := min(len(all), start+m.detailsVisibleRows())
	lines := []string{highlightStyle.Render(plain(m.details.repo.Name)) + hintStyle.Render(" ("+string(m.details.repo.VCS)+")"), ""}
	for _, line := range all[start:end] {
		lines = append(lines, truncateString(line, m.modalTextWidth(width)))
	}
	if len(all) > end-start {
		lines = append(lines, "", hintStyle.Render(fmt.Sprintf("Lines %d-%d/%d", start+1, end, len(all))))
	}
	return m.renderModal(width, lines)
}
