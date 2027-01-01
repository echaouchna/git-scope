package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/echaouchna/git-scope/internal/app"
	"github.com/echaouchna/git-scope/internal/model"
)

// View renders the TUI
func (m Model) View() tea.View {
	v := tea.NewView(appStyle.Render(m.renderContent()))
	v.AltScreen = true
	v.ReportFocus = true
	v.WindowTitle = "git-scope"
	return v
}

// modalStyle is the box around modals, narrowed to fit the terminal.
func (m Model) modalStyle(width int) lipgloss.Style {
	if m.width > 0 {
		width = max(24, min(width, m.width-appPaddingX))
	}
	return lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(primaryColor).
		Padding(m.modalPadding(), 2).
		Width(width)
}

// compact reports whether the terminal is too short for roomy modals.
func (m Model) compact() bool {
	return m.height > 0 && m.height < 36
}

func (m Model) modalPadding() int {
	if m.compact() {
		return 0
	}
	return 1
}

// renderModal draws a modal with its key hints. Short terminals get neither
// the logo nor blank lines.
func (m Model) renderModal(width int, lines []string) string {
	if !m.compact() {
		box := m.modalStyle(width).Render(strings.Join(lines, "\n"))
		return compactLogo() + "\n\n" + box + "\n\n" + m.renderHelp()
	}
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if line != "" {
			kept = append(kept, line)
		}
	}
	return m.modalStyle(width).Render(strings.Join(kept, "\n")) + "\n" + m.renderHelp()
}

// modalTextWidth is the space for text inside modalStyle(width).
func (m Model) modalTextWidth(width int) int {
	return m.modalStyle(width).GetWidth() - 6
}

func (m Model) renderContent() string {
	var b strings.Builder

	switch m.state {
	case StateLoading:
		b.WriteString(m.renderLoading())
	case StateReady, StateSearching, StateBookmarks, StateBookmarkSearch:
		b.WriteString(m.dashboardHeader() + "\n" + m.table.View() + "\n" + m.dashboardFooter())
	case StateWorkspaceSwitch:
		b.WriteString(m.renderWorkspaceModal())
	case StateGitAction:
		b.WriteString(m.renderGitActionModal())
	case StateOpenRepo:
		b.WriteString(m.renderOpenRepoModal())
	case StateShortcuts:
		b.WriteString(m.renderShortcutsModal())
	case StateCommandPalette:
		b.WriteString(m.renderCommandPaletteModal())
	case StateActionLogs:
		b.WriteString(m.renderActionLogsModal())
	case StateDetails:
		b.WriteString(m.renderDetailsModal())
	}

	return b.String()
}

func (m Model) renderLoading() string {
	var b strings.Builder

	b.WriteString(compactLogo())
	b.WriteString("  ")
	b.WriteString(m.spinner.View())
	b.WriteString(" ")
	b.WriteString(loadingStyle.Render("Scanning repositories..."))
	b.WriteString("\n\n")

	b.WriteString(subtitleStyle.Render("Searching for git and jj repos in:"))
	b.WriteString("\n")

	// Show workspace path if switching, otherwise show config roots
	if m.workspace.active != "" {
		for _, root := range m.workspace.roots {
			b.WriteString(pathBulletStyle.Render("  → "))
			b.WriteString(pathStyle.Render(root))
			b.WriteString("\n")
		}
	} else {
		for _, root := range m.cfg.Roots {
			b.WriteString(pathBulletStyle.Render("  → "))
			b.WriteString(pathStyle.Render(root))
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")

	b.WriteString(helpStyle.Render("Press " + helpKeyStyle.Render("q") + " to quit"))

	return b.String()
}

// dashboardHeader is everything above the table.
func (m Model) dashboardHeader() string {
	title := highlightStyle.Render("git-scope") + versionStyle.Render(" v"+app.Version)
	if m.bookmarks.open {
		title += "  " + warningBoldStyle.Render("Bookmarks")
	}
	if m.workspace.group != "" {
		title += "  " + pathBadgeStyle.Render("group: "+m.workspace.group)
	}
	if m.pick.active {
		title += "  " + warningBoldStyle.Render("Pick a repository")
	}
	lines := []string{title, "", m.renderStats()}
	switch {
	case m.bookmarks.open:
		lines = append(lines, m.renderBookmarkSearchSection())
	case m.state == StateSearching:
		lines = append(lines, m.renderSearchBar())
	case m.search.query != "":
		lines = append(lines, m.renderSearchBadge())
	}
	return m.clip(append(lines, ""))
}

// dashboardFooter is everything below the table.
func (m Model) dashboardFooter() string {
	var lines []string
	if repo := m.GetSelectedRepo(); repo != nil {
		lines = append(lines, m.renderSelectedRepoPathBar(), m.renderRepoDetails(*repo))
	} else if m.state != StateLoading && len(m.repos) > 0 {
		lines = append(lines, hintStyle.Render("No repositories match. Press c to clear the search and filters."))
	}
	if m.statusMsg != "" {
		lines = append(lines, statusStyle.Render(truncateString("→ "+m.statusMsg, m.contentWidth())))
	}
	if m.nudge.visible {
		lines = append(lines, m.renderStarNudge())
	}
	return m.clip(append(lines, m.renderLegend(), m.renderHelp()))
}

// clip joins blocks and cuts off whatever is wider than the terminal.
func (m Model) clip(blocks []string) string {
	return lipgloss.NewStyle().MaxWidth(m.contentWidth()).Render(strings.Join(blocks, "\n"))
}

func (m Model) contentWidth() int {
	if m.width <= 0 {
		return 80
	}
	return max(20, m.width-appPaddingX)
}

// renderRepoDetails describes what the table has no room for.
func (m Model) renderRepoDetails(repo model.Repo) string {
	s := repo.Status
	if s.ScanError != "" {
		return errorStyle.Render(truncateString("✗ "+s.ScanError, m.contentWidth()))
	}
	parts := []string{string(repo.VCS)}
	add := func(ok bool, format string, args ...any) {
		if ok {
			parts = append(parts, fmt.Sprintf(format, args...))
		}
	}
	add(repo.Worktree, "linked worktree")
	add(s.ChangeID != "" && s.ChangeID != s.Branch, "change %s", s.ChangeID)
	add(s.Upstream != "" && !s.UpstreamGone, "tracks %s", s.Upstream)
	add(s.UpstreamGone, "upstream %s does not exist", s.Upstream)
	add(repo.VCS == model.Git && s.Upstream == "", "no upstream")
	add(s.Ahead > 0, "%d to push", s.Ahead)
	add(s.Behind > 0, "%d to pull", s.Behind)
	add(len(s.UnpushedBranches) > 0, "also to push: %s", strings.Join(s.UnpushedBranches, ", "))
	add(s.Operation == "divergent", "divergent change")
	add(s.Operation != "" && s.Operation != "divergent", "%s in progress", s.Operation)
	add(s.Conflicts > 0, "%d conflicted", s.Conflicts)
	add(s.Stashes > 0, "%d stashed", s.Stashes)
	add(!s.LastFetch.IsZero(), "fetched %s", formatAge(s.LastFetch, time.Now()))
	return legendStyle.Render(truncateString(strings.Join(parts, " · "), m.contentWidth()))
}

func (m Model) renderSearchBar() string {
	return searchBoxStyle.Render(labelStyle.Render("🔍 Search: ") + m.search.input.View())
}

func (m Model) renderSearchBadge() string {
	return accentBadgeStyle.Render("🔍 "+m.search.query) + mutedStyle.Render(" (press c to clear)")
}

func (m Model) renderBookmarkSearchSection() string {
	switch {
	case m.state == StateBookmarkSearch:
		return bookmarkBoxStyle.Render(warningBoldStyle.Render("★ Search bookmarks: ") + m.bookmarks.input.View())
	case m.bookmarks.query == "":
		return mutedStyle.Render(fmt.Sprintf("★ %d bookmarked repos  (press / to search)", len(m.sortedRepos)))
	default:
		return bookmarkBadgeStyle.Render("★ "+m.bookmarks.query) + mutedStyle.Render(" (press c to clear)")
	}
}

func (m Model) renderSelectedRepoPathBar() string {
	repo := m.GetSelectedRepo()
	if repo == nil {
		return ""
	}

	label := pathLabelStyle.Render("PATH")

	maxWidth := m.width - 14
	if maxWidth < 20 {
		maxWidth = 20
	}

	pathText := truncatePathFromStart(repo.Path, maxWidth)
	path := pathBadgeStyle.Render(pathText)

	return lipgloss.JoinHorizontal(lipgloss.Left, label, " ", path)
}

func truncatePathFromStart(s string, maxLen int) string {
	runes := []rune(s)
	if maxLen <= 4 || len(runes) <= maxLen {
		return s
	}

	keepRight := maxLen - 4
	if keepRight <= 0 {
		return ".../"
	}
	return ".../" + string(runes[len(runes)-keepRight:])
}

func (m Model) renderStats() string {
	total := len(m.repos)
	shown := len(m.sortedRepos)
	broken, dirty, clean, unpushed := 0, 0, 0, 0
	for _, r := range m.repos {
		switch severity := r.Status.Severity(); {
		case severity >= model.SeverityConflict:
			broken++
		case severity == model.SeverityDirty:
			dirty++
		default:
			clean++
		}
		if r.Status.HasUnpushed() {
			unpushed++
		}
	}

	stats := []string{}

	// Show count with filter info
	if shown == total {
		stats = append(stats, statsBadgeStyle.Render(fmt.Sprintf("📁 %d repos", total)))
	} else {
		stats = append(stats, statsBadgeStyle.Render(fmt.Sprintf("📁 %d/%d repos", shown, total)))
	}

	if broken > 0 {
		stats = append(stats, brokenBadgeStyle.Render(fmt.Sprintf("! %d blocked", broken)))
	}
	if dirty > 0 {
		stats = append(stats, dirtyBadgeStyle.Render(fmt.Sprintf("● %d dirty", dirty)))
	}
	if clean > 0 {
		stats = append(stats, cleanBadgeStyle.Render(fmt.Sprintf("○ %d clean", clean)))
	}
	if unpushed > 0 {
		stats = append(stats, unpushedBadgeStyle.Render(fmt.Sprintf("↑ %d unpushed", unpushed)))
	}
	if selected := m.selectedReposCount(); selected > 0 {
		stats = append(stats, selectedBadgeStyle.Render(fmt.Sprintf("☑ %d selected", selected)))
	}
	if bookmarks := m.bookmarksCount(); bookmarks > 0 {
		stats = append(stats, bookmarkBadgeStyle.Render(fmt.Sprintf("★ %d bookmarked", bookmarks)))
	}

	// Filter indicator with inline hint
	if m.filterMode != FilterAll {
		stats = append(stats, filterBadgeStyle.Render("⚡ "+m.GetFilterModeName())+hintStyle.Render(" (f)"))
	}

	// Sort indicator with inline hint
	stats = append(stats, accentBadgeStyle.Render("⇅ "+m.GetSortModeName())+hintStyle.Render(" (s)"))

	// Pagination indicator (only show if more than one page)
	totalPages := m.getTotalPages()
	if totalPages > 1 {
		stats = append(stats, pageBadgeStyle.Render(fmt.Sprintf("📄 %d/%d", m.currentPage+1, totalPages))+hintStyle.Render(" ([])"))
	}

	return lipgloss.JoinHorizontal(lipgloss.Center, stats...)
}

// renderLegend renders a compact single-line legend (Tuimorphic style)
func (m Model) renderLegend() string {
	return errorStyle.Render("!") + legendStyle.Render(" conflict  ") +
		dirtyDotStyle.Render("●") + legendStyle.Render(" dirty  ") +
		cleanDotStyle.Render("○") + legendStyle.Render(" clean  ↑ to push  ↓ to pull  ⇡ other branches to push")
}

// renderHelp renders a Tuimorphic keybindings bar with box-drawing separators
func (m Model) renderHelp() string {
	sep := keyBindingSepStyle.Render(" │ ")
	var items []string

	switch m.state {
	case StateSearching:
		// Search mode help
		items = []string{
			keyBinding("type", "search"),
			keyBinding("enter", "apply"),
			keyBinding("esc", "cancel"),
		}
	case StateBookmarkSearch:
		items = []string{
			keyBinding("type", "search"),
			keyBinding("enter", "apply"),
			keyBinding("esc", "cancel"),
		}
	case StateBookmarks:
		items = []string{
			keyBinding("↑↓", "nav"),
			keyBinding("b", "toggle bookmark"),
			keyBinding("/", "search"),
			keyBinding("enter", "open"),
			keyBinding("esc", "all repos"),
			keyBinding("q", "quit"),
		}
	case StateWorkspaceSwitch:
		// Workspace switch mode help
		items = []string{
			keyBinding("type", "path"),
			keyBinding("tab", "complete"),
			keyBinding("enter", "switch"),
			keyBinding("esc", "cancel"),
		}
	case StateGitAction:
		items = []string{
			keyBinding("↑↓", "action"),
			keyBinding("tab", "autocomplete"),
			keyBinding("enter", "run"),
			keyBinding("ctrl+l", "logs"),
			keyBinding("esc", "cancel"),
		}
	case StateShortcuts:
		items = []string{
			keyBinding("esc", "close"),
			keyBinding("?", "close"),
		}
	case StateCommandPalette:
		items = []string{
			keyBinding("type", "search"),
			keyBinding("↑↓", "choose"),
			keyBinding("enter", "run"),
			keyBinding("esc", "cancel"),
		}
	case StateActionLogs:
		items = []string{
			keyBinding("type", "filter"),
			keyBinding("↑↓", "scroll"),
			keyBinding("pgup/dn", "page"),
			keyBinding("tab", "autocomplete"),
			keyBinding("esc", "close"),
		}
	case StateDetails:
		items = []string{
			keyBinding("↑↓", "scroll"),
			keyBinding("enter", "open"),
			keyBinding("a", "actions"),
			keyBinding("esc", "back"),
		}
	case StateOpenRepo:
		items = []string{
			keyBinding("type", "search/cmd"),
			keyBinding("↑↓", "choose"),
			keyBinding("pgup/dn", "page"),
			keyBinding("enter", "confirm/run"),
			keyBinding("esc", "cancel"),
		}
	default:
		// Normal mode help - Tuimorphic style
		items = []string{
			keyBinding("↑↓", "nav"),
			keyBinding("space", "select"),
			keyBinding("b", "bookmark"),
			keyBinding("B", "bookmarks"),
			keyBinding("enter", "open"),
			keyBinding("d", "details"),
			keyBinding("a", "actions"),
			keyBinding("l", "logs"),
			keyBinding("/", "search"),
			keyBinding("?", "shortcuts"),
			keyBinding("ctrl+p", "commands"),
			keyBinding("q", "quit"),
		}
	}

	return keyBindingsBarStyle.Width(m.contentWidth()).Render(strings.Join(items, sep))
}

// keyBinding creates a styled key-action pair for the keybindings bar
func keyBinding(key, action string) string {
	return keyBindingKeyStyle.Render(key) + " " + action
}

// renderStarNudge renders the subtle star nudge message in the footer
func (m Model) renderStarNudge() string {
	return nudgeStyle.Render("✨ If git-scope helped you stay in flow, a GitHub star helps others discover it.") +
		highlightStyle.Render(" (S) Open GitHub")
}
