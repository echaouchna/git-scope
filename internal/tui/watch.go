package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/fswatch"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/scan"
	"github.com/echaouchna/git-scope/internal/vcs"
)

const (
	minPollInterval = 2 * time.Second
	// jj repositories are polled every nth tick only: each look at one with
	// uncommitted changes leaves a small object behind until `jj util gc`.
	jjPollEvery = 15
)

// watchState tracks background status updates. Messages carry the generation
// they belong to, so late ones from a previous repository list are ignored.
type watchState struct {
	gen     int
	watcher *fswatch.RepoWatcher
	polling bool
	ticks   int
	blurred bool

	running    bool
	pending    map[string]bool
	pendingAll bool
	lastTook   time.Duration
}

type watchStartedMsg struct {
	gen     int
	watcher *fswatch.RepoWatcher
	err     error
}

type watchEventMsg struct {
	gen   int
	paths []string
	err   error
}

type pollTickMsg struct{ gen int }

type statusRefreshMsg struct {
	gen   int
	repos []model.Repo
	gone  []string
	took  time.Duration
}

// startWatching replaces the watcher with one for the current repositories.
func (m *Model) startWatching() tea.Cmd {
	m.stopWatching()
	if len(m.repos) == 0 {
		return nil
	}
	gen, repos, opts := m.watch.gen, cloneRepos(m.repos), m.scanOptions()
	return func() tea.Msg {
		w, err := fswatch.NewRepoWatcher(repos, fswatch.Options{Roots: opts.Roots, Ignore: opts.Ignore})
		return watchStartedMsg{gen: gen, watcher: w, err: err}
	}
}

func (m *Model) stopWatching() {
	if m.watch.watcher != nil {
		_ = m.watch.watcher.Close()
	}
	m.watch = watchState{gen: m.watch.gen + 1, blurred: m.watch.blurred, lastTook: m.watch.lastTook}
}

func waitWatchCmd(gen int, w *fswatch.RepoWatcher) tea.Cmd {
	return func() tea.Msg {
		paths, err := w.Wait()
		return watchEventMsg{gen: gen, paths: paths, err: err}
	}
}

// pollInterval keeps polling below roughly a tenth of the time.
func (m Model) pollInterval() time.Duration {
	return max(minPollInterval, 10*m.watch.lastTook)
}

func (m Model) pollTickCmd() tea.Cmd {
	gen := m.watch.gen
	return tea.Tick(m.pollInterval(), func(time.Time) tea.Msg { return pollTickMsg{gen: gen} })
}

// refresh updates the status of the given repositories, or of all of them if
// there are none. Requests made during a refresh are combined into the next.
func (m *Model) refresh(paths ...string) tea.Cmd {
	if m.watch.running {
		if len(paths) == 0 {
			m.watch.pendingAll = true
		}
		if m.watch.pending == nil {
			m.watch.pending = map[string]bool{}
		}
		for _, path := range paths {
			m.watch.pending[path] = true
		}
		return nil
	}
	wanted := map[string]bool{}
	for _, path := range paths {
		wanted[path] = true
	}
	var repos []model.Repo
	for _, repo := range m.repos {
		if len(paths) == 0 || wanted[repo.Path] {
			repos = append(repos, repo)
		}
	}
	if len(repos) == 0 {
		return nil
	}
	m.watch.running = true
	gen := m.watch.gen
	return func() tea.Msg {
		start := time.Now()
		msg := statusRefreshMsg{gen: gen, repos: scan.RefreshStatuses(repos)}
		for _, repo := range msg.repos {
			if repo.Status.ScanError == "" {
				continue
			}
			if _, ok := vcs.Detect(repo.Path); !ok {
				msg.gone = append(msg.gone, repo.Path)
			}
		}
		msg.took = time.Since(start)
		return msg
	}
}

func (m *Model) applyRefresh(msg statusRefreshMsg) tea.Cmd {
	m.watch.running = false
	m.watch.lastTook = msg.took
	updated := map[string]model.Repo{}
	for _, repo := range msg.repos {
		updated[repo.Path] = repo
	}
	gone := map[string]bool{}
	for _, path := range msg.gone {
		gone[path] = true
	}
	repos := make([]model.Repo, 0, len(m.repos))
	for _, repo := range m.repos {
		if gone[repo.Path] {
			continue
		}
		if fresh, ok := updated[repo.Path]; ok {
			repo = fresh
		}
		repos = append(repos, repo)
	}
	m.repos = repos
	m.syncSelectionsWithRepos()
	m.refreshTable()

	if m.watch.pendingAll {
		m.watch.pendingAll, m.watch.pending = false, nil
		return m.refresh()
	}
	if len(m.watch.pending) == 0 {
		return nil
	}
	paths := make([]string, 0, len(m.watch.pending))
	for path := range m.watch.pending {
		paths = append(paths, path)
	}
	m.watch.pending = nil
	return m.refresh(paths...)
}

func (m *Model) startPolling(err error) tea.Cmd {
	m.stopWatching()
	m.watch.polling = true
	m.statusMsg = "Too many files to watch, so statuses update by polling. Narrow roots or ignore more directories for instant updates."
	logNonFatal("watcher", err.Error())
	return m.pollTickCmd()
}

func (m Model) handleWatchMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case watchStartedMsg:
		return m.handleWatchStarted(msg)
	case watchEventMsg:
		return m.handleWatchEvent(msg)
	case pollTickMsg:
		return m.handlePollTick(msg)
	case statusRefreshMsg:
		if msg.gen != m.watch.gen {
			return m, nil, true
		}
		return m, tea.Batch(m.applyRefresh(msg), m.reloadDetails(msg.repos)), true
	case tea.BlurMsg:
		m.watch.blurred = true
		return m, nil, true
	case tea.FocusMsg:
		m.watch.blurred = false
		// Polling paused while the terminal was in the background.
		if paths := m.unwatchedPaths(); m.watch.polling && len(paths) > 0 {
			return m, tea.Batch(m.refresh(paths...), m.discoverLater(0)), true
		}
		// The user may have cloned something in the meantime.
		return m, m.discoverLater(0), true
	default:
		return m, nil, false
	}
}

func (m Model) handleWatchStarted(msg watchStartedMsg) (Model, tea.Cmd, bool) {
	if msg.gen != m.watch.gen {
		if msg.watcher != nil {
			_ = msg.watcher.Close()
		}
		return m, nil, true
	}
	if msg.err != nil {
		return m.handleWatchError(msg.err)
	}
	m.watch.watcher = msg.watcher
	return m, tea.Batch(waitWatchCmd(msg.gen, msg.watcher), m.pollUnwatched()), true
}

func (m Model) handleWatchEvent(msg watchEventMsg) (Model, tea.Cmd, bool) {
	if msg.gen != m.watch.gen || m.watch.watcher == nil {
		return m, nil, true
	}
	if msg.err != nil {
		return m.handleWatchError(msg.err)
	}
	wait := tea.Batch(waitWatchCmd(msg.gen, m.watch.watcher), m.pollUnwatched())
	if len(msg.paths) == 0 {
		return m, wait, true
	}
	return m, tea.Batch(wait, m.refresh(msg.paths...)), true
}

func (m Model) handlePollTick(msg pollTickMsg) (Model, tea.Cmd, bool) {
	if msg.gen != m.watch.gen || !m.watch.polling {
		return m, nil, true
	}
	m.watch.ticks++
	if paths := m.pollPaths(); len(paths) > 0 && !m.watch.blurred && !m.watch.running {
		return m, tea.Batch(m.pollTickCmd(), m.refresh(paths...)), true
	}
	return m, m.pollTickCmd(), true
}

func (m Model) handleWatchError(err error) (Model, tea.Cmd, bool) {
	if fswatch.IsResourceLimitError(err) {
		return m, m.startPolling(err), true
	}
	m.stopWatching()
	m.statusMsg = "⚠ background updates stopped: " + err.Error() + " (press r to rescan)"
	return m, nil, true
}

// pollUnwatched starts polling if some repositories are too large to watch.
func (m *Model) pollUnwatched() tea.Cmd {
	if m.watch.polling || len(m.watch.watcher.Unwatched()) == 0 {
		return nil
	}
	m.watch.polling = true
	return m.pollTickCmd()
}

// unwatchedPaths lists the repositories that only polling keeps up to date.
func (m Model) unwatchedPaths() []string {
	if m.watch.watcher != nil {
		return m.watch.watcher.Unwatched()
	}
	paths := make([]string, len(m.repos))
	for i, repo := range m.repos {
		paths[i] = repo.Path
	}
	return paths
}

// pollPaths lists the repositories due on this tick.
func (m Model) pollPaths() []string {
	unwatched := m.unwatchedPaths()
	if m.watch.ticks%jjPollEvery == 0 {
		return unwatched
	}
	jj := map[string]bool{}
	for _, repo := range m.repos {
		jj[repo.Path] = repo.VCS == model.JJ
	}
	return slices.DeleteFunc(unwatched, func(path string) bool { return jj[path] })
}

func cloneRepos(repos []model.Repo) []model.Repo {
	return append([]model.Repo{}, repos...)
}
