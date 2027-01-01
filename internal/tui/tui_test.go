package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/fswatch"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
	"github.com/echaouchna/git-scope/internal/vcs"
)

func TestMain(m *testing.M) { testrepo.Main(m) }

func send(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

// press sends keys. Names such as "enter" are special keys; anything else is
// typed one character at a time.
func press(t *testing.T, m Model, keys ...string) Model {
	t.Helper()
	special := map[string]tea.KeyPressMsg{
		"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
		"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "space": {Code: tea.KeySpace, Text: " "},
		"ctrl+p": {Code: 'p', Mod: tea.ModCtrl}, "ctrl+l": {Code: 'l', Mod: tea.ModCtrl},
	}
	for _, key := range keys {
		if msg, ok := special[key]; ok {
			m = send(t, m, msg)
			continue
		}
		for _, r := range key {
			m = send(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
	}
	return m
}

func repo(name string, status model.RepoStatus) model.Repo {
	if status.Branch == "" {
		status.Branch = "main"
	}
	return model.Repo{Name: name, Path: "/repos/" + name, VCS: model.Git, Status: status}
}

func ready(t *testing.T, width, height int, repos ...model.Repo) Model {
	t.Helper()
	m := NewModel(&config.Config{Roots: []string{"/repos"}, Editor: "vi"})
	m = send(t, m, tea.WindowSizeMsg{Width: width, Height: height})
	return send(t, m, scanCompleteMsg{seq: m.scan.seq, repos: repos})
}

func screen(m Model) string { return ansi.Strip(m.View().Content) }

func mustContain(t *testing.T, m Model, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(screen(m), part) {
			t.Fatalf("screen lacks %q:\n%s", part, screen(m))
		}
	}
}

func selected(t *testing.T, m Model) string {
	t.Helper()
	r := m.GetSelectedRepo()
	if r == nil {
		t.Fatal("no repo is highlighted")
	}
	return r.Name
}

func TestDashboardShowsProblems(t *testing.T) {
	jj := repo("jj-repo", model.RepoStatus{Ahead: 2, Behind: 1, ChangeID: "kxyz"})
	jj.VCS = model.JJ
	m := ready(t, 130, 30,
		repo("calm", model.RepoStatus{}), jj,
		repo("edited", model.RepoStatus{IsDirty: true, Unstaged: 4}),
		repo("stuck", model.RepoStatus{IsDirty: true, Conflicts: 1, Operation: "merge"}),
		repo("broken", model.RepoStatus{ScanError: "not a git repository"}),
	)
	mustContain(t, m, "✗ Error", "! Conflict", "● Dirty", "○ Clean", "↑2 ↓1", "VCS",
		"! 2 blocked", "1 dirty", "2 clean", "↑ 1 unpushed", "✗ not a git repository")
	var order []string
	for _, r := range m.sortedRepos {
		order = append(order, r.Name)
	}
	if got := strings.Join(order, " "); got != "broken stuck edited jj-repo calm" {
		t.Fatalf("order = %s", got)
	}
	mustContain(t, press(t, m, "down"), "merge in progress", "1 conflicted")
	mustContain(t, press(t, m, "down", "down", "down"), "jj · change kxyz · 2 to push · 1 to pull")
}

func TestFilters(t *testing.T) {
	m := ready(t, 100, 30,
		repo("calm", model.RepoStatus{}), repo("ahead", model.RepoStatus{Ahead: 1}),
		repo("edited", model.RepoStatus{IsDirty: true, Unstaged: 1}), repo("broken", model.RepoStatus{ScanError: "x"}))
	for _, want := range []int{1, 2, 3, 1, 4} { // dirty, clean, attention, unpushed, all
		m = press(t, m, "f")
		if len(m.sortedRepos) != want {
			t.Fatalf("filter %s shows %d repos, want %d", m.GetFilterModeName(), len(m.sortedRepos), want)
		}
	}
}

var longDetails = vcs.Details{
	Files:   slices.Repeat([]string{" M " + strings.Repeat("directory/", 20) + "file"}, 50),
	Commits: slices.Repeat([]vcs.Commit{{ID: "abcdef12", Subject: strings.Repeat("subject ", 30), Time: time.Now()}}, 10),
}

func selectedPath(m Model) string { return m.GetSelectedRepo().Path }

// blocked shows an action that can't run in most of its targets.
func blocked(t *testing.T, m Model) Model {
	t.Helper()
	m = send(t, m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	m = press(t, m, "a", "enter")
	var steps []vcs.Step
	for i, repo := range m.repos {
		step := vcs.Step{Repo: repo}
		if i > 0 {
			step.Skip = strings.Repeat("a long reason ", 10)
		}
		steps = append(steps, step)
	}
	return send(t, m, gitActionPlanMsg{id: m.action.planID, steps: steps})
}

func TestLayoutFitsEverySize(t *testing.T) {
	var repos []model.Repo
	for i := range 60 {
		r := repo(fmt.Sprintf("repository-with-a-long-name-%02d", i), model.RepoStatus{Branch: "feature/some-long-branch", IsDirty: true, Staged: 12, Unstaged: 3, Untracked: 9, Ahead: 10, Behind: 20, LastCommit: time.Now()})
		if i%2 == 0 {
			r.VCS = model.JJ
		}
		repos = append(repos, r)
	}
	for _, size := range [][2]int{{200, 60}, {120, 40}, {80, 24}, {60, 24}} {
		m := ready(t, size[0], size[1], repos...)
		picking := m
		picking.pick.active, picking.workspace.group = true, "payments"
		for name, m := range map[string]Model{
			"home": m, "search": press(t, m, "/", "repo"), "bookmarks": press(t, m, "b", "B"),
			"actions": press(t, m, "a"), "branch": press(t, m, "a", "2"), "open": press(t, m, "enter"), "palette": press(t, m, "ctrl+p"),
			"shortcuts": press(t, m, "?"), "workspace": press(t, m, "w"),
			"details": send(t, press(t, m, "d"), detailsLoadedMsg{path: selectedPath(m), data: longDetails}),
			"plan":    blocked(t, m), "pick": picking,
		} {
			out := m.View().Content
			if w := lipgloss.Width(out); w > size[0] {
				t.Errorf("%s at %v is %d wide:\n%s", name, size, w, screen(m))
			}
			if h := lipgloss.Height(out); h > size[1] {
				t.Errorf("%s at %v is %d high:\n%s", name, size, h, screen(m))
			}
		}
	}
}

func TestMovingAcrossPages(t *testing.T) {
	var repos []model.Repo
	for i := range 40 {
		repos = append(repos, repo(fmt.Sprintf("r%02d", i), model.RepoStatus{}))
	}
	m := ready(t, 100, 24, repos...)
	for i := range 39 {
		if got, want := selected(t, m), fmt.Sprintf("r%02d", i); got != want {
			t.Fatalf("step %d highlights %s", i, got)
		}
		m = press(t, m, "down")
	}
	m = press(t, m, "down")
	if got := selected(t, m); got != "r39" {
		t.Fatalf("the end highlights %s", got)
	}
	for range 39 {
		m = press(t, m, "k")
	}
	if got := selected(t, m); got != "r00" {
		t.Fatalf("back at the start highlights %s", got)
	}
	// Resizing keeps the highlighted repository.
	m = press(t, m, "]")
	before := selected(t, m)
	if m = send(t, m, tea.WindowSizeMsg{Width: 90, Height: 40}); selected(t, m) != before {
		t.Fatalf("resize moved from %s to %s", before, selected(t, m))
	}
}

func TestBackgroundRefreshKeepsHighlightedRepo(t *testing.T) {
	m := ready(t, 100, 30, repo("a", model.RepoStatus{}), repo("b", model.RepoStatus{}), repo("c", model.RepoStatus{}))
	m = press(t, m, "down")
	m = send(t, m, statusRefreshMsg{gen: m.watch.gen, repos: []model.Repo{repo("c", model.RepoStatus{IsDirty: true})}})
	if m.sortedRepos[0].Name != "c" || selected(t, m) != "b" {
		t.Fatalf("first = %s, highlighted = %s", m.sortedRepos[0].Name, selected(t, m))
	}
	m = send(t, m, statusRefreshMsg{gen: m.watch.gen, gone: []string{"/repos/a"}})
	if len(m.repos) != 2 || selected(t, m) != "b" {
		t.Fatalf("deleted repo still listed: %v", m.repos)
	}
}

func TestLateResultsAreIgnored(t *testing.T) {
	m := ready(t, 100, 30, repo("a", model.RepoStatus{}))
	oldGen, oldSeq := m.watch.gen, m.scan.seq
	m = press(t, m, "r")
	if m.state != StateLoading {
		t.Fatal("r should rescan")
	}
	stale := repo("stale", model.RepoStatus{})
	m = send(t, m, scanCompleteMsg{seq: oldSeq, repos: []model.Repo{stale}},
		statusRefreshMsg{gen: oldGen, repos: []model.Repo{stale}}, watchEventMsg{gen: oldGen, err: errors.New("old")})
	if m.state != StateLoading {
		t.Fatal("a stale scan ended the loading screen")
	}
	m = send(t, m, scanCompleteMsg{seq: m.scan.seq, repos: []model.Repo{repo("new", model.RepoStatus{})}})
	if selected(t, m) != "new" {
		t.Fatalf("highlighted %s", selected(t, m))
	}
}

func TestCachedReposAreRefreshed(t *testing.T) {
	m := NewModel(&config.Config{})
	m = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	seq := m.scan.seq
	next, cmd := m.Update(scanCompleteMsg{seq: seq, repos: []model.Repo{repo("a", model.RepoStatus{})}, fromCache: true})
	m = next.(Model)
	if m.state != StateReady || cmd == nil || m.scan.seq == seq {
		t.Fatal("a cached list should show at once and start a fresh scan")
	}
	m = press(t, m, "a") // the user is already doing something
	m = send(t, m, scanCompleteMsg{seq: m.scan.seq, repos: []model.Repo{repo("a", model.RepoStatus{IsDirty: true})}})
	if m.state != StateGitAction || !m.repos[0].Status.IsDirty {
		t.Fatalf("state = %v, repos = %+v", m.state, m.repos)
	}
}

func TestRescanStaysInWorkspace(t *testing.T) {
	dir := testrepo.Dir(t)
	m := ready(t, 100, 30, repo("a", model.RepoStatus{}))
	m = press(t, m, "w")
	m.workspace.input.SetValue(dir)
	m = press(t, m, "enter")
	m = send(t, m, scanCompleteMsg{seq: m.scan.seq})
	mustContain(t, m, "No repositories found in")
	m = press(t, m, "r")
	if roots := m.scanOptions().Roots; len(roots) != 1 || roots[0] != dir {
		t.Fatalf("rescan uses %v", roots)
	}
}

func TestQuitWhileLoading(t *testing.T) {
	m := NewModel(&config.Config{})
	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := m.Update(key)
		if cmd == nil {
			t.Fatalf("%s does nothing while loading", key)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%s does not quit", key)
		}
	}
}

func TestAnyBranchNameCanBeTyped(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	for _, name := range []string{"develop", "release/1.2-jkl", "q34"} {
		m = press(t, m, "a", "3", name)
		if got := m.action.input.Value(); got != name || m.action.kind != vcs.CreateBranch {
			t.Fatalf("typed %q, got %q in %s", name, got, m.action.kind)
		}
		mustContain(t, m, "Runs: git switch -c "+name)
		m = press(t, m, "esc")
	}
	m = press(t, m, "ctrl+p", "bookmark")
	if got := m.palette.input.Value(); got != "bookmark" {
		t.Fatalf("palette got %q", got)
	}
	m = press(t, m, "esc", "enter", "jk")
	if got := m.open.input.Value(); got != "jk" {
		t.Fatalf("open menu got %q", got)
	}
	m = send(t, press(t, m, "esc", "a", "2"), tea.PasteMsg{Content: "feature/pasted"})
	if got := m.action.input.Value(); got != "feature/pasted" {
		t.Fatalf("paste gave %q", got)
	}
}

func TestSwitchNeedsAnExplicitBranch(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m = press(t, m, "a", "2")
	m = send(t, m, commonBranchesLoadedMsg{action: vcs.Merge, branches: []string{"wrong"}},
		commonBranchesLoadedMsg{action: vcs.Switch, branches: []string{"alpha", "beta"}})
	m = press(t, m, "enter")
	if m.action.run.active || m.action.err == "" {
		t.Fatal("enter without a name must not pick a branch")
	}
	m = press(t, m, "tab", "tab")
	if got := m.action.input.Value(); got != "beta" {
		t.Fatalf("tab twice gave %q", got)
	}
}

func TestSearchCancelRestoresPreviousQuery(t *testing.T) {
	m := ready(t, 100, 30, repo("api", model.RepoStatus{}), repo("web", model.RepoStatus{}))
	m = press(t, m, "/", "api", "enter")
	if len(m.sortedRepos) != 1 {
		t.Fatalf("search shows %d repos", len(m.sortedRepos))
	}
	m = press(t, m, "/", "zzz")
	mustContain(t, m, "No repositories match")
	m = press(t, m, "esc")
	if m.search.query != "api" || len(m.sortedRepos) != 1 {
		t.Fatalf("query = %q, %d repos", m.search.query, len(m.sortedRepos))
	}
	if m = press(t, m, "c"); len(m.sortedRepos) != 2 {
		t.Fatal("c should clear the search")
	}
}

func TestModalsReturnToBookmarks(t *testing.T) {
	cfg := &config.Config{ConfigPath: filepath.Join(t.TempDir(), "config.yml")}
	m := NewModel(cfg)
	m = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 30},
		scanCompleteMsg{seq: m.scan.seq, repos: []model.Repo{repo("a", model.RepoStatus{}), repo("b", model.RepoStatus{})}})
	m = press(t, m, "down", "b", "B")
	for _, key := range []string{"a", "?", "enter", "ctrl+p", "w", "/"} {
		m = press(t, m, key, "esc")
		if m.state != StateBookmarks || len(m.sortedRepos) != 1 || selected(t, m) != "b" {
			t.Fatalf("after %s: state %v, %d repos", key, m.state, len(m.sortedRepos))
		}
	}
	if m = press(t, m, "esc"); m.state != StateReady || len(m.sortedRepos) != 2 {
		t.Fatal("esc should leave the bookmarks")
	}
	reloaded, err := config.Load(cfg.ConfigPath)
	if err != nil || len(reloaded.Bookmarks) != 1 {
		t.Fatalf("bookmarks = %v, %v", reloaded.Bookmarks, err)
	}
}

// driver runs commands and feeds their messages back, like Bubble Tea does.
type driver struct {
	t    *testing.T
	m    Model
	msgs chan tea.Msg
}

func (d *driver) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				d.start(c)
			}
			return
		}
		d.msgs <- msg
	}()
}

func (d *driver) send(msg tea.Msg) {
	next, cmd := d.m.Update(msg)
	d.m = next.(Model)
	d.start(cmd)
}

func (d *driver) until(what string, done func(Model) bool) {
	d.t.Helper()
	deadline := time.After(10 * time.Second)
	for !done(d.m) {
		select {
		case msg := <-d.msgs:
			d.send(msg)
		case <-deadline:
			d.t.Fatalf("timed out waiting for %s:\n%s", what, screen(d.m))
		}
	}
}

func TestEndToEnd(t *testing.T) {
	testrepo.Setup(t)
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "one"))
	testrepo.Git(t, filepath.Join(root, "two"))
	d := &driver{t: t, m: NewModel(&config.Config{Roots: []string{root}}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.start(d.m.Init())
	d.until("the watcher", func(m Model) bool { return m.watch.watcher != nil })
	defer func() { d.m.stopWatching() }()
	mustContain(t, d.m, "✓ Found 2 repos")

	// A file change shows up by itself.
	testrepo.Write(t, filepath.Join(root, "two", "new"), "x")
	d.until("the new file", func(m Model) bool {
		return m.sortedRepos[0].Name == "two" && m.sortedRepos[0].Status.Untracked == 1
	})

	// Create a branch in both repositories, and see it without a rescan.
	d.m = press(t, d.m, "up", "space", "down", "space", "a", "3", "topic")
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.until("the new branch", func(m Model) bool {
		return !m.action.run.active && m.repos[0].Status.Branch == "topic" && m.repos[1].Status.Branch == "topic"
	})
	mustContain(t, d.m, "Success: 2   Failed: 0")
	mustContain(t, press(t, d.m, "ctrl+l"), "[one] OK", "[two] OK")

	// A standup from the palette opens the report.
	d.m = press(t, d.m, "esc", "ctrl+p", "standup")
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.until("the standup", func(m Model) bool { return m.state == StateActionLogs })
	mustContain(t, d.m, "first commit", "2/2 repos with activity")
}

func TestPollingFallback(t *testing.T) {
	jj := repo("jj", model.RepoStatus{})
	jj.VCS = model.JJ
	m := ready(t, 100, 30, repo("git", model.RepoStatus{}), jj)
	m = send(t, m, watchStartedMsg{gen: m.watch.gen, err: fswatch.ErrTooManyFiles})
	if !m.watch.polling {
		t.Fatal("expected polling")
	}
	mustContain(t, m, "polling")
	if m.watch.ticks = 1; len(m.pollPaths()) != 1 {
		t.Fatal("jj repos should be polled less often")
	}
	if m.watch.ticks = jjPollEvery; len(m.pollPaths()) != 2 {
		t.Fatal("jj repos should still be polled")
	}
	m = send(t, m, tea.BlurMsg{}, pollTickMsg{gen: m.watch.gen})
	if m.watch.running {
		t.Fatal("polling should pause while the terminal is in the background")
	}
	if m = send(t, m, tea.FocusMsg{}); !m.watch.running {
		t.Fatal("coming back should refresh")
	}
	m.watch.lastTook = 2 * time.Second
	if got := m.pollInterval(); got != 20*time.Second {
		t.Fatalf("slow refreshes should slow polling down, got %s", got)
	}
}

func TestEscDuringActionReleasesUIImmediately(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m = press(t, m, "a", "5", "enter")
	runner := m.action.run.runner
	if m = press(t, m, "esc"); runner.ctx.Err() == nil || m.action.run.active || !strings.Contains(m.statusMsg, "cancelled") {
		t.Fatalf("running=%v status=%q", m.action.run.active, m.statusMsg)
	}
}

func TestOpenMenuSuitsTheRepo(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m = press(t, m, "enter")
	mustContain(t, m, "Editor", "Dismiss")
	m = press(t, m, ":st")
	if got := m.filteredOpenRepoOptions()[0].command; !strings.HasPrefix(got, "git status") {
		t.Fatalf("git alias = %q", got)
	}
	m.open.repo.VCS = model.JJ
	if got := m.filteredOpenRepoOptions()[0].command; got != "jj status" {
		t.Fatalf("jj alias = %q", got)
	}
}

func TestFormatAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	for age, want := range map[time.Duration]string{
		30 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago",
		49 * time.Hour: "2d ago", 100 * 24 * time.Hour: "Mar 2026",
	} {
		if got := formatAge(now.Add(-age), now); got != want {
			t.Errorf("%s = %q, want %q", age, got, want)
		}
	}
	if got := formatAge(time.Time{}, now); got != "—" {
		t.Errorf("no commits = %q", got)
	}
}

func TestLogFilter(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m = send(t, m, standupReportMsg{summary: "s", lines: []string{
		"[api] /x/api", "  branch: main", "  commits:", "  + 1 Ann | fix login", "  + 2 Bob | docs", "",
		"[web] /x/web", "  commits:", "  + 3 Abe | style", "",
	}})
	if got := strings.Join(press(t, m, "login").filteredActionLogLines(), "/"); got != "[api] /x/api/  commits:/  + 1 Ann | fix login" {
		t.Fatalf("filter login: %s", got)
	}
	if got := len(press(t, m, "/x/api").filteredActionLogLines()); got != 5 {
		t.Fatalf("matching a header should keep its block, got %d lines", got)
	}
	m = press(t, m, "a")
	var authors []string
	for range 3 {
		m = press(t, m, "tab")
		authors = append(authors, m.logs.input.Value())
	}
	if got := strings.Join(authors, " "); got != "Ann Abe Ann" {
		t.Fatalf("tab cycles through %s", got)
	}
}

func TestTableFillsTheTerminal(t *testing.T) {
	var repos []model.Repo
	for i := range 87 {
		repos = append(repos, repo(fmt.Sprintf("r%02d", i), model.RepoStatus{Branch: "main"}))
	}
	for height := 24; height <= 70; height++ {
		m := ready(t, 200, height, repos...)
		view := m.View().Content
		if lines := lipgloss.Height(view); lines != height {
			t.Errorf("height %d: the view has %d lines", height, lines)
		}
		if rows := strings.Count(view, "Clean "); rows != m.pageSize {
			t.Errorf("height %d: %d rows shown on a page of %d", height, rows, m.pageSize)
		}
	}
}
