package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/cache"
	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/standup"
	"github.com/echaouchna/git-scope/internal/vcs"
)

// Run starts the dashboard.
func Run(cfg *config.Config) error {
	_, err := tea.NewProgram(NewModel(cfg)).Run()
	return err
}

// scanCompleteMsg carries the result of the scan with the same seq.
type scanCompleteMsg struct {
	seq       int
	repos     []model.Repo
	fromCache bool
	warning   string
}

type standupReportMsg struct {
	summary string
	lines   []string
}

type standupAuthorsLoadedMsg struct {
	authors []string
	err     error
}

// startScan scans the current roots. Results of earlier scans are dropped.
func (m *Model) startScan(useCache bool) tea.Cmd {
	m.scan.seq++
	seq, opts := m.scan.seq, m.scanOptions()
	// A workspace opened with "w" is temporary, so it doesn't replace the cache.
	var store *cache.Store
	if dir, err := paths.CacheDir(); err == nil && m.workspace.active == "" {
		store = cache.NewStore(filepath.Join(dir, "repos.json"))
	}
	return func() tea.Msg {
		if useCache && store != nil {
			if repos, err := store.Load(opts); err == nil && len(repos) > 0 {
				for _, repo := range repos {
					vcs.RememberCommitTime(repo.Status.Commit, repo.Status.LastCommit)
				}
				return scanCompleteMsg{seq: seq, repos: repos, fromCache: true}
			}
		}
		msg := scanCompleteMsg{seq: seq, repos: scan.Repos(opts)}
		if store != nil {
			if err := store.Save(msg.repos, opts); err != nil {
				msg.warning = "cache save failed: " + err.Error()
			}
		}
		return msg
	}
}

func (m Model) scanOptions() scan.Options {
	opts := m.cfg.ScanOptions()
	if m.workspace.active != "" {
		opts.Roots = []string{m.workspace.active}
	}
	return opts
}

func runStandupReportCmd(repos []model.Repo, opts standup.Options) tea.Cmd {
	return func() tea.Msg {
		entries := standup.Collect(repos, opts)
		if len(entries) == 0 {
			return standupReportMsg{
				summary: fmt.Sprintf("%s: no activity across %d repos", opts.Title(), len(repos)),
				lines:   []string{"No recent commits or uncommitted changes found."},
			}
		}
		return standupReportMsg{
			summary: fmt.Sprintf("%s: %d/%d repos with activity", opts.Title(), len(entries), len(repos)),
			lines:   standupLines(entries),
		}
	}
}

func standupLines(entries []standup.Entry) []string {
	var lines []string
	for _, e := range entries {
		status := e.Repo.Status
		lines = append(lines, fmt.Sprintf("[%s] %s", e.Repo.Name, e.Repo.Path))
		if status.Branch != "" {
			lines = append(lines, fmt.Sprintf("  branch: %s %s", status.Branch, status.SyncLabel()))
		}
		if dirty := standup.DirtySummary(status); dirty != "" {
			lines = append(lines, "  "+dirty)
		}
		if len(e.Commits) > 0 {
			lines = append(lines, "  commits:")
			for _, commit := range e.Commits {
				lines = append(lines, "  + "+commit)
			}
		}
		if e.Err != nil {
			lines = append(lines, "  warning: "+e.Err.Error())
		}
		lines = append(lines, "")
	}
	return lines
}

func loadStandupAuthorsCmd(repos []model.Repo) tea.Cmd {
	return func() tea.Msg {
		authors, err := standup.Authors(repos, standup.Options{Since: "24h", AllBranches: true})
		return standupAuthorsLoadedMsg{authors: authors, err: err}
	}
}

// logNonFatal appends to the log file. Writing to stderr would garble the
// screen while the dashboard is open.
func logNonFatal(component, detail string) {
	dir, err := paths.CacheDir()
	if err != nil || os.MkdirAll(dir, 0o755) != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "git-scope.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "%s [%s] %s\n", time.Now().Format(time.RFC3339), component, detail)
}
