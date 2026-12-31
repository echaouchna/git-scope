package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/standup"
)

type commandItem struct {
	label string
	key   string
}

func (m *Model) enterCommandPaletteMode() tea.Cmd {
	m.state = StateCommandPalette
	m.commandList = listCursor{}
	m.commandStandupAuthors = nil
	m.commandInput.SetValue("")
	focus := m.commandInput.Focus()
	if len(m.repos) == 0 {
		return focus
	}
	return tea.Batch(focus, loadStandupAuthorsCmd(cloneRepos(m.repos)))
}

func (m *Model) enterActionLogsMode() {
	live := m.state == StateGitAction && m.gitActionRunning
	m.actionLogsReturnState = m.state
	m.state = StateActionLogs
	m.actionLogsInput.SetValue("")
	m.actionLogsInput.Focus()
	m.actionLogsAutocomplete = 0
	m.actionLogsLastQuery = ""
	m.actionLogsLive = live
	m.actionLogsAutoFollow = live
	if live {
		m.setActionLogsOffsetToBottom()
		return
	}
	m.gitActionLogOffset = 0
}

func (m Model) commandPaletteItems() []commandItem {
	items := []commandItem{
		{label: "Rescan repositories", key: "rescan"},
		{label: "Open bookmarks", key: "bookmarks"},
		{label: "Toggle bookmark for selected repo", key: "toggle_bookmark"},
		{label: "Open Git/jj actions", key: "actions"},
		{label: "Fetch selected or highlighted repos", key: "run:fetch"},
		{label: "Pull --rebase selected or highlighted repos", key: "run:pull-rebase"},
		{label: "Show repos that need attention", key: "attention"},
		{label: "Search repositories", key: "search"},
		{label: "Toggle filter mode", key: "filter"},
		{label: "Cycle sort mode", key: "sort"},
		{label: "Clear search and filters", key: "clear"},
		{label: "Select/deselect all filtered", key: "select_all"},
		{label: "Open selected repo menu", key: "open_repo"},
		{label: "Switch workspace", key: "workspace"},
		{label: "Standup (24h, all branches)", key: "standup:24h"},
		{label: "Standup (3d, all branches)", key: "standup:3d"},
		{label: "Standup (7d, all branches)", key: "standup:7d"},
		{label: "Standup (24h, current branch)", key: "standup_current:24h"},
		{label: "Standup (3d, current branch)", key: "standup_current:3d"},
		{label: "Standup (7d, current branch)", key: "standup_current:7d"},
		{label: "Show shortcuts", key: "shortcuts"},
		{label: "Show last action logs", key: "action_logs"},
		{label: "Quit", key: "quit"},
	}
	for _, author := range m.commandStandupAuthors {
		items = append(items, commandItem{
			label: fmt.Sprintf("Standup (24h, all branches) by %s", author),
			key:   "standup_author:" + author,
		})
	}
	return items
}

func (m Model) filteredCommandItems() []commandItem {
	items := m.commandPaletteItems()
	query := strings.ToLower(strings.TrimSpace(m.commandInput.Value()))
	if query == "" {
		return items
	}
	result := make([]commandItem, 0, len(items))
	for _, item := range items {
		fields := []searchField{
			{value: strings.ToLower(item.label), allowFuzzy: true},
			{value: strings.ToLower(item.key), allowFuzzy: true},
		}
		if matchesAllSearchTerms(query, fields) {
			result = append(result, item)
		}
	}
	return result
}

func (m Model) handleShortcutsMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch key {
	case "esc", "?", "q":
		m.state = m.homeState()
		return m, nil
	case "k":
		key = "up"
	case "j":
		key = "down"
	}
	m.shortcutsList.handleKey(key, len(m.shortcutsEntries()), m.shortcutsVisibleRows())
	return m, nil
}

func (m Model) shortcutsVisibleRows() int {
	return m.modalRows(5, 10)
}

func (m Model) shortcutsEntries() []string {
	return []string{
		"Navigation: ↑/↓ or j/k move, across pages",
		"Navigation: [/] or PgUp/PgDn previous/next page",
		"Navigation: Enter open the repo with a tool or command",
		"Bookmarks: b toggle bookmark on current repo",
		"Bookmarks: B open bookmarks screen",
		"Selection: Space select/deselect current repo",
		"Selection: Ctrl+A select/deselect all filtered repos",
		"Actions: a open actions (pull, switch, branch, merge, fetch, push)",
		"Actions: l open last action logs (Ctrl+L while typing a branch)",
		"Search: / search by name, branch, path or VCS (git, jj)",
		"Search: c clear search/filters",
		"Refresh: r rescan repositories",
		"View: f cycle filter (dirty, clean, needs attention, unpushed)",
		"View: s cycle sort",
		"View: 1..4 sort by urgency, name, branch, last commit",
		"Workspace: w switch workspace",
		"Meta: Ctrl+P open command palette",
		"Meta: ? open shortcuts",
		"Meta: q quit",
		"Status: ✗ error  ! conflict or unfinished operation  ● dirty  ○ clean",
		"Sync: ↑ commits to push  ↓ commits to pull",
		"Changes: ! conflicts  + staged  ~ modified  ? untracked",
		"Repository: ★ bookmarked  ⎇ linked worktree or jj workspace",
	}
}

// runCommand performs a command from a key or the command palette.
func (m Model) runCommand(command string) (tea.Model, tea.Cmd) {
	switch command {
	case "quit":
		return m.quit()
	case "rescan":
		return m.rescan()
	case "search":
		return m.enterSearchMode()
	case "workspace":
		return m.enterWorkspaceMode()
	case "palette":
		return m, m.enterCommandPaletteMode()
	case "open_repo":
		if repo := m.GetSelectedRepo(); repo != nil {
			m.enterOpenRepoMode(*repo)
		}
	case "actions":
		m.enterGitActionMode()
	case "shortcuts":
		m.state = StateShortcuts
		m.shortcutsList = listCursor{}
	case "action_logs":
		if len(m.lastActionLogLines) == 0 {
			m.statusMsg = "No action logs yet"
			return m, nil
		}
		m.enterActionLogsMode()
	default:
		return m.runListCommand(command)
	}
	return m, nil
}

// runListCommand handles the commands that change what the table shows.
func (m Model) runListCommand(command string) (tea.Model, tea.Cmd) {
	switch command {
	case "bookmarks":
		m.enterBookmarksMode()
		m.statusMsg = ""
		if m.bookmarksCount() == 0 {
			m.statusMsg = "No bookmarks yet. Press b on a repo to add one."
		}
	case "toggle_bookmark":
		m.toggleBookmark()
	case "filter":
		m.setFilter((m.filterMode + 1) % filterModeCount)
	case "attention":
		m.setFilter(FilterAttention)
	case "sort":
		m.setSort((m.sortMode + 1) % sortModeCount)
	case "clear":
		m.clearFilters()
	case "select":
		if m.toggleCurrentRepoSelection() {
			m.renderRows()
			m.statusMsg = fmt.Sprintf("Selected repos: %d", m.selectedReposCount())
		}
	case "select_all":
		count, deselected := m.toggleSelectAllFiltered()
		m.renderRows()
		m.statusMsg = fmt.Sprintf("Selected %d repos", count)
		if deselected {
			m.statusMsg = fmt.Sprintf("Deselected %d repos", count)
		}
	default:
		return m.runParameterCommand(command)
	}
	return m, nil
}

// runParameterCommand handles "run:<action>", "standup:<period>",
// "standup_current:<period>" and "standup_author:<name>".
func (m Model) runParameterCommand(command string) (tea.Model, tea.Cmd) {
	kind, value, _ := strings.Cut(command, ":")
	opts := standup.Options{Since: value, AllBranches: true}
	switch kind {
	case "run":
		m.enterGitActionMode()
		for i, item := range gitActionMenu {
			if string(item.action) == value {
				m.gitActionCursor = i
				m.gitActionType = item.action
			}
		}
		return m.startGitActionRun()
	case "standup":
	case "standup_current":
		opts.AllBranches = false
	case "standup_author":
		opts = standup.Options{Since: "24h", AllBranches: true, Author: value}
	default:
		return m, nil
	}
	if len(m.repos) == 0 {
		m.statusMsg = "No repositories loaded"
		return m, nil
	}
	m.statusMsg = "Generating " + opts.Title() + "..."
	return m, runStandupReportCmd(cloneRepos(m.repos), opts)
}

func (m *Model) setFilter(mode FilterMode) {
	m.filterMode = mode
	m.resetPage()
	m.updateTable()
	m.table.SetCursor(0)
	m.statusMsg = "Filter: " + m.GetFilterModeName()
}

func (m Model) handleCommandPaletteMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	items := m.filteredCommandItems()
	key := msg.String()
	switch key {
	case "esc":
		m.state = m.homeState()
		m.commandInput.Blur()
		return m, nil
	case "enter":
		if m.commandList.index >= len(items) {
			return m, nil
		}
		m.state = m.homeState()
		m.commandInput.Blur()
		return m.runCommand(items[m.commandList.index].key)
	}
	if m.commandList.handleKey(key, len(items), m.commandPaletteVisibleRows()) {
		return m, nil
	}
	var cmd tea.Cmd
	m.commandInput, cmd = m.commandInput.Update(msg)
	m.inputChanged()
	return m, cmd
}

func (m Model) commandPaletteVisibleRows() int {
	return m.modalRows(7, 8)
}

func (m Model) handleActionLogsMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch key := msg.String(); key {
	case "esc":
		m.state = m.homeState()
		if m.actionLogsReturnState == StateGitAction {
			m.state = StateGitAction
		}
		m.actionLogsInput.Blur()
		m.actionLogsLive = false
		m.actionLogsAutoFollow = false
		return m, nil
	case "tab":
		m.autocompleteLogAuthor()
		return m, nil
	case "up", "down", "pgup", "pgdown":
		m.scrollActionLogs(key)
		return m, nil
	}
	var cmd tea.Cmd
	m.actionLogsInput, cmd = m.actionLogsInput.Update(msg)
	m.actionLogsFilterChanged()
	return m, cmd
}

func (m *Model) scrollActionLogs(key string) {
	visible := m.actionLogsVisibleRows()
	delta := map[string]int{"up": -1, "down": 1, "pgup": -visible, "pgdown": visible}[key]
	last := max(0, len(m.filteredActionLogLines())-visible)
	m.gitActionLogOffset = max(0, min(m.gitActionLogOffset+delta, last))
	if m.actionLogsLive {
		// Scrolling up stops following; reaching the end resumes it.
		m.actionLogsAutoFollow = delta > 0 && m.gitActionLogOffset == last
	}
}

// autocompleteLogAuthor cycles through the authors that match the filter.
func (m *Model) autocompleteLogAuthor() {
	previous := m.actionLogsInput.Value()
	m.actionLogsInput.SetValue(m.actionLogsLastQuery)
	candidates := m.actionLogsAutocompleteCandidates()
	if len(candidates) == 0 {
		m.actionLogsInput.SetValue(previous)
		return
	}
	query, next := m.actionLogsLastQuery, m.actionLogsAutocomplete%len(candidates)
	m.actionLogsInput.SetValue(candidates[next])
	m.actionLogsInput.CursorEnd()
	m.actionLogsFilterChanged()
	// Keep what was typed, so that the next Tab offers the next match for it.
	m.actionLogsLastQuery, m.actionLogsAutocomplete = query, next+1
}

func (m *Model) actionLogsFilterChanged() {
	m.actionLogsAutocomplete = 0
	m.actionLogsLastQuery = strings.ToLower(strings.TrimSpace(m.actionLogsInput.Value()))
	if m.actionLogsLive {
		m.actionLogsAutoFollow = true
		m.setActionLogsOffsetToBottom()
	} else {
		m.gitActionLogOffset = 0
	}
}

func (m Model) actionLogsVisibleRows() int {
	return m.modalRows(8, 12)
}

// filteredActionLogLines filters by block, which is a repository with its
// lines, so that matches keep their context.
func (m Model) filteredActionLogLines() []string {
	lines := m.actionLogSourceLines()
	query := strings.ToLower(strings.TrimSpace(m.actionLogsInput.Value()))
	if query == "" {
		return lines
	}
	var out []string
	for _, block := range logBlocks(lines) {
		if kept := filterLogBlock(block, query); len(kept) > 0 {
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, kept...)
		}
	}
	return out
}

// logBlocks splits lines at empty lines and before each "[repo]" header.
func logBlocks(lines []string) [][]string {
	var blocks [][]string
	fresh := true
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			fresh = true
			continue
		}
		if fresh || strings.HasPrefix(line, "[") {
			blocks = append(blocks, nil)
			fresh = false
		}
		last := len(blocks) - 1
		blocks[last] = append(blocks[last], line)
	}
	return blocks
}

// filterLogBlock keeps the header and the matching lines, or everything if the
// header itself matches.
func filterLogBlock(block []string, query string) []string {
	matches := func(line string) bool { return strings.Contains(strings.ToLower(line), query) }
	if matches(block[0]) {
		return block
	}
	kept := []string{block[0]}
	commits := ""
	for _, line := range block[1:] {
		if strings.TrimSpace(line) == "commits:" {
			commits = line
			continue
		}
		if !matches(line) {
			continue
		}
		if commits != "" {
			kept = append(kept, commits)
			commits = ""
		}
		kept = append(kept, line)
	}
	if len(kept) == 1 {
		return nil
	}
	return kept
}

func (m Model) actionLogsAutocompleteCandidates() []string {
	query := strings.ToLower(strings.TrimSpace(m.actionLogsInput.Value()))
	seen := map[string]struct{}{}
	candidates := make([]string, 0)

	for _, line := range m.actionLogSourceLines() {
		if strings.HasPrefix(line, "  + ") {
			trimmed := strings.TrimPrefix(line, "  + ")
			parts := strings.SplitN(trimmed, " | ", 2)
			if len(parts) > 0 {
				left := strings.TrimSpace(parts[0]) // "<hash> <author>"
				sp := strings.Index(left, " ")
				if sp >= 0 && sp+1 < len(left) {
					author := strings.TrimSpace(left[sp+1:])
					if author != "" {
						lower := strings.ToLower(author)
						if query == "" || strings.Contains(lower, query) {
							if _, ok := seen[author]; !ok {
								seen[author] = struct{}{}
								candidates = append(candidates, author)
							}
						}
					}
				}
			}
		}
	}
	return candidates
}

func (m Model) actionLogSourceLines() []string {
	if m.actionLogsLive && m.gitActionRunning {
		return m.gitActionLogLines
	}
	return m.lastActionLogLines
}

func (m *Model) setActionLogsOffsetToBottom() {
	lines := m.filteredActionLogLines()
	visible := m.actionLogsVisibleRows()
	maxOffset := 0
	if len(lines) > visible {
		maxOffset = len(lines) - visible
	}
	m.gitActionLogOffset = maxOffset
}
