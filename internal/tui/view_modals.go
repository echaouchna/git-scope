package tui

import (
	"fmt"
	"strings"

	"github.com/echaouchna/git-scope/internal/workspace"
)

func (m Model) renderOpenRepoModal() string {
	options := m.filteredOpenRepoOptions()
	visibleRows := m.openRepoVisibleRows()
	start, end := m.open.list.window(len(options), visibleRows)

	listLines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		line := options[i].label
		if options[i].helper != "" {
			line += mutedStyle.Render("  - " + options[i].helper)
		}
		prefix := "  "
		if i == m.open.list.index {
			prefix = "➤ "
			line = highlightStyle.Render(line)
		}
		listLines = append(listLines, prefix+line)
	}
	if len(listLines) == 0 {
		listLines = append(listLines, mutedStyle.Render("No matching options"))
	}

	content := []string{
		highlightStyle.Render("Open Project"),
		"",
		"Repository: " + m.open.repo.Name + hintStyle.Render(" ("+string(m.open.repo.VCS)+")"),
		"Path: " + truncatePathFromStart(m.open.repo.Path, m.modalTextWidth(72)-6),
		"",
		"Open: " + m.open.input.View(),
		"",
		strings.Join(listLines, "\n"),
		"",
		mutedStyle.Render("Use ':<command>' (example: ':fish'). Aliases are suggested with short helpers."),
		mutedStyle.Render(fmt.Sprintf("Item %d/%d • Enter confirm • Esc cancel", m.open.list.index+1, max(1, len(options)))),
	}
	return m.renderModal(72, content)
}

func (m Model) renderShortcutsModal() string {
	items := m.shortcutsEntries()
	start, end := m.shortcutsList.window(len(items), m.shortcutsVisibleRows())

	listLines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		line := items[i]
		prefix := "  "
		if i == m.shortcutsList.index {
			prefix = "➤ "
			line = highlightStyle.Render(line)
		}
		listLines = append(listLines, prefix+line)
	}

	lines := []string{
		highlightStyle.Render("Keyboard Shortcuts"),
		"",
		strings.Join(listLines, "\n"),
		"",
		mutedStyle.Render(fmt.Sprintf("Item %d/%d • ↑/↓ scroll • Esc/? close", m.shortcutsList.index+1, len(items))),
	}

	return m.renderModal(78, lines)
}

func (m Model) renderCommandPaletteModal() string {
	modalWidth := max(78, m.width-appPaddingX)
	items := m.filteredCommandItems()
	start, end := m.palette.list.window(len(items), m.commandPaletteVisibleRows())
	lines := []string{
		highlightStyle.Render("Command Palette"),
		"",
		"Command: " + m.palette.input.View(),
		"",
	}

	if len(items) == 0 {
		lines = append(lines, mutedStyle.Render("No matching commands"))
	} else {
		for i := start; i < end; i++ {
			line := items[i].label
			prefix := "  "
			if i == m.palette.list.index {
				prefix = "➤ "
				line = highlightStyle.Render(line)
			}
			lines = append(lines, prefix+line)
		}
		lines = append(lines, "", mutedStyle.Render(fmt.Sprintf("Item %d/%d • ↑/↓ scroll • PgUp/PgDn page", m.palette.list.index+1, len(items))))
	}

	lines = append(lines, "", mutedStyle.Render("Type to search, Enter run, Esc cancel"))
	return m.renderModal(modalWidth, lines)
}

// renderWorkspaceModal renders the workspace switch modal
func (m Model) renderWorkspaceModal() string {
	// Modal title
	title := highlightStyle.Render("📁 Switch Workspace")

	// Path input
	label := labelStyle.Render("Path: ")

	// Error message if any
	errorLine := ""
	if m.workspace.err != "" {
		errorLine = "\n" + errorStyle.Render("❌ "+m.workspace.err)
	}

	// Autocomplete hint (what Tab will apply)
	autocompleteLine := ""
	currentPath := m.workspace.input.Value()
	if currentPath != "" {
		completedPath := workspace.CompleteDirectoryPath(currentPath)
		if completedPath != currentPath {
			autocompleteLine = "\n" + mutedStyle.Render("↳ autocomplete: "+completedPath)
		}
	}

	// Footer hints
	footer := mutedStyle.Render("\n\nTab = complete   Enter = scan   Esc = cancel")

	modalContent := title + "\n\n" + label + m.workspace.input.View() + autocompleteLine + errorLine + footer
	return m.renderModal(52, strings.Split(modalContent, "\n"))
}
