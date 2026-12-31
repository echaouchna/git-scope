package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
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
	cancel  context.CancelFunc
	id      int
}

type gitActionRunnerStartedMsg struct {
	runner *gitActionRunner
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

func (m *Model) enterGitActionMode() {
	m.resetGitActionRunState()
	m.state = StateGitAction
	m.gitActionCursor = 0
	m.gitActionType = gitActionMenu[0].action
	m.gitActionLoadingBranch = false
	m.gitActionInput.SetValue("")
	m.gitActionInput.Blur()
	m.gitActionBranchOptions = nil
	m.gitActionBranchMatches = nil
	m.gitActionBranchIndex = 0
}

func (m *Model) exitGitActionMode() {
	m.resetGitActionRunState()
	m.state = m.homeState()
	m.gitActionInput.Blur()
}

func (m *Model) resetGitActionRunState() {
	m.gitActionRunning = false
	m.gitActionRunner = nil
	m.gitActionCancelPending = false
	m.gitActionScopeName = ""
	m.gitActionProgressIdx = 0
	m.gitActionProgressTotal = 0
	m.gitActionCurrentRepo = ""
	m.gitActionStartedAt = time.Time{}
	m.gitActionLastProgressAt = time.Time{}
	m.gitActionSuccess = 0
	m.gitActionFailed = 0
	m.gitActionFirstError = ""
	m.gitActionLogLines = nil
	m.gitActionLogOffset = 0
	m.gitActionError = ""
}

func (m *Model) refreshBranchMatches() {
	m.gitActionBranchMatches = nil
	m.gitActionBranchIndex = 0
	query := strings.ToLower(strings.TrimSpace(m.gitActionInput.Value()))
	for _, branch := range m.gitActionBranchOptions {
		if strings.HasPrefix(strings.ToLower(branch), query) {
			m.gitActionBranchMatches = append(m.gitActionBranchMatches, branch)
		}
	}
}

// applyNextBranchAutocomplete cycles through the matches for what was typed.
func (m *Model) applyNextBranchAutocomplete() {
	if len(m.gitActionBranchMatches) == 0 {
		return
	}
	m.gitActionInput.SetValue(m.gitActionBranchMatches[m.gitActionBranchIndex])
	m.gitActionInput.CursorEnd()
	m.gitActionBranchIndex = (m.gitActionBranchIndex + 1) % len(m.gitActionBranchMatches)
}

// gitActionPreview lists the distinct commands the action would run.
func (m Model) gitActionPreview() []string {
	branch := strings.TrimSpace(m.gitActionInput.Value())
	if branch == "" {
		branch = "<branch>"
	}
	repos, _ := m.targetReposForAction()
	seen := map[model.VCS]bool{}
	var lines []string
	for _, repo := range repos {
		if seen[repo.VCS] {
			continue
		}
		seen[repo.VCS] = true
		commands, err := vcs.Commands(repo.VCS, m.gitActionType, branch)
		if err != nil {
			continue
		}
		for _, argv := range commands {
			lines = append(lines, vcs.FormatCommand(argv))
		}
	}
	return lines
}

func startGitActionCmd(repos []model.Repo, action vcs.Action, branch string, runID int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		runner := &gitActionRunner{
			// Room for every event, so the batch never waits for the UI.
			results: make(chan gitActionRepoDoneMsg, 2*len(repos)),
			cancel:  cancel,
			id:      runID,
		}
		go func() {
			defer cancel()
			defer close(runner.results)
			opts := vcs.BatchOptions{Action: action, Branch: branch}
			vcs.RunBatch(ctx, repos, opts, func(e vcs.Event) {
				runner.results <- gitActionRepoDoneMsg{
					repoName: e.Repo.Name,
					started:  !e.Done,
					err:      e.Err,
					output:   e.Output,
				}
			})
		}()
		return gitActionRunnerStartedMsg{runner: runner}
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
	if m.gitActionRunner != nil && m.gitActionRunner.cancel != nil {
		m.gitActionRunner.cancel()
	}
	m.gitActionCancelPending = m.gitActionRunning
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
	if m.gitActionRunning {
		return m.handleGitActionRunningKey(key)
	}
	switch key {
	case "esc":
		m.exitGitActionMode()
		return m, nil
	case "up":
		return m.selectGitAction(m.gitActionCursor - 1)
	case "down":
		return m.selectGitAction(m.gitActionCursor + 1)
	case "tab":
		m.applyNextBranchAutocomplete()
		return m, nil
	case "ctrl+l":
		return m.showGitActionLogs()
	case "enter":
		return m.startGitActionRun()
	}

	// Single characters are shortcuts only while there is no name to type;
	// otherwise branches like "develop" or "release/1" could not be entered.
	if m.gitActionType.NeedsBranch() {
		var cmd tea.Cmd
		m.gitActionInput, cmd = m.gitActionInput.Update(msg)
		m.refreshBranchMatches()
		return m, cmd
	}
	switch key {
	case "k":
		return m.selectGitAction(m.gitActionCursor - 1)
	case "j":
		return m.selectGitAction(m.gitActionCursor + 1)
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
	if len(m.lastActionLogLines) == 0 {
		m.gitActionError = "no action logs yet"
		return m, nil
	}
	m.enterActionLogsMode()
	return m, nil
}

func (m Model) selectGitAction(index int) (tea.Model, tea.Cmd) {
	if index < 0 || index >= len(gitActionMenu) {
		return m, nil
	}
	m.gitActionCursor = index
	m.gitActionType = gitActionMenu[index].action
	m.gitActionError = ""
	m.gitActionLoadingBranch = false
	m.gitActionBranchOptions = nil
	m.gitActionBranchMatches = nil
	m.gitActionInput.SetValue("")
	if !m.gitActionType.NeedsBranch() {
		m.gitActionInput.Blur()
		return m, nil
	}
	m.gitActionInput.Focus()
	if m.gitActionType == vcs.CreateBranch {
		return m, textinput.Blink
	}
	repos, _ := m.targetReposForAction()
	m.gitActionLoadingBranch = true
	return m, tea.Batch(textinput.Blink, loadCommonBranchesCmd(repos, m.gitActionType))
}

func (m Model) startGitActionRun() (tea.Model, tea.Cmd) {
	repos, source := m.targetReposForAction()
	if len(repos) == 0 {
		m.gitActionError = "no repositories to run against"
		return m, nil
	}
	branch := strings.TrimSpace(m.gitActionInput.Value())
	// Validate here so a missing name is one message, not one per repository.
	if _, err := vcs.Commands(model.Git, m.gitActionType, branch); err != nil {
		m.gitActionError = err.Error()
		return m, nil
	}

	m.resetGitActionRunState()
	m.gitActionRunning = true
	m.gitActionRunID++
	m.gitActionScopeName = source
	m.gitActionProgressTotal = len(repos)
	m.gitActionStartedAt = time.Now()
	m.gitActionLastProgressAt = m.gitActionStartedAt
	m.statusMsg = fmt.Sprintf("Running %s on %d repo(s), %d at a time", m.gitActionType, len(repos), vcs.WorkerCount(len(repos)))
	return m, tea.Batch(startGitActionCmd(repos, m.gitActionType, branch, m.gitActionRunID), m.spinner.Tick)
}

func (m Model) handleGitActionProgressMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case gitActionRunnerStartedMsg:
		if msg.runner.id != m.gitActionRunID || !m.gitActionRunning {
			msg.runner.cancel()
			return m, waitGitActionProgressCmd(msg.runner), true
		}
		m.gitActionRunner = msg.runner
		return m, waitGitActionProgressCmd(msg.runner), true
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
	return m.gitActionRunning && m.gitActionRunner == runner && runner.id == m.gitActionRunID
}

func (m *Model) applyGitActionRepoResult(result gitActionRepoDoneMsg) {
	m.gitActionLastProgressAt = time.Now()
	m.gitActionCurrentRepo = result.repoName
	switch {
	case result.started:
		m.gitActionLogLines = append(m.gitActionLogLines, fmt.Sprintf("[%s] RUNNING", result.repoName))
	case result.err != nil:
		m.gitActionProgressIdx++
		m.gitActionFailed++
		if m.gitActionFirstError == "" {
			m.gitActionFirstError = fmt.Sprintf("%s: %v", result.repoName, result.err)
		}
		m.gitActionLogLines = append(m.gitActionLogLines,
			fmt.Sprintf("[%s] ERROR", result.repoName), "  "+result.err.Error())
	default:
		m.gitActionProgressIdx++
		m.gitActionSuccess++
		m.gitActionLogLines = append(m.gitActionLogLines, fmt.Sprintf("[%s] OK", result.repoName))
	}
	for line := range strings.SplitSeq(result.output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			m.gitActionLogLines = append(m.gitActionLogLines, "  "+line)
		}
	}
	m.statusMsg = m.gitActionProgressText()
	if m.state == StateActionLogs && m.actionLogsLive && m.actionLogsAutoFollow {
		m.setActionLogsOffsetToBottom()
	}
}

func (m Model) gitActionProgressText() string {
	return fmt.Sprintf("Running %s: %d/%d done, %d ok, %d failed (current: %s)",
		m.gitActionType, m.gitActionProgressIdx, m.gitActionProgressTotal,
		m.gitActionSuccess, m.gitActionFailed, m.gitActionCurrentRepo)
}

func (m *Model) handleGitActionHeartbeat(now time.Time) {
	m.statusMsg = fmt.Sprintf("%s, elapsed: %s, idle: %s", m.gitActionProgressText(),
		now.Sub(m.gitActionStartedAt).Round(time.Second),
		now.Sub(m.gitActionLastProgressAt).Round(time.Second))
}

func (m *Model) finishGitActionRun() {
	summary := fmt.Sprintf("%d ok, %d failed [%s]", m.gitActionSuccess, m.gitActionFailed, m.gitActionScopeName)
	switch {
	case m.gitActionCancelPending:
		m.statusMsg = fmt.Sprintf("⚠ %s cancelled: %s", m.gitActionType, summary)
	case m.gitActionFailed > 0:
		m.statusMsg = fmt.Sprintf("⚠ %s finished: %s — %s", m.gitActionType, summary, m.gitActionFirstError)
	default:
		m.statusMsg = fmt.Sprintf("✓ %s completed on %d repo(s) [%s]", m.gitActionType, m.gitActionSuccess, m.gitActionScopeName)
	}
	m.gitActionRunning = false
	m.gitActionRunner = nil
	m.gitActionCancelPending = false
	m.lastActionSummary = m.statusMsg
	m.lastActionLogLines = append([]string{}, m.gitActionLogLines...)
	m.actionLogsLive = false
	m.actionLogsAutoFollow = false
}
