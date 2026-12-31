package tui

import (
	"fmt"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/browser"
	"github.com/echaouchna/git-scope/internal/nudge"
	"github.com/echaouchna/git-scope/internal/workspace"
)

// editorClosedMsg is sent when a program started from the dashboard exits.
type editorClosedMsg struct {
	err error
}

type browserOpenResultMsg struct {
	err error
}

// Update handles messages and updates the model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.handleMsg(msg)
	updated, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	updated.syncLayout()
	return updated, cmd
}

func (m Model) handleMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		return m.handleKey(key)
	}
	for _, handle := range []func(tea.Msg) (Model, tea.Cmd, bool){
		m.handleTerminalMsgs,
		m.handleScanMsgs,
		m.handleWatchMsgs,
		m.handlePanelDataMsgs,
		m.handleGitActionProgressMsgs,
	} {
		if updated, cmd, handled := handle(msg); handled {
			return updated, cmd
		}
	}
	// Whatever is left, such as cursor blinking, belongs to the focused input.
	if input := m.focusedInput(); input != nil {
		var cmd tea.Cmd
		*input, cmd = input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) handleTerminalMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil, true
	case spinner.TickMsg:
		liveActionLogs := m.state == StateActionLogs && m.actionLogsLive
		if m.state != StateLoading && (!m.gitActionRunning || (m.state != StateGitAction && !liveActionLogs)) {
			return m, nil, true
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd, true
	case tea.PasteMsg:
		if input := m.focusedInput(); input != nil {
			var cmd tea.Cmd
			*input, cmd = input.Update(msg)
			m.inputChanged()
			return m, cmd, true
		}
		return m, nil, true
	default:
		return m, nil, false
	}
}

// focusedInput returns the text field of the current screen, if it has one.
func (m *Model) focusedInput() *textinput.Model {
	switch m.state {
	case StateSearching:
		return &m.textInput
	case StateBookmarkSearch:
		return &m.bookmarkInput
	case StateWorkspaceSwitch:
		return &m.workspaceInput
	case StateOpenRepo:
		return &m.openRepoInput
	case StateCommandPalette:
		return &m.commandInput
	case StateActionLogs:
		return &m.actionLogsInput
	case StateGitAction:
		if m.gitActionType.NeedsBranch() && !m.gitActionRunning {
			return &m.gitActionInput
		}
	}
	return nil
}

// inputChanged updates whatever depends on the focused text field.
func (m *Model) inputChanged() {
	switch m.state {
	case StateSearching:
		m.searchQuery = m.textInput.Value()
		m.resetPage()
		m.updateTable()
	case StateBookmarkSearch:
		m.bookmarkQuery = m.bookmarkInput.Value()
		m.resetPage()
		m.updateTable()
	case StateWorkspaceSwitch:
		m.workspaceError = ""
	case StateOpenRepo:
		m.openRepoList = listCursor{}
	case StateCommandPalette:
		m.commandList = listCursor{}
	case StateActionLogs:
		m.actionLogsFilterChanged()
	case StateGitAction:
		m.refreshBranchMatches()
	}
}

func (m Model) handleScanMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	done, ok := msg.(scanCompleteMsg)
	if !ok {
		return m, nil, false
	}
	if done.seq != m.scanSeq {
		return m, nil, true
	}
	loading := m.state == StateLoading
	m.repos = done.repos
	m.syncSelectionsWithRepos()
	if loading {
		m.state = m.homeState()
		m.resetPage()
		m.updateTable()
	} else {
		m.refreshTable()
	}

	if done.fromCache {
		// Show the last known state at once, then replace it with a fresh scan.
		m.scanAnnounce = true
		m.statusMsg = fmt.Sprintf("Loaded %d repos from cache, refreshing...", len(done.repos))
		return m, m.startScan(false), true
	}
	if loading || m.scanAnnounce {
		m.announceScan()
	}
	m.scanAnnounce = false
	if done.warning != "" {
		m.statusMsg = "⚠ " + done.warning
		logNonFatal("scan", done.warning)
	}
	return m, m.startWatching(), true
}

func (m *Model) announceScan() {
	switched := m.switchingWorkspace
	m.switchingWorkspace = false
	switch {
	case len(m.repos) == 0 && m.activeWorkspace != "":
		m.statusMsg = "No repositories found in " + m.activeWorkspace
	case len(m.repos) == 0:
		m.statusMsg = "No repositories found. Press w to open another directory, or run 'git-scope init'."
	case switched:
		m.statusMsg = fmt.Sprintf("✓ Switched to %s (%d repos)", m.activeWorkspace, len(m.repos))
		if nudge.ShouldShowNudge() && !m.nudgeShownThisSession {
			m.showStarNudge = true
			m.nudgeShownThisSession = true
			nudge.MarkShown()
		}
	default:
		m.statusMsg = fmt.Sprintf("✓ Found %d repos", len(m.repos))
	}
}

func (m Model) handlePanelDataMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case editorClosedMsg:
		m.statusMsg = ""
		if msg.err != nil {
			m.statusMsg = "⚠ command failed: " + msg.err.Error()
		}
		return m, m.startScan(false), true
	case browserOpenResultMsg:
		if msg.err != nil {
			m.statusMsg = "⚠ failed to open browser: " + msg.err.Error()
		}
		return m, nil, true
	case standupAuthorsLoadedMsg:
		if msg.err != nil {
			logNonFatal("standup-authors", msg.err.Error())
		}
		m.commandStandupAuthors = msg.authors
		return m, nil, true
	case standupReportMsg:
		m.lastActionSummary = msg.summary
		m.lastActionLogLines = msg.lines
		m.statusMsg = "✓ " + msg.summary
		// Don't take over the screen if the user has moved on.
		if m.state == m.homeState() {
			m.enterActionLogsMode()
		}
		return m, nil, true
	case commonBranchesLoadedMsg:
		if msg.action != m.gitActionType || m.state != StateGitAction {
			return m, nil, true
		}
		m.gitActionLoadingBranch = false
		if msg.err != nil {
			m.gitActionError = msg.err.Error()
			return m, nil, true
		}
		m.gitActionBranchOptions = msg.branches
		m.refreshBranchMatches()
		return m, nil, true
	default:
		return m, nil, false
	}
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	m.stopWatching()
	return m, tea.Quit
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.quit()
	}
	switch m.state {
	case StateLoading:
		if msg.String() == "q" {
			return m.quit()
		}
		return m, nil
	case StateSearching, StateBookmarkSearch:
		return m.handleSearchMode(msg)
	case StateWorkspaceSwitch:
		return m.handleWorkspaceSwitchMode(msg)
	case StateGitAction:
		return m.handleGitActionMode(msg)
	case StateOpenRepo:
		return m.handleOpenRepoMode(msg)
	case StateShortcuts:
		return m.handleShortcutsMode(msg)
	case StateCommandPalette:
		return m.handleCommandPaletteMode(msg)
	case StateActionLogs:
		return m.handleActionLogsMode(msg)
	default:
		return m.handleHomeKey(msg)
	}
}

// homeCommands maps keys on the main and bookmarks screens to commands, which
// the command palette offers too.
var homeCommands = map[string]string{
	"enter": "open_repo", "space": "select", "ctrl+a": "select_all",
	"r": "rescan", "f": "filter", "s": "sort", "c": "clear",
	"b": "toggle_bookmark", "B": "bookmarks",
	"a": "actions", "l": "action_logs", "w": "workspace",
	"/": "search", "?": "shortcuts", "ctrl+p": "palette", "q": "quit",
}

func (m Model) handleHomeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.showStarNudge {
		m.showStarNudge = false
		if key == "S" {
			nudge.MarkCompleted()
			m.statusMsg = "⭐ Opening GitHub..."
			return m, openBrowserCmd(nudge.GitHubRepoURL)
		}
		nudge.MarkDismissed()
	}
	if m.inBookmarks && (key == "esc" || key == "B") {
		m.exitBookmarksMode()
		m.statusMsg = "Back to all repositories"
		return m, nil
	}
	if command, ok := homeCommands[key]; ok {
		return m.runCommand(command)
	}
	switch key {
	case "1", "2", "3", "4":
		m.setSort(SortMode(key[0] - '1'))
		return m, nil
	case "[", "pgup":
		m.turnPage(-1, 0)
		return m, nil
	case "]", "pgdown":
		m.turnPage(1, 0)
		return m, nil
	case "down", "j":
		// Past the last row, continue on the next page.
		if m.table.Cursor() >= len(m.table.Rows())-1 {
			m.turnPage(1, 0)
			return m, nil
		}
	case "up", "k":
		if m.table.Cursor() <= 0 {
			m.turnPage(-1, m.pageSize-1)
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

// turnPage moves by delta pages, if there is one, and to the given row.
func (m *Model) turnPage(delta, row int) {
	page := m.currentPage + delta
	if page < 0 || page >= m.getTotalPages() {
		return
	}
	m.currentPage = page
	m.renderRows()
	m.table.SetCursor(row)
}

func (m *Model) setSort(mode SortMode) {
	m.sortMode = mode
	m.resetPage()
	m.updateTable()
	m.table.SetCursor(0)
	m.statusMsg = "Sorted by: " + m.GetSortModeName()
}

func (m *Model) clearFilters() {
	m.searchQuery = ""
	m.textInput.SetValue("")
	m.bookmarkQuery = ""
	m.bookmarkInput.SetValue("")
	m.filterMode = FilterAll
	m.refreshTable()
	m.statusMsg = "Filters cleared"
}

func (m *Model) toggleBookmark() {
	changed, bookmarked, err := m.toggleCurrentRepoBookmark()
	switch {
	case err != nil:
		m.statusMsg = "⚠ failed to save bookmarks: " + err.Error()
		return
	case !changed:
		m.statusMsg = "No repo selected"
		return
	case bookmarked:
		m.statusMsg = "Bookmarked repo"
	default:
		m.statusMsg = "Removed bookmark"
	}
	m.refreshTable()
}

// handleSearchMode filters as you type, in all repositories or in bookmarks.
func (m Model) handleSearchMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	input := m.focusedInput()
	switch msg.String() {
	case "esc":
		// Go back to the search that was active before.
		input.SetValue(m.previousQuery)
		m.inputChanged()
		input.Blur()
		m.state = m.homeState()
		return m, nil
	case "enter":
		input.Blur()
		m.state = m.homeState()
		m.statusMsg = "Search cleared"
		if query := m.activeSearchQuery(); query != "" {
			m.statusMsg = fmt.Sprintf("%d repos match %q", len(m.sortedRepos), query)
		}
		return m, nil
	}
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	m.inputChanged()
	return m, cmd
}

func (m Model) enterSearchMode() (tea.Model, tea.Cmd) {
	m.previousQuery = m.activeSearchQuery()
	m.state = StateSearching
	if m.inBookmarks {
		m.state = StateBookmarkSearch
	}
	input := m.focusedInput()
	input.SetValue(m.previousQuery)
	input.CursorEnd()
	return m, input.Focus()
}

func (m Model) enterWorkspaceMode() (tea.Model, tea.Cmd) {
	m.state = StateWorkspaceSwitch
	m.workspaceInput.SetValue(m.currentWorkspacePath())
	m.workspaceInput.CursorEnd()
	m.workspaceError = ""
	return m, m.workspaceInput.Focus()
}

func (m Model) handleWorkspaceSwitchMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.state = m.homeState()
		m.workspaceInput.Blur()
		return m, nil
	case "enter":
		path, err := workspace.NormalizeWorkspacePath(m.workspaceInput.Value())
		if err != nil {
			m.workspaceError = err.Error()
			return m, nil
		}
		m.workspaceInput.Blur()
		m.activeWorkspace = path
		m.switchingWorkspace = true
		return m.rescan()
	case "tab":
		m.workspaceInput.SetValue(workspace.CompleteDirectoryPath(m.workspaceInput.Value()))
		m.workspaceInput.CursorEnd()
		return m, nil
	}
	var cmd tea.Cmd
	m.workspaceInput, cmd = m.workspaceInput.Update(msg)
	m.inputChanged()
	return m, cmd
}

// rescan shows the loading screen and scans the current workspace.
func (m Model) rescan() (tea.Model, tea.Cmd) {
	m.stopWatching()
	m.state = StateLoading
	return m, tea.Batch(m.startScan(false), m.spinner.Tick)
}

func openBrowserCmd(url string) tea.Cmd {
	return func() tea.Msg {
		return browserOpenResultMsg{err: browser.Open(url)}
	}
}
