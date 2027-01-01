package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

const actionModalWidth = 80

func (m Model) renderGitActionModal() string {
	content := []string{
		highlightStyle.Render("⚙ Actions"),
		"",
		m.gitActionTargetLine(),
	}
	if m.action.plan != nil {
		return m.renderModal(actionModalWidth, append(content, m.gitActionPlanLines()...))
	}
	content = append(content, "", "Action:", strings.Join(m.gitActionActionLines(), "\n"))
	content = m.appendGitActionBranchSection(content)
	if preview := m.gitActionPreview(); len(preview) > 0 && !m.action.run.active {
		content = append(content, "", hintStyle.Render("Runs: "+strings.Join(preview, "\n      ")))
	}

	if left := m.unpushedAfterPush(); left != "" {
		content = append(content, warningStyle.Render(truncateString(left, m.modalTextWidth(actionModalWidth))))
	}

	finished := m.gitActionFinished()
	content = m.appendGitActionProgressSection(content, finished)

	if m.action.err != "" {
		content = append(content, "", errorStyle.Render("❌ "+m.action.err))
	}
	content = append(content, "", mutedStyle.Render(m.gitActionFooterHint(finished)))
	return m.renderModal(actionModalWidth, content)
}

// gitActionTargetLine names the targets, so that it is clear what enter changes.
func (m Model) gitActionTargetLine() string {
	targets := m.action.targets.repos
	if len(targets) == 0 {
		return "Targets: none"
	}
	prefix := fmt.Sprintf("Targets (%d %s): ", len(targets), m.action.targets.source)
	width := m.modalTextWidth(actionModalWidth) - lipgloss.Width(prefix)
	names := repoLabels(targets)
	if all := strings.Join(names, ", "); lipgloss.Width(all) <= width {
		return prefix + highlightStyle.Render(all)
	}
	line := names[0]
	for i, name := range names[1:] {
		more := fmt.Sprintf(" +%d more", len(names)-i-1)
		if lipgloss.Width(line+", "+name+more) > width {
			line = truncateString(line, width-lipgloss.Width(more)) + more
			break
		}
		line += ", " + name
	}
	return prefix + highlightStyle.Render(truncateString(line, width))
}

// unpushedAfterPush says which branches of the targets a push doesn't include.
func (m Model) unpushedAfterPush() string {
	if m.action.kind != vcs.Push {
		return ""
	}
	var left []string
	repos := m.currentTargets()
	labels := repoLabels(repos)
	for i, repo := range repos {
		if branches := repo.Status.UnpushedBranches; len(branches) > 0 {
			left = append(left, labels[i]+" ("+strings.Join(branches, ", ")+")")
		}
	}
	if len(left) == 0 {
		return ""
	}
	return "Only checked-out branches are pushed. Not: " + strings.Join(left, ", ")
}

// repoLabels returns the names of repositories, with the parent directory if
// two of them have the same.
func repoLabels(repos []model.Repo) []string {
	count := map[string]int{}
	for _, repo := range repos {
		count[repo.Name]++
	}
	labels := make([]string, len(repos))
	for i, repo := range repos {
		labels[i] = repo.Name
		if count[repo.Name] > 1 {
			labels[i] = filepath.Base(filepath.Dir(repo.Path)) + "/" + repo.Name
		}
	}
	return labels
}

// gitActionPlanLines says which targets can't be used, before anything runs.
func (m Model) gitActionPlanLines() []string {
	var skipped []vcs.Step
	for _, step := range m.action.plan {
		if step.Skip != "" {
			skipped = append(skipped, step)
		}
	}
	rows, width := m.modalRows(8, 12), m.modalTextWidth(actionModalWidth)
	lines := []string{"", warningBoldStyle.Render(fmt.Sprintf("%s can't run in %d of %d repo(s):", m.action.kind, len(skipped), len(m.action.plan)))}
	for i, step := range skipped {
		if i == rows-1 && len(skipped) > rows {
			lines = append(lines, mutedStyle.Render(fmt.Sprintf("  and %d more", len(skipped)-i)))
			break
		}
		lines = append(lines, truncateString("  "+step.Repo.Name+mutedStyle.Render(": "+step.Skip), width))
	}
	hint := "Esc cancel, ↑/↓ choose another action"
	if rest := len(m.action.plan) - len(skipped); rest > 0 {
		hint = fmt.Sprintf("Enter run it in the other %d, ", rest) + hint
	}
	return append(lines, "", mutedStyle.Render(hint))
}

func (m Model) gitActionActionLines() []string {
	actions := gitActionMenu
	lines := make([]string, 0, len(actions))
	idleStyle := lipgloss.NewStyle()
	selectedStyle := highlightStyle
	if m.action.run.active {
		idleStyle = mutedStyle
		selectedStyle = highlightDimStyle
	}
	for i, item := range actions {
		line := fmt.Sprintf("[%d] %s", i+1, item.label)
		prefix := "  "
		if i == m.action.cursor {
			prefix = "➤ "
			line = selectedStyle.Render(line)
		} else {
			line = idleStyle.Render(line)
		}
		lines = append(lines, prefix+line)
	}
	return lines
}

func (m Model) appendGitActionBranchSection(content []string) []string {
	if !m.action.kind.NeedsBranch() {
		return content
	}
	content = append(content, "", "Branch: "+m.action.input.View())
	switch {
	case m.action.loadingBranches:
		content = append(content, hintStyle.Render("Loading common branches..."))
	case len(m.action.matches) > 0:
		suggestions := m.action.matches
		if len(suggestions) > 5 {
			suggestions = suggestions[:5]
		}
		content = append(content, hintStyle.Render("Suggestions: "+strings.Join(suggestions, ", ")))
	case len(m.action.branches) > 0:
		content = append(content, hintStyle.Render("No match for current input"))
	}
	return content
}

func (m Model) gitActionFinished() bool {
	return !m.action.run.active && m.action.run.total > 0 && m.action.run.done >= m.action.run.total
}

func (m Model) appendGitActionProgressSection(content []string, finished bool) []string {
	if !m.action.run.active && !finished {
		return content
	}
	current := m.action.run.done
	if current > m.action.run.total {
		current = m.action.run.total
	}
	label := "Running"
	if !m.action.run.active {
		label = "Last run"
	}
	summaryStyle := m.gitActionSummaryStyle(finished)
	statusLine := fmt.Sprintf("Progress: %d/%d   Success: %d   Failed: %d", current, m.action.run.total, m.action.run.succeeded, m.action.run.failed)
	if m.action.run.skipped > 0 {
		statusLine += fmt.Sprintf("   Skipped: %d", m.action.run.skipped)
	}
	content = append(content, "",
		fmt.Sprintf("%s: %s", label, m.action.run.repo),
		summaryStyle.Render(statusLine),
	)
	if m.action.run.active {
		content = append(content, fmt.Sprintf("%s Running action...", m.spinner.View()))
	}
	return content
}

func (m Model) gitActionSummaryStyle(finished bool) lipgloss.Style {
	if !finished {
		return mutedStyle
	}
	if m.action.run.failed > 0 {
		return errorBoldStyle
	}
	return successBoldStyle
}

func (m Model) gitActionFooterHint(finished bool) string {
	if m.action.planning {
		return "Checking the repositories..."
	}
	if finished {
		return "Completed. Enter run again, ↑/↓ choose action, Esc return, Ctrl+L view logs"
	}
	return "↑/↓ action, Tab autocomplete branch, Enter run, Esc cancel"
}
