package tui

import (
	"fmt"
	"slices"
	"time"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
	"github.com/echaouchna/git-scope/internal/model"
)

const (
	appPaddingX = 4 // left and right padding of appStyle
	appPaddingY = 2 // top and bottom padding of appStyle
	cellPadding = 2 // left and right padding of a table cell
	headerLines = 2 // table header and its border

	// wideTable is the width from which changes get a column each.
	wideTable = 116
)

type column struct {
	title  string
	width  int
	weight int // share of the spare width
	// optional columns are dropped when space runs out, highest number first.
	optional int
	value    func(model.Repo) string
}

func (m Model) columns() []column {
	status := func(get func(model.RepoStatus) string) func(model.Repo) string {
		return func(r model.Repo) string { return get(r.Status) }
	}
	cols := []column{
		{title: "Sel", width: 3, value: m.selectionMark},
		{title: "Status", width: 10, value: status(statusLabel)},
		{title: "Repository", width: 12, weight: 4, value: m.repoLabel},
	}
	if m.hasJJRepos() {
		cols = append(cols, column{title: "VCS", width: 3, optional: 2, value: func(r model.Repo) string { return string(r.VCS) }})
	}
	cols = append(cols,
		column{title: "Branch", width: 8, weight: 3, value: status(func(s model.RepoStatus) string { return s.Branch })},
		column{title: "Sync", width: 7, value: status(func(s model.RepoStatus) string { return orDash(s.SyncLabel()) })},
	)
	if m.width >= wideTable {
		cols = append(cols,
			column{title: "Staged", width: 6, value: status(func(s model.RepoStatus) string { return formatNumber(s.Staged) })},
			column{title: "Modified", width: 8, value: status(func(s model.RepoStatus) string { return formatNumber(s.Unstaged) })},
			column{title: "Untracked", width: 9, value: status(func(s model.RepoStatus) string { return formatNumber(s.Untracked) })},
		)
	} else {
		cols = append(cols, column{title: "Changes", width: 9, weight: 1, optional: 1, value: status(func(s model.RepoStatus) string { return orDash(s.ChangesLabel()) })})
	}
	cols = append(cols, column{title: "Last Commit", width: 11, optional: 3, value: status(func(s model.RepoStatus) string { return formatAge(s.LastCommit, time.Now()) })})
	return fitColumns(cols, m.width-appPaddingX)
}

// fitColumns drops optional columns until the rest fits, then hands out the
// spare width by weight.
func fitColumns(cols []column, width int) []column {
	total := func() (sum, weights int) {
		for _, c := range cols {
			sum += c.width + cellPadding
			weights += c.weight
		}
		return sum, weights
	}
	for {
		sum, weights := total()
		if sum <= width {
			spare := width - sum
			for i := range cols {
				if cols[i].weight > 0 {
					share := spare * cols[i].weight / weights
					cols[i].width += share
					spare -= share
					weights -= cols[i].weight
				}
			}
			return cols
		}
		drop := -1
		for i, c := range cols {
			if c.optional > 0 && (drop < 0 || c.optional > cols[drop].optional) {
				drop = i
			}
		}
		if drop < 0 {
			return cols
		}
		cols = append(cols[:drop], cols[drop+1:]...)
	}
}

func (m Model) hasJJRepos() bool {
	for _, r := range m.repos {
		if r.VCS == model.JJ {
			return true
		}
	}
	return false
}

func (m Model) selectionMark(r model.Repo) string {
	if m.selectedRepoPaths[r.Path] {
		return "✓"
	}
	return " "
}

func (m Model) repoLabel(r model.Repo) string {
	name := r.Name
	if r.Worktree {
		name += " ⎇"
	}
	if m.bookmarkedPaths[r.Path] {
		name += " ★"
	}
	return name
}

func statusLabel(s model.RepoStatus) string {
	icon := "○"
	switch s.Severity() {
	case model.SeverityError:
		icon = "✗"
	case model.SeverityConflict:
		icon = "!"
	case model.SeverityDirty:
		icon = "●"
	}
	return icon + " " + s.StateLabel()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func formatNumber(n int) string {
	if n == 0 {
		return "—"
	}
	return fmt.Sprintf("%d", n)
}

// formatAge shows how long ago t was, or the month once that stops helping.
func formatAge(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	switch age := now.Sub(t); {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return fmt.Sprintf("%dm ago", int(age.Minutes()))
	case age < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(age.Hours()))
	case age < 60*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(age.Hours()/24))
	default:
		return t.Format("Jan 2006")
	}
}

// updateTable applies the filter, sort order and page to the table.
func (m *Model) updateTable() {
	m.applyFilter()
	m.sortRepos()
	m.currentPage = max(0, min(m.currentPage, m.getTotalPages()-1))
	m.renderRows()
}

func (m *Model) renderRows() {
	cols := m.columns()
	page := m.getCurrentPageRepos()
	rows := make([]table.Row, len(page))
	for i, repo := range page {
		rows[i] = make(table.Row, len(cols))
		for j, c := range cols {
			rows[i][j] = c.value(repo)
		}
	}
	tableCols := make([]table.Column, len(cols))
	for i, c := range cols {
		tableCols[i] = table.Column{Title: c.title, Width: c.width}
	}

	// Every setter draws the whole table, so only call those that matter.
	cursor := m.table.Cursor()
	width := max(1, m.width-appPaddingX)
	if width != m.table.Width() || !slices.Equal(tableCols, m.table.Columns()) {
		// The table panics if it holds rows with more cells than columns.
		m.table.SetRows(nil)
		m.table.SetWidth(width)
		m.table.SetColumns(tableCols)
	}
	m.table.SetRows(rows)
	if cursor = max(0, min(cursor, len(rows)-1)); cursor != m.table.Cursor() {
		m.table.SetCursor(cursor)
	}
}

// refreshTable is updateTable for changes the user didn't ask for: the same
// repository stays highlighted, wherever it moved.
func (m *Model) refreshTable() {
	path := ""
	if repo := m.GetSelectedRepo(); repo != nil {
		path = repo.Path
	}
	m.applyFilter()
	m.sortRepos()
	m.currentPage = max(0, min(m.currentPage, m.getTotalPages()-1))
	cursor := m.table.Cursor()
	if i := slices.IndexFunc(m.sortedRepos, func(r model.Repo) bool { return r.Path == path }); i >= 0 {
		m.currentPage, cursor = i/m.pageSize, i%m.pageSize
	}
	m.renderRows()
	if cursor != m.table.Cursor() {
		m.table.SetCursor(cursor)
	}
}

// syncLayout gives the table whatever height the rest of the screen leaves.
func (m *Model) syncLayout() {
	if m.height == 0 || (m.state != StateReady && m.state != StateSearching &&
		m.state != StateBookmarks && m.state != StateBookmarkSearch) {
		return
	}
	free := m.height - appPaddingY - lipgloss.Height(m.dashboardHeader()) - lipgloss.Height(m.dashboardFooter())
	pageSize := max(1, free-headerLines)
	if pageSize == m.pageSize && pageSize == m.table.Height() && m.table.Width() == max(1, m.width-appPaddingX) {
		return
	}
	// Find the highlighted repository before the page size changes its index.
	selected := m.currentPage*m.pageSize + m.table.Cursor()
	m.pageSize = pageSize
	m.table.SetHeight(pageSize + headerLines)
	m.currentPage = max(0, selected) / pageSize
	m.renderRows()
	m.table.SetCursor(max(0, selected) % pageSize)
}
