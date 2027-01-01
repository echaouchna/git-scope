package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/config"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/testrepo"
	"github.com/echaouchna/git-scope/internal/vcs"
)

func targetNames(m Model) string { return strings.Join(repoLabels(m.action.targets.repos), " ") }

// A refresh behind the modal used to change what enter would push.
func TestActionTargetsAreFrozen(t *testing.T) {
	dirty := model.RepoStatus{IsDirty: true, Unstaged: 1}
	for name, open := range map[string][]string{
		"highlighted": {"f", "a"}, "selected": {"f", "space", "a"}, "palette": {"f", "ctrl+p"},
	} {
		m := press(t, ready(t, 100, 40, repo("a", dirty), repo("b", dirty)), open...)
		// "a" is no longer dirty, which moves the highlight; then it is deleted.
		m = send(t, m, statusRefreshMsg{gen: m.watch.gen, repos: []model.Repo{repo("a", model.RepoStatus{})}},
			statusRefreshMsg{gen: m.watch.gen, gone: []string{"/repos/a"}})
		if selected(t, m) != "b" {
			t.Fatalf("%s: the highlight should have moved", name)
		}
		if name == "palette" {
			m = press(t, m, "fetch selected", "enter")
		}
		if got := targetNames(m); got != "a" {
			t.Errorf("%s: the action would run in %q", name, got)
		}
		mustContain(t, m, "Targets (1 ", "): a")
	}
}

func TestTargetLine(t *testing.T) {
	var repos []model.Repo
	for _, name := range []string{"first-service", "second-service", "third-service", "fourth-service", "fifth-service", "sixth-service"} {
		repos = append(repos, repo(name, model.RepoStatus{}))
	}
	twin := repo("first-service", model.RepoStatus{})
	twin.Path = "/other/first-service"
	m := ready(t, 100, 40, append(repos, twin)...)
	for range 7 {
		m = press(t, m, "space", "down")
	}
	mustContain(t, press(t, m, "a"), "Targets (7 selected): ", "other/first-service", "more")
}

func TestBlockedTargetsNeedAConfirmation(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}), repo("b", model.RepoStatus{}))
	m = press(t, m, "space", "down", "space", "a", "enter")
	if !m.action.planning || m.action.run.active {
		t.Fatal("enter should check the repositories first")
	}
	steps := []vcs.Step{{Repo: m.repos[0]}, {Repo: m.repos[1], Skip: "a merge is in progress"}}
	stale := send(t, m, gitActionPlanMsg{id: m.action.planID - 1, steps: steps[:1]})
	if stale.action.run.active {
		t.Fatal("a late check started the action")
	}
	m = send(t, m, gitActionPlanMsg{id: m.action.planID, steps: steps})
	if m.action.run.active {
		t.Fatal("it should ask before it skips a repository")
	}
	mustContain(t, m, "can't run in 1 of 2", "b: a merge is in progress", "Enter run it in the other 1")
	if other := press(t, m, "down"); other.action.plan != nil {
		t.Fatal("another action needs another check")
	}
	m = press(t, m, "enter")
	if !m.action.run.active || m.action.run.total != 1 || m.action.run.skipped != 1 {
		t.Fatalf("run = %+v", m.action.run)
	}
	m = press(t, ready(t, 100, 40, repo("a", model.RepoStatus{})), "a", "enter")
	m = send(t, m, gitActionPlanMsg{id: m.action.planID, steps: []vcs.Step{{Repo: m.repos[0], Skip: "no"}}})
	if m = press(t, m, "enter"); m.action.run.active {
		t.Fatal("nothing is left to run")
	}
}

// Commands run in process groups of their own, so they would outlive git-scope.
func TestQuitStopsTheRunningAction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook needs a POSIX shell")
	}
	root := testrepo.Dir(t)
	dir := filepath.Join(root, "one")
	testrepo.Git(t, dir)
	hook := filepath.Join(dir, ".git", "hooks", "post-checkout")
	testrepo.Write(t, hook, "#!/bin/sh\ntouch started\nsleep 2\ntouch finished\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	d := &driver{t: t, m: NewModel(&config.Config{Roots: []string{root}}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.start(d.m.Init())
	d.until("the scan", func(m Model) bool { return m.state == StateReady })
	d.m = press(t, d.m, "a", "3", "topic")
	d.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	d.until("the hook", func(m Model) bool {
		_, err := os.Stat(filepath.Join(dir, "started"))
		return err == nil && m.action.run.active
	})
	began := time.Now()
	d.m.shutdown()
	if took := time.Since(began); took > 1500*time.Millisecond {
		t.Fatalf("quitting waited %s for the action", took)
	}
	time.Sleep(2500*time.Millisecond - time.Since(began))
	if _, err := os.Stat(filepath.Join(dir, "finished")); err == nil {
		t.Fatal("the action went on after quitting")
	}
}

func TestDetails(t *testing.T) {
	root := testrepo.Dir(t)
	dir := filepath.Join(root, "one")
	testrepo.Git(t, dir)
	testrepo.Commit(t, dir, "g", "x", "bad \x1b[31mcolor")
	testrepo.Write(t, filepath.Join(dir, "file"), "changed")
	testrepo.Write(t, filepath.Join(dir, "new"), "x")
	d := &driver{t: t, m: NewModel(&config.Config{Roots: []string{root}}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 100, Height: 40})
	d.start(d.m.Init())
	d.until("the watcher", func(m Model) bool { return m.watch.watcher != nil })
	defer func() { d.m.stopWatching() }()
	d.send(tea.KeyPressMsg{Code: 'd', Text: "d"})
	d.until("the details", func(m Model) bool { return m.state == StateDetails && !m.details.loading })
	mustContain(t, d.m, "Changes (2)", " M file", "?? new", "first commit", "bad color", "Last fetch never")

	// They stay up to date while they are open.
	testrepo.Write(t, filepath.Join(dir, "newer"), "x")
	d.until("the new file", func(m Model) bool { return len(m.details.data.Files) == 3 })
	if m := press(t, d.m, "a"); targetNames(m) != "one" {
		t.Fatalf("actions are for %q", targetNames(m))
	}
	if m := press(t, d.m, "esc"); m.state != StateReady {
		t.Fatal("esc should go back")
	}
}

func TestNewClonesAreFound(t *testing.T) {
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "one"))
	d := &driver{t: t, m: NewModel(&config.Config{Roots: []string{root}}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.start(d.m.Init())
	d.until("the watcher", func(m Model) bool { return m.watch.watcher != nil })
	testrepo.Git(t, filepath.Join(root, "two"))
	d.send(tea.BlurMsg{})
	d.send(tea.FocusMsg{})
	d.until("the clone", func(m Model) bool { return len(m.repos) == 2 && m.watch.watcher != nil })
	defer func() { d.m.stopWatching() }()
	mustContain(t, d.m, "Found 1 new repos")
}

func TestPick(t *testing.T) {
	m := NewModel(&config.Config{})
	m.pick.active = true
	m = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 30},
		scanCompleteMsg{seq: m.scan.seq, repos: []model.Repo{repo("api", model.RepoStatus{}), repo("api-docs", model.RepoStatus{}), repo("web", model.RepoStatus{})}})
	mustContain(t, m, "Pick a repository", "Search")
	if got := press(t, m, "api", "down", "enter"); got.pick.path != "/repos/api-docs" {
		t.Fatalf("picked %q", got.pick.path)
	}
	if got := press(t, m, "nothing-like-this", "enter"); got.pick.path != "" {
		t.Fatalf("picked %q", got.pick.path)
	}
	next, cmd := press(t, m, "esc").Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if _, quit := cmd().(tea.QuitMsg); !quit || next.(Model).pick.path != "" {
		t.Fatal("esc should cancel")
	}
}

func TestGroups(t *testing.T) {
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "work", "api"))
	cfg := &config.Config{Roots: []string{"/repos"}, Groups: map[string][]string{"work": {filepath.Join(root, "wo*")}}}
	m := NewModel(cfg)
	m = send(t, m, tea.WindowSizeMsg{Width: 100, Height: 30}, scanCompleteMsg{seq: m.scan.seq, repos: []model.Repo{repo("a", model.RepoStatus{})}})
	m = press(t, m, "ctrl+p", "group work", "enter")
	if roots := m.scanOptions().Roots; len(roots) != 1 || roots[0] != filepath.Join(root, "work") {
		t.Fatalf("roots = %v", roots)
	}
	m = send(t, m, scanCompleteMsg{seq: m.scan.seq})
	mustContain(t, m, "group: work")
	m = press(t, m, "ctrl+p", "return configured", "enter")
	if roots := m.scanOptions().Roots; roots[0] != "/repos" {
		t.Fatalf("roots = %v", roots)
	}
}

func BenchmarkLargeList(b *testing.B) {
	var repos []model.Repo
	for i := range 2000 {
		repos = append(repos, repo(strings.Repeat("x", i%20)+"repo", model.RepoStatus{IsDirty: i%3 == 0, Ahead: i % 2}))
	}
	m := NewModel(&config.Config{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	next, _ = next.Update(scanCompleteMsg{seq: m.scan.seq, repos: repos})
	m = next.(Model)
	for b.Loop() {
		m.refreshTable()
		_ = m.View()
	}
}

func TestLogsDuringTheCheckCancelIt(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m.logs.lines = []string{"[a] OK"}
	m = press(t, m, "a", "enter")
	id := m.action.planID
	m = press(t, m, "ctrl+l")
	m = send(t, m, gitActionPlanMsg{id: id, steps: []vcs.Step{{Repo: m.repos[0]}}})
	m = press(t, m, "esc")
	if m.state != StateGitAction || m.action.planning || m.action.run.active {
		t.Fatalf("state %v, planning %v, running %v", m.state, m.action.planning, m.action.run.active)
	}
	// Branches that arrive behind the logs are not lost either.
	m = press(t, m, "2", "ctrl+l")
	m = send(t, m, commonBranchesLoadedMsg{action: vcs.Switch, branches: []string{"topic"}})
	if m = press(t, m, "esc"); m.action.loadingBranches || len(m.action.branches) != 1 {
		t.Fatal("still loading the branches")
	}
}

func TestPlanIgnoresTheHiddenField(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{}))
	m = press(t, m, "a", "3", "topic", "enter")
	m = send(t, m, gitActionPlanMsg{id: m.action.planID, steps: []vcs.Step{{Repo: m.repos[0], Skip: "no"}}})
	m = send(t, press(t, m, "xyz", "tab"), tea.PasteMsg{Content: "pasted"})
	if m.action.plan == nil || m.action.input.Value() != "topic" {
		t.Fatalf("plan %v, field %q", m.action.plan, m.action.input.Value())
	}
}

func TestBranchChangedBehindTheModal(t *testing.T) {
	m := press(t, ready(t, 100, 40, repo("a", model.RepoStatus{})), "a")
	m = send(t, m, statusRefreshMsg{gen: m.watch.gen, repos: []model.Repo{repo("a", model.RepoStatus{Branch: "other"})}})
	if m = press(t, m, "enter"); m.action.planning {
		t.Fatal("the action was chosen for another branch")
	}
	mustContain(t, m, "a is on other now")
	if m = press(t, m, "enter"); !m.action.planning {
		t.Fatal("the second enter should run it")
	}
}

func TestPushShowsWhatStaysUnpushed(t *testing.T) {
	m := ready(t, 100, 40, repo("a", model.RepoStatus{UnpushedBranches: []string{"forgotten"}}))
	mustContain(t, press(t, m, "a", "6"), "Not: a (forgotten)")
	if strings.Contains(screen(press(t, m, "a", "5")), "forgotten") {
		t.Fatal("this is only about pushing")
	}
}

func TestTargetsThatFitAreNotShortened(t *testing.T) {
	m := ready(t, 100, 40)
	long := strings.Repeat("x", 45)
	m.action.targets = actionTargets{[]model.Repo{repo("alpha", model.RepoStatus{}), repo(long, model.RepoStatus{})}, "selected"}
	if got := m.gitActionTargetLine(); strings.Contains(got, "more") || !strings.Contains(got, long) {
		t.Fatalf("got %q", got)
	}
}

func TestOneOffDiscoveryDoesNotRepeat(t *testing.T) {
	m := send(t, ready(t, 100, 40, repo("a", model.RepoStatus{})), tea.BlurMsg{})
	if _, cmd := m.Update(discoverTickMsg{seq: m.scan.seq, once: true}); cmd != nil {
		t.Fatal("it started another timer")
	}
	if _, cmd := m.Update(discoverTickMsg{seq: m.scan.seq}); cmd == nil {
		t.Fatal("the regular timer should go on")
	}
}

func TestGroupPatternsFindNewDirectories(t *testing.T) {
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "one"))
	cfg := &config.Config{Roots: []string{"/repos"}, Groups: map[string][]string{"work": {filepath.Join(root, "*")}}}
	d := &driver{t: t, m: newModel(cfg, Options{Group: "work"}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	d.start(d.m.Init())
	d.until("the watcher", func(m Model) bool { return m.watch.watcher != nil && len(m.repos) == 1 })
	testrepo.Git(t, filepath.Join(root, "two"))
	d.send(tea.FocusMsg{})
	d.until("the clone", func(m Model) bool { return len(m.repos) == 2 && m.watch.watcher != nil })
	defer func() { d.m.stopWatching() }()
	d.m = press(t, d.m, "ctrl+p", "return configured", "enter")
	if roots := d.m.scanOptions().Roots; len(roots) != 1 || roots[0] != "/repos" {
		t.Fatalf("roots = %v", roots)
	}
}

func TestMissingRootIsReported(t *testing.T) {
	root := testrepo.Dir(t)
	testrepo.Git(t, filepath.Join(root, "one"))
	d := &driver{t: t, m: NewModel(&config.Config{Roots: []string{root, filepath.Join(root, "gone")}}), msgs: make(chan tea.Msg, 100)}
	d.send(tea.WindowSizeMsg{Width: 200, Height: 40})
	d.start(d.m.Init())
	d.until("the scan", func(m Model) bool { return m.state == StateReady })
	defer func() { d.m.stopWatching() }()
	mustContain(t, d.m, "the list is incomplete")
}
