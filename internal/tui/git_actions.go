package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

type gitActionRepoDoneMsg struct {
	repoName string
	started  bool
	err      error
	output   string
}

type gitActionRunner struct {
	results chan gitActionRepoDoneMsg
	ctx     context.Context //nolint:containedctx // it lives as long as the run
	cancel  context.CancelFunc
	id      int
	started atomic.Bool
	done    chan struct{}
}

// gitActionPlanMsg is the result of checking the targets of an action.
type gitActionPlanMsg struct {
	id    int
	steps []vcs.Step
}

type gitActionRepoProgressMsg struct {
	runner *gitActionRunner
	result gitActionRepoDoneMsg
}

type gitActionRunnerDoneMsg struct {
	runner *gitActionRunner
}

type gitActionRunnerHeartbeatMsg struct {
	runner *gitActionRunner
	at     time.Time
}

type commonBranchesLoadedMsg struct {
	action   vcs.Action
	branches []string
	err      error
}

var gitActionMenu = []struct {
	action vcs.Action
	label  string
}{
	{vcs.PullRebase, "pull --rebase"},
	{vcs.Switch, "switch branch"},
	{vcs.CreateBranch, "create branch"},
	{vcs.Merge, "merge --no-ff"},
	{vcs.Fetch, "fetch"},
	{vcs.Push, "push"},
}

func (m *Model) enterGitActionMode(targets actionTargets) {
	m.resetGitActionRunState()
	m.action.targets = targets
	m.action.ran = false
	m.state = StateGitAction
	m.action.cursor = 0
	m.action.kind = gitActionMenu[0].action
	m.action.loadingBranches = false
	m.action.input.SetValue("")
	m.action.input.Blur()
	m.action.branches = nil
	m.action.matches = nil
	m.action.nextMatch = 0
}

func (m *Model) exitGitActionMode() {
	m.resetGitActionRunState()
	m.state = m.homeState()
	m.action.input.Blur()
}

func (m *Model) resetGitActionRunState() {
	m.action.run = actionRun{}
	m.discardPlan()
	m.action.err = ""
	m.logs.offset = 0
}

func (m *Model) discardPlan() {
	m.action.planning = false
	m.action.plan = nil
	m.action.planID++
}

func (m *Model) refreshBranchMatches() {
	m.action.matches = nil
	m.action.nextMatch = 0
	query := strings.ToLower(strings.TrimSpace(m.action.input.Value()))
	for _, branch := range m.action.branches {
		if strings.HasPrefix(strings.ToLower(branch), query) {
			m.action.matches = append(m.action.matches, branch)
		}
	}
}

// applyNextBranchAutocomplete cycles through the matches for what was typed.
func (m *Model) applyNextBranchAutocomplete() {
	if len(m.action.matches) == 0 {
		return
	}
	m.action.input.SetValue(m.action.matches[m.action.nextMatch])
	m.action.input.CursorEnd()
	m.action.nextMatch = (m.action.nextMatch + 1) % len(m.action.matches)
}

// gitActionPreview lists the distinct commands the action would run.
func (m Model) gitActionPreview() []string {
	branch := strings.TrimSpace(m.action.input.Value())
	if branch == "" {
		branch = "<branch>"
	}
	repos := m.action.targets.repos
	seen := map[model.VCS]bool{}
	var lines []string
	for _, repo := range repos {
		if seen[repo.VCS] {
			continue
		}
		seen[repo.VCS] = true
		commands, err := vcs.Commands(repo.VCS, m.action.kind, branch)
		if err != nil {
			continue
		}
		for _, argv := range commands {
			lines = append(lines, vcs.FormatCommand(argv))
		}
	}
	return lines
}

func newGitActionRunner(repos int, id int) *gitActionRunner {
	ctx, cancel := context.WithCancel(context.Background())
	return &gitActionRunner{
		// Room for every event, so the batch never waits for the UI.
		results: make(chan gitActionRepoDoneMsg, 2*repos),
		ctx:     ctx,
		cancel:  cancel,
		id:      id,
		done:    make(chan struct{}),
	}
}

func startGitActionCmd(runner *gitActionRunner, repos []model.Repo, action vcs.Action, branch string) tea.Cmd {
	return func() tea.Msg {
		runner.started.Store(true)
		go func() {
			defer close(runner.done)
			defer runner.cancel()
			defer close(runner.results)
			opts := vcs.BatchOptions{Action: action, Branch: branch}
			vcs.RunBatch(runner.ctx, repos, opts, func(e vcs.Event) {
				runner.results <- gitActionRepoDoneMsg{
					repoName: e.Repo.Name,
					started:  !e.Done,
					err:      e.Err,
					output:   e.Output,
				}
			})
		}()
		return waitGitActionProgressCmd(runner)()
	}
}

// stop cancels the run and waits until its commands have ended.
func (r *gitActionRunner) stop(timeout time.Duration) {
	r.cancel()
	if !r.started.Load() {
		return // and if it starts now, there is nothing left to do
	}
	select {
	case <-r.done:
	case <-time.After(timeout):
	}
}

func waitGitActionProgressCmd(runner *gitActionRunner) tea.Cmd {
	return func() tea.Msg {
		select {
		case result, ok := <-runner.results:
			if !ok {
				return gitActionRunnerDoneMsg{runner: runner}
			}
			return gitActionRepoProgressMsg{runner: runner, result: result}
		case <-time.After(time.Second):
			return gitActionRunnerHeartbeatMsg{runner: runner, at: time.Now()}
		}
	}
}

func (m *Model) cancelGitActionRun() {
	if m.action.run.runner != nil {
		m.action.run.runner.cancel()
		m.action.stopping = m.action.run.runner
	}
	m.action.run.cancelled = m.action.run.active
}

// loadCommonBranchesCmd finds the branches that exist in every repository.
func loadCommonBranchesCmd(repos []model.Repo, action vcs.Action) tea.Cmd {
	return func() tea.Msg {
		counts := map[string]int{}
		for _, repo := range repos {
			branches, err := vcs.Branches(repo)
			if err != nil {
				return commonBranchesLoadedMsg{action: action, err: err}
			}
			for _, branch := range branches {
				counts[branch]++
			}
		}
		var common []string
		for branch, count := range counts {
			if count == len(repos) {
				common = append(common, branch)
			}
		}
		sort.Strings(common)
		return commonBranchesLoadedMsg{action: action, branches: common}
	}
}

func (m Model) handleGitActionMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.action.run.active {
		return m.handleGitActionRunningKey(key)
	}
	switch key {
	case "esc":
		m.exitGitActionMode()
		return m, nil
	case "up":
		return m.selectGitAction(m.action.cursor - 1)
	case "down":
		return m.selectGitAction(m.action.cursor + 1)
	case "tab":
		if m.action.plan != nil {
			return m, nil
		}
		m.discardPlan()
		m.applyNextBranchAutocomplete()
		return m, nil
	case "ctrl+l":
		return m.showGitActionLogs()
	case "enter":
		return m.startGitActionRun()
	}

	// Single characters are shortcuts only while there is no name to type;
	// otherwise branches like "develop" or "release/1" could not be entered.
	if m.action.kind.NeedsBranch() {
		if m.action.plan != nil {
			return m, nil // the field is hidden
		}
		var cmd tea.Cmd
		m.action.input, cmd = m.action.input.Update(msg)
		m.discardPlan()
		m.refreshBranchMatches()
		return m, cmd
	}
	switch key {
	case "k":
		return m.selectGitAction(m.action.cursor - 1)
	case "j":
		return m.selectGitAction(m.action.cursor + 1)
	case "l":
		return m.showGitActionLogs()
	case "1", "2", "3", "4", "5", "6":
		return m.selectGitAction(int(key[0] - '1'))
	}
	return m, nil
}

func (m Model) handleGitActionRunningKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "l", "ctrl+l":
		m.enterActionLogsMode()
	case "esc":
		m.cancelGitActionRun()
		m.finishGitActionRun()
	case "q":
		return m.quit()
	}
	return m, nil
}

func (m Model) showGitActionLogs() (tea.Model, tea.Cmd) {
	if len(m.logs.lines) == 0 {
		m.action.err = "no action logs yet"
		return m, nil
	}
	m.discardPlan() // or an action could start behind the logs
	m.enterActionLogsMode()
	return m, nil
}

func (m Model) selectGitAction(index int) (tea.Model, tea.Cmd) {
	if index < 0 || index >= len(gitActionMenu) {
		return m, nil
	}
	m.action.cursor = index
	m.action.kind = gitActionMenu[index].action
	m.action.err = ""
	m.discardPlan()
	m.action.loadingBranches = false
	m.action.branches = nil
	m.action.matches = nil
	m.action.input.SetValue("")
	if !m.action.kind.NeedsBranch() {
		m.action.input.Blur()
		return m, nil
	}
	m.action.input.Focus()
	if m.action.kind == vcs.CreateBranch {
		return m, textinput.Blink
	}
	repos := m.action.targets.repos
	m.action.loadingBranches = true
	return m, tea.Batch(textinput.Blink, loadCommonBranchesCmd(repos, m.action.kind))
}

// startGitActionRun checks the targets first. If some have to be skipped, it
// takes a second enter to run the action in the others.
func (m Model) startGitActionRun() (tea.Model, tea.Cmd) {
	if m.action.planning {
		return m, nil
	}
	if m.action.plan != nil {
		return m.beginGitActionRun(vcs.Runnable(m.action.plan))
	}
	if len(m.action.targets.repos) == 0 {
		m.action.err = "no repositories to run against"
		return m, nil
	}
	branch := strings.TrimSpace(m.action.input.Value())
	// Validate here so a missing name is one message, not one per repository.
	if _, err := vcs.Commands(model.Git, m.action.kind, branch); err != nil {
		m.action.err = err.Error()
		return m, nil
	}
	repos := m.currentTargets()
	if m.action.kind == vcs.Fetch {
		return m.beginGitActionRun(repos) // it works in any state
	}
	if moved := m.movedTargets(repos); moved != "" {
		m.action.targets.repos = repos
		m.action.err = moved + ". Enter to run it there"
		return m, nil
	}
	m.resetGitActionRunState()
	m.action.planning = true
	id, opts := m.action.planID, vcs.BatchOptions{Action: m.action.kind, Branch: branch}
	return m, func() tea.Msg { return gitActionPlanMsg{id: id, steps: vcs.Plan(repos, opts)} }
}

// movedTargets names the targets that have another branch checked out than when
// the modal was opened, unless an action may have done that.
func (m Model) movedTargets(repos []model.Repo) string {
	if m.action.ran {
		return ""
	}
	var moved []string
	for i, repo := range repos {
		if repo.VCS == model.Git && repo.Status.Branch != m.action.targets.repos[i].Status.Branch {
			moved = append(moved, repo.Name+" is on "+repo.Status.Branch+" now")
		}
	}
	return strings.Join(moved, ", ")
}

// currentTargets returns the targets with their latest status.
func (m Model) currentTargets() []model.Repo {
	latest := make(map[string]model.Repo, len(m.repos))
	for _, repo := range m.repos {
		latest[repo.Path] = repo
	}
	repos := cloneRepos(m.action.targets.repos)
	for i, repo := range repos {
		if fresh, ok := latest[repo.Path]; ok {
			repos[i] = fresh
		}
	}
	return repos
}

func (m Model) handleGitActionPlan(msg gitActionPlanMsg) (tea.Model, tea.Cmd) {
	if msg.id != m.action.planID || !m.action.planning || m.state != StateGitAction {
		return m, nil
	}
	m.action.planning = false
	repos := vcs.Runnable(msg.steps)
	if len(repos) == len(msg.steps) {
		return m.beginGitActionRun(repos)
	}
	m.action.plan = msg.steps
	return m, nil
}

func (m Model) beginGitActionRun(repos []model.Repo) (tea.Model, tea.Cmd) {
	if len(repos) == 0 {
		return m, nil // the plan on screen says why
	}
	var skipped []vcs.Step
	for _, step := range m.action.plan {
		if step.Skip != "" {
			skipped = append(skipped, step)
		}
	}
	m.resetGitActionRunState()
	m.action.ran = true
	m.action.runID++
	m.action.run = actionRun{
		active: true, scope: m.action.targets.source, total: len(repos), skipped: len(skipped),
		runner: newGitActionRunner(len(repos), m.action.runID), startedAt: time.Now(), progressAt: time.Now(),
	}
	for _, step := range skipped {
		m.action.run.log = append(m.action.run.log, fmt.Sprintf("[%s] SKIPPED", step.Repo.Name), "  "+step.Skip)
	}
	m.statusMsg = fmt.Sprintf("Running %s on %d repo(s), %d at a time", m.action.kind, len(repos), vcs.WorkerCount(len(repos)))
	branch := strings.TrimSpace(m.action.input.Value())
	return m, tea.Batch(startGitActionCmd(m.action.run.runner, repos, m.action.kind, branch), m.spinner.Tick)
}

func (m Model) handleGitActionProgressMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case gitActionPlanMsg:
		next, cmd := m.handleGitActionPlan(msg)
		return next.(Model), cmd, true
	case gitActionRepoProgressMsg:
		if m.isActiveRunner(msg.runner) {
			m.applyGitActionRepoResult(msg.result)
		}
		return m, waitGitActionProgressCmd(msg.runner), true
	case gitActionRunnerHeartbeatMsg:
		if m.isActiveRunner(msg.runner) {
			m.handleGitActionHeartbeat(msg.at)
		}
		return m, waitGitActionProgressCmd(msg.runner), true
	case gitActionRunnerDoneMsg:
		if m.isActiveRunner(msg.runner) {
			m.finishGitActionRun()
		}
		// Even a cancelled run may have changed something.
		return m, m.refresh(), true
	default:
		return m, nil, false
	}
}

func (m Model) isActiveRunner(runner *gitActionRunner) bool {
	return m.action.run.active && m.action.run.runner == runner && runner.id == m.action.runID
}

func (m *Model) applyGitActionRepoResult(result gitActionRepoDoneMsg) {
	m.action.run.progressAt = time.Now()
	m.action.run.repo = result.repoName
	switch {
	case result.started:
		m.action.run.log = append(m.action.run.log, fmt.Sprintf("[%s] RUNNING", result.repoName))
	case result.err != nil:
		m.action.run.done++
		m.action.run.failed++
		if m.action.run.firstError == "" {
			m.action.run.firstError = fmt.Sprintf("%s: %v", result.repoName, result.err)
		}
		m.action.run.log = append(m.action.run.log,
			fmt.Sprintf("[%s] ERROR", result.repoName), "  "+result.err.Error())
	default:
		m.action.run.done++
		m.action.run.succeeded++
		m.action.run.log = append(m.action.run.log, fmt.Sprintf("[%s] OK", result.repoName))
	}
	for line := range strings.SplitSeq(result.output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			m.action.run.log = append(m.action.run.log, "  "+line)
		}
	}
	m.statusMsg = m.gitActionProgressText()
	if m.state == StateActionLogs && m.logs.live && m.logs.follow {
		m.setActionLogsOffsetToBottom()
	}
}

func (m Model) gitActionProgressText() string {
	return fmt.Sprintf("Running %s: %d/%d done, %d ok, %d failed (current: %s)",
		m.action.kind, m.action.run.done, m.action.run.total,
		m.action.run.succeeded, m.action.run.failed, m.action.run.repo)
}

func (m *Model) handleGitActionHeartbeat(now time.Time) {
	m.statusMsg = fmt.Sprintf("%s, elapsed: %s, idle: %s", m.gitActionProgressText(),
		now.Sub(m.action.run.startedAt).Round(time.Second),
		now.Sub(m.action.run.progressAt).Round(time.Second))
}

func (m *Model) finishGitActionRun() {
	summary := fmt.Sprintf("%d ok, %d failed [%s]", m.action.run.succeeded, m.action.run.failed, m.action.run.scope)
	if m.action.run.skipped > 0 {
		summary = fmt.Sprintf("%d ok, %d failed, %d skipped [%s]", m.action.run.succeeded, m.action.run.failed, m.action.run.skipped, m.action.run.scope)
	}
	switch {
	case m.action.run.cancelled:
		m.statusMsg = fmt.Sprintf("⚠ %s cancelled: %s", m.action.kind, summary)
	case m.action.run.failed > 0:
		m.statusMsg = fmt.Sprintf("⚠ %s finished: %s — %s", m.action.kind, summary, m.action.run.firstError)
	case m.action.run.skipped > 0:
		m.statusMsg = fmt.Sprintf("⚠ %s finished: %s", m.action.kind, summary)
	default:
		m.statusMsg = fmt.Sprintf("✓ %s completed on %d repo(s) [%s]", m.action.kind, m.action.run.succeeded, m.action.run.scope)
	}
	m.action.run.active = false
	m.action.run.runner = nil
	m.action.run.cancelled = false
	m.logs.summary = m.statusMsg
	m.logs.lines = append([]string{}, m.action.run.log...)
	m.logs.live = false
	m.logs.follow = false
}
