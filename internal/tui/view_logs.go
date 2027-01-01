package tui

import (
	"fmt"
	"strings"
)

func (m Model) renderActionLogsModal() string {
	modalWidth := max(92, m.width-appPaddingX)
	logLineWidth := m.modalTextWidth(modalWidth)

	visible := m.actionLogsVisibleRows()
	filteredLines := m.filteredActionLogLines()
	start := m.logs.offset
	if start < 0 {
		start = 0
	}
	maxOffset := 0
	if len(filteredLines) > visible {
		maxOffset = len(filteredLines) - visible
	}
	if start > maxOffset {
		start = maxOffset
	}
	end := start + visible
	if end > len(filteredLines) {
		end = len(filteredLines)
	}
	if start > end {
		start = 0
	}

	lines := []string{
		highlightStyle.Render(m.actionLogsTitle()),
		"",
		truncateString(m.actionLogsSummary(), logLineWidth),
		"Filter: " + m.logs.input.View(),
		"",
	}
	if len(filteredLines) == 0 {
		if m.logs.live && m.action.run.active {
			lines = append(lines, mutedStyle.Render("(waiting for live logs...)"))
		} else {
			lines = append(lines, mutedStyle.Render("(no logs)"))
		}
	} else {
		for _, raw := range filteredLines[start:end] {
			lines = append(lines, m.renderLogLine(raw, logLineWidth))
		}
		lines = append(lines, "", hintStyle.Render(fmt.Sprintf("Log lines %d-%d/%d", start+1, end, len(filteredLines))))
	}
	autohint := ""
	if cands := m.actionLogsAutocompleteCandidates(); len(cands) > 0 {
		autohint = " | Tab autocomplete author"
	}
	followHint := ""
	if m.logs.live {
		if m.logs.follow {
			followHint = " | live autoscroll: on"
		} else {
			followHint = " | live autoscroll: off"
		}
	}
	lines = append(lines, "", mutedStyle.Render("↑/↓ scroll, PgUp/PgDn page, type filter"+autohint+followHint+", Esc close"))
	return m.renderModal(modalWidth, lines)
}

func (m Model) actionLogsTitle() string {
	if m.logs.live && m.action.run.active {
		return m.spinner.View() + " Action Logs (Live)"
	}
	return "Last Action Logs"
}

func (m Model) actionLogsSummary() string {
	if m.logs.live && m.action.run.active {
		return m.statusMsg
	}
	return m.logs.summary
}

func (m Model) renderLogLine(line string, maxWidth int) string {
	trimmed := truncateString(line, maxWidth)
	if strings.HasPrefix(trimmed, "[") {
		return renderLogHeader(trimmed)
	}
	switch {
	case strings.HasPrefix(trimmed, "  branch:"):
		return logBranchStyle.Render(trimmed)
	case strings.HasPrefix(trimmed, "  dirty:"):
		return warningStyle.Render(trimmed)
	case strings.HasPrefix(trimmed, "  warning:"):
		return errorStyle.Render(trimmed)
	case strings.HasPrefix(trimmed, "  commits:"):
		return successBoldStyle.Render(trimmed)
	case strings.HasPrefix(trimmed, "  +"), strings.HasPrefix(trimmed, "+"):
		return successStyle.Render(trimmed)
	case strings.HasPrefix(trimmed, "  -"), strings.HasPrefix(trimmed, "-"):
		return errorStyle.Render(trimmed)
	}
	return textStyle.Render(trimmed)
}

// renderLogHeader draws the "[repo] ..." line that starts a block.
func renderLogHeader(line string) string {
	_, result, ok := strings.Cut(line, "] ")
	switch {
	case !ok:
		return textStyle.Render(line)
	case result == "RUNNING", result == "SKIPPED":
		return warningBoldStyle.Render(line)
	case result == "OK":
		return successBoldStyle.Render(line)
	case result == "ERROR":
		return errorBoldStyle.Render(line)
	}
	return logRepoStyle.Render(line)
}
