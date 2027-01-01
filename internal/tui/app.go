package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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

// Options says how the dashboard starts.
type Options struct {
	Group  string // instead of the configured roots
	Search string
}

// Run starts the dashboard.
func Run(cfg *config.Config, opts Options) error {
	_, err := runProgram(newModel(cfg, opts))
	return err
}

// ErrNothingPicked means that Pick was cancelled.
var ErrNothingPicked = errors.New("no repository was chosen")

// Pick lets the user choose a repository and returns its path. The dashboard is
// drawn on stderr, because the caller prints the path on stdout.
func Pick(cfg *config.Config, opts Options) (string, error) {
	m := newModel(cfg, opts)
	m.pick.active = true
	final, err := runProgram(m, tea.WithOutput(os.Stderr))
	if err == nil && final.pick.path == "" {
		err = ErrNothingPicked
	}
	return final.pick.path, err
}

// runProgram returns when the dashboard was closed and nothing it started is
// running any more, whether by a key or by a signal.
func runProgram(m Model, opts ...tea.ProgramOption) (Model, error) {
	// Bubble Tea handles the other signals. Without this, closing the terminal
	// would leave the commands of an action running.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP)
	defer stop()
	final, err := tea.NewProgram(m, append(opts, tea.WithContext(ctx))...).Run()
	last, ok := final.(Model)
	if !ok {
		return m, err
	}
	last.shutdown()
	return last, err
}

// shutdown ends everything that runs in the background.
func (m Model) shutdown() {
	m.stopWatching()
	if runner := m.action.run.runner; runner != nil {
		fmt.Fprintf(os.Stderr, "Stopping %s...\n", m.action.kind)
		runner.stop(shutdownTimeout)
	}
	if m.action.stopping != nil {
		m.action.stopping.stop(shutdownTimeout)
	}
}

// shutdownTimeout leaves time to stop commands gracefully, and then by force.
const shutdownTimeout = 5 * time.Second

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
	warning := ""
	if m.workspace.group != "" {
		m.workspace.roots = opts.Roots
		if _, err := m.cfg.GroupRoots(m.workspace.group); err != nil {
			warning = "the list may be incomplete: " + err.Error()
		}
	}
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
		msg := scanCompleteMsg{seq: seq, repos: scan.Repos(opts), warning: warning}
		if bad := scan.UnreadableRoots(opts.Roots); len(bad) > 0 && warning == "" {
			msg.warning = "the list is incomplete, can't read " + strings.Join(bad, ", ")
		}
		if store != nil {
			if err := store.Save(msg.repos, opts); err != nil && msg.warning == "" {
				msg.warning = "cache save failed: " + err.Error()
			}
		}
		return msg
	}
}

// scanOptions expands the patterns of a group each time, so that directories
// created in the meantime are included.
func (m Model) scanOptions() scan.Options {
	opts := m.cfg.ScanOptions()
	if m.workspace.active != "" {
		opts.Roots = m.workspace.roots
		if roots, err := m.cfg.GroupRoots(m.workspace.group); m.workspace.group != "" && err == nil {
			opts.Roots = roots
		}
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
