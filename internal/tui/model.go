package tui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/model"
)

// State represents the current UI state
type State int

const (
	StateLoading State = iota
	StateReady
	StateSearching
	StateBookmarks
	StateBookmarkSearch
	StateWorkspaceSwitch
	StateGitAction
	StateOpenRepo
	StateShortcuts
	StateCommandPalette
	StateActionLogs
)

// SortMode represents different sorting options
type SortMode int

const (
	SortByDirty SortMode = iota
	SortByName
	SortByBranch
	SortByLastCommit

	sortModeCount = iota
)

// FilterMode represents different filter options
type FilterMode int

const (
	FilterAll FilterMode = iota
	FilterDirty
	FilterClean
	FilterAttention
	FilterUnpushed

	filterModeCount = iota
)

// Model is the Bubbletea model for the TUI. The state of each screen has a
// type of its own in state.go.
type Model struct {
	initCmd   tea.Cmd
	cfg       *config.Config
	state     State
	statusMsg string
	width     int
	height    int
	table     table.Model
	spinner   spinner.Model

	repos         []model.Repo
	filteredRepos []model.Repo // After filter applied
	sortedRepos   []model.Repo // After sort applied
	sortMode      SortMode
	filterMode    FilterMode
	currentPage   int
	pageSize      int

	selectedRepoPaths map[string]bool

	search        searchState
	bookmarks     bookmarksState
	workspace     workspaceState
	palette       paletteState
	shortcutsList listCursor
	action        actionState
	logs          logsState
	open          openState
	scan          scanState
	watch         watchState
	nudge         nudgeState
}

// NewModel creates a new TUI model
func NewModel(cfg *config.Config) Model {
	m := Model{
		cfg:               cfg,
		state:             StateLoading,
		table:             table.New(table.WithFocused(true), table.WithHeight(12), table.WithStyles(tableStyles())),
		spinner:           spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(spinnerStyle)),
		sortMode:          SortByDirty,
		filterMode:        FilterAll,
		pageSize:          15,
		selectedRepoPaths: map[string]bool{},
		search:            searchState{input: newInput("Search repos...", 50, 30)},
		bookmarks: bookmarksState{
			input: newInput("Fuzzy search bookmarks...", 80, 42),
			paths: bookmarkLookup(cfg.Bookmarks),
		},
		workspace: workspaceState{input: newInput("~/projects or /path/to/dir", 200, 40)},
		palette:   paletteState{input: newInput("Search commands...", 80, 42)},
		action:    actionState{input: newInput("branch name (e.g. main or feature/my-work)", 100, 40)},
		logs:      logsState{input: newInput("Filter logs (Tab autocomplete authors)", 120, 58)},
		open:      openState{input: newInput("Search options or type :<command>...", 80, 42)},
	}
	m.initCmd = tea.Batch(m.spinner.Tick, m.startScan(true))
	return m
}

func newInput(placeholder string, limit, width int) textinput.Model {
	input := textinput.New()
	input.Placeholder = placeholder
	input.CharLimit = limit
	input.SetWidth(width)
	return input
}

// Init starts the first scan, which may be answered from the cache.
func (m Model) Init() tea.Cmd {
	return m.initCmd
}

// GetSelectedRepo returns the currently selected repo
func (m Model) GetSelectedRepo() *model.Repo {
	if len(m.sortedRepos) == 0 {
		return nil
	}

	// Get the cursor position within the current page
	cursor := m.table.Cursor()
	// Calculate the actual index in sortedRepos
	actualIndex := m.currentPage*m.pageSize + cursor

	if actualIndex >= 0 && actualIndex < len(m.sortedRepos) {
		return &m.sortedRepos[actualIndex]
	}
	return nil
}

// applyFilter filters repos based on current filter mode and search query
func (m *Model) applyFilter() {
	m.filteredRepos = make([]model.Repo, 0, len(m.repos))
	query := strings.ToLower(strings.TrimSpace(m.activeSearchQuery()))
	bookmarkOnly := m.bookmarks.open

	for _, r := range m.repos {
		if bookmarkOnly && !m.bookmarks.paths[r.Path] {
			continue
		}
		// Apply filter mode
		switch m.filterMode {
		case FilterDirty:
			if !r.Status.IsDirty {
				continue
			}
		case FilterClean:
			if !r.Status.IsClean() {
				continue
			}
		case FilterAttention:
			if !r.Status.NeedsAttention() {
				continue
			}
		case FilterUnpushed:
			if r.Status.Ahead == 0 {
				continue
			}
		}

		// Apply search query
		if query != "" {
			fields := []searchField{
				{value: strings.ToLower(r.Name), allowFuzzy: true},
				{value: strings.ToLower(r.Status.Branch), allowFuzzy: true},
				{value: string(r.VCS), allowFuzzy: false},
				{value: strings.ToLower(filepath.ToSlash(r.Path)), allowFuzzy: false},
			}

			// Space-separated terms must all match at least one field.
			if !matchesAllSearchTerms(query, fields) {
				continue
			}
		}

		m.filteredRepos = append(m.filteredRepos, r)
	}
}

type searchField struct {
	value      string
	allowFuzzy bool
}

func matchesAllSearchTerms(query string, fields []searchField) bool {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return false
	}
	// Keep multi-term queries strict to avoid broad matches on long paths.
	allowFuzzy := len(terms) == 1

	for _, term := range terms {
		matched := false
		for _, field := range fields {
			if searchTermMatchesField(term, field, allowFuzzy) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	return true
}

func searchTermMatchesField(term string, field searchField, allowFuzzy bool) bool {
	candidate := field.value
	if term == "" || candidate == "" {
		return false
	}
	if strings.Contains(candidate, term) {
		return true
	}
	if !allowFuzzy || !field.allowFuzzy {
		return false
	}
	return fuzzySubsequenceMatch(term, candidate)
}

// fuzzySubsequenceMatch checks whether all query chars appear in order.
func fuzzySubsequenceMatch(query, value string) bool {
	q := []rune(query)
	if len(q) == 0 {
		return true
	}

	idx := 0
	for _, ch := range value {
		if ch == q[idx] {
			idx++
			if idx == len(q) {
				return true
			}
		}
	}

	return false
}

// sortRepos sorts the filtered repos based on current sort mode
func (m *Model) sortRepos() {
	m.sortedRepos = make([]model.Repo, len(m.filteredRepos))
	copy(m.sortedRepos, m.filteredRepos)

	sort.SliceStable(m.sortedRepos, func(i, j int) bool {
		a, b := m.sortedRepos[i], m.sortedRepos[j]
		switch m.sortMode {
		case SortByDirty:
			if x, y := a.Status.Severity(), b.Status.Severity(); x != y {
				return x > y
			}
		case SortByBranch:
			if a.Status.Branch != b.Status.Branch {
				return a.Status.Branch < b.Status.Branch
			}
		case SortByLastCommit:
			if !a.Status.LastCommit.Equal(b.Status.LastCommit) {
				return a.Status.LastCommit.After(b.Status.LastCommit)
			}
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Path < b.Path
	})
}

// getTotalPages returns the total number of pages
func (m Model) getTotalPages() int {
	if len(m.sortedRepos) == 0 {
		return 1
	}
	return (len(m.sortedRepos) + m.pageSize - 1) / m.pageSize
}

// getCurrentPageRepos returns repos for the current page
func (m Model) getCurrentPageRepos() []model.Repo {
	if len(m.sortedRepos) == 0 {
		return []model.Repo{}
	}

	start := m.currentPage * m.pageSize
	end := start + m.pageSize

	if start >= len(m.sortedRepos) {
		start = 0
		end = m.pageSize
	}
	if end > len(m.sortedRepos) {
		end = len(m.sortedRepos)
	}

	return m.sortedRepos[start:end]
}

// resetPage resets pagination to first page
func (m *Model) resetPage() {
	m.currentPage = 0
}

// GetSortModeName returns the display name of current sort mode
func (m Model) GetSortModeName() string {
	switch m.sortMode {
	case SortByDirty:
		return "Most Urgent"
	case SortByName:
		return "Name"
	case SortByBranch:
		return "Branch"
	case SortByLastCommit:
		return "Recent"
	}
	return "Unknown"
}

// GetFilterModeName returns the display name of current filter mode
func (m Model) GetFilterModeName() string {
	switch m.filterMode {
	case FilterAll:
		return "All"
	case FilterDirty:
		return "Dirty Only"
	case FilterClean:
		return "Clean Only"
	case FilterAttention:
		return "Needs Attention"
	case FilterUnpushed:
		return "Unpushed"
	}
	return "All"
}

// truncateString shortens a string to a display width, with an ellipsis.
func truncateString(s string, width int) string {
	return ansi.Truncate(s, width, "…")
}

func (m *Model) syncSelectionsWithRepos() {
	known := map[string]bool{}
	for _, repo := range m.repos {
		known[repo.Path] = true
	}
	for path := range m.selectedRepoPaths {
		if !known[path] {
			delete(m.selectedRepoPaths, path)
		}
	}
}

func bookmarkLookup(paths []string) map[string]bool {
	result := make(map[string]bool, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		result[path] = true
	}
	return result
}

func (m Model) activeSearchQuery() string {
	if m.bookmarks.open {
		return m.bookmarks.query
	}
	return m.search.query
}

// homeState is the screen that modals return to.
func (m Model) homeState() State {
	if m.bookmarks.open {
		return StateBookmarks
	}
	return StateReady
}

func (m Model) bookmarksCount() int {
	return len(m.bookmarks.paths)
}

func (m *Model) syncConfigBookmarks() error {
	if m.cfg == nil {
		return nil
	}
	paths := make([]string, 0, len(m.bookmarks.paths))
	for path := range m.bookmarks.paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return m.cfg.SaveBookmarks(paths)
}

func (m *Model) toggleCurrentRepoBookmark() (bool, bool, error) {
	repo := m.GetSelectedRepo()
	if repo == nil {
		return false, false, nil
	}

	bookmarked := !m.bookmarks.paths[repo.Path]
	if bookmarked {
		m.bookmarks.paths[repo.Path] = true
	} else {
		delete(m.bookmarks.paths, repo.Path)
	}

	if err := m.syncConfigBookmarks(); err != nil {
		if bookmarked {
			delete(m.bookmarks.paths, repo.Path)
		} else {
			m.bookmarks.paths[repo.Path] = true
		}
		return false, false, err
	}
	return true, bookmarked, nil
}

func (m *Model) enterBookmarksMode() {
	m.bookmarks.open = true
	m.state = StateBookmarks
	m.resetPage()
	m.updateTable()
}

func (m *Model) exitBookmarksMode() {
	m.bookmarks.open = false
	m.state = StateReady
	m.bookmarks.input.Blur()
	m.refreshTable()
}

func (m *Model) toggleCurrentRepoSelection() bool {
	repo := m.GetSelectedRepo()
	if repo == nil {
		return false
	}
	if m.selectedRepoPaths[repo.Path] {
		delete(m.selectedRepoPaths, repo.Path)
	} else {
		m.selectedRepoPaths[repo.Path] = true
	}
	return true
}

func (m *Model) toggleSelectAllFiltered() (selected int, deselected bool) {
	if len(m.sortedRepos) == 0 {
		return 0, false
	}

	allSelected := true
	for _, repo := range m.sortedRepos {
		if !m.selectedRepoPaths[repo.Path] {
			allSelected = false
			break
		}
	}

	if allSelected {
		for _, repo := range m.sortedRepos {
			delete(m.selectedRepoPaths, repo.Path)
		}
		return len(m.sortedRepos), true
	}

	for _, repo := range m.sortedRepos {
		m.selectedRepoPaths[repo.Path] = true
	}
	return len(m.sortedRepos), false
}

func (m Model) selectedReposCount() int {
	return len(m.selectedRepoPaths)
}

func (m Model) targetReposForAction() ([]model.Repo, string) {
	if len(m.selectedRepoPaths) > 0 {
		targets := make([]model.Repo, 0, len(m.selectedRepoPaths))
		for _, repo := range m.sortedRepos {
			if m.selectedRepoPaths[repo.Path] {
				targets = append(targets, repo)
			}
		}
		// Include selected repos not currently visible due to filters/search.
		if len(targets) < len(m.selectedRepoPaths) {
			for _, repo := range m.repos {
				if m.selectedRepoPaths[repo.Path] {
					found := false
					for _, t := range targets {
						if t.Path == repo.Path {
							found = true
							break
						}
					}
					if !found {
						targets = append(targets, repo)
					}
				}
			}
		}
		return targets, "selected"
	}

	repo := m.GetSelectedRepo()
	if repo == nil {
		return nil, "highlighted"
	}
	return []model.Repo{*repo}, "highlighted"
}

func (m Model) currentWorkspacePath() string {
	if m.workspace.active != "" {
		return m.workspace.active
	}
	if len(m.cfg.Roots) > 0 && m.cfg.Roots[0] != "" {
		return m.cfg.Roots[0]
	}
	wd, err := os.Getwd()
	if err == nil {
		return wd
	}
	return ""
}
