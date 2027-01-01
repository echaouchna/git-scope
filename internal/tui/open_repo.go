package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

const openRepoCmdPrefix = ":"

type openRepoOption struct {
	label  string
	helper string
	// Either a program with arguments, or a command line for the shell.
	argv    []string
	command string
	// repoOnly tools must not fall back to a repository around a broken one.
	repoOnly bool
	dismiss  bool
}

type toolKind int

const (
	anyTool toolKind = iota
	gitTool          // needs a .git directory
	jjTool           // needs a jj repository
)

var openRepoTools = []struct {
	label string
	argv  []string
	kind  toolKind
}{
	{"Neovim", []string{"nvim"}, anyTool},
	{"jjui", []string{"jjui"}, jjTool},
	{"lazyjj", []string{"lazyjj"}, jjTool},
	{"lazygit", []string{"lazygit"}, gitTool},
	{"GitUI", []string{"gitui"}, gitTool},
	{"Tig", []string{"tig"}, gitTool},
	{"Tig (--all)", []string{"tig", "--all"}, gitTool},
	{"VS Code", []string{"code", "."}, anyTool},
}

func openRepoAliases(kind model.VCS) []openRepoOption {
	aliases := []openRepoOption{
		{label: ":st", helper: "status", command: "git status --short --branch"},
		{label: ":fetch", helper: "fetch all remotes", command: "git fetch --all --prune"},
		{label: ":pull", helper: "pull with rebase", command: "git pull --rebase"},
		{label: ":lg", helper: "recent commits", command: "git log --oneline --decorate -20"},
	}
	if kind == model.JJ {
		aliases = []openRepoOption{
			{label: ":st", helper: "status", command: "jj status"},
			{label: ":fetch", helper: "fetch all remotes", command: "jj git fetch --all-remotes"},
			{label: ":pull", helper: "fetch and rebase on trunk", command: "jj git fetch --all-remotes && jj rebase --branch @ --onto \"trunk()\""},
			{label: ":lg", helper: "recent commits", command: "jj log --limit 20"},
			{label: ":undo", helper: "undo the last jj operation", command: "jj undo"},
		}
	}
	return append(aliases, openRepoOption{label: ":sh", helper: "open an interactive shell", argv: []string{userShellBinary()}})
}

// openRepoOptions lists the tools that are installed and suit the repository.
func (m Model) openRepoOptions() []openRepoOption {
	var opts []openRepoOption
	editor, err := editorFields(m.cfg.Editor)
	if err == nil && len(editor) > 0 {
		opts = append(opts, openRepoOption{
			label:  "Editor",
			helper: m.cfg.Editor,
			argv:   append(editor, m.open.repo.Path),
		})
	}
	_, hasGit := vcs.GitDir(m.open.repo.Path)
	for _, tool := range openRepoTools {
		if (tool.kind == gitTool && !hasGit) || (tool.kind == jjTool && m.open.repo.VCS != model.JJ) {
			continue
		}
		if m.open.installed[tool.argv[0]] {
			opts = append(opts, openRepoOption{label: tool.label, argv: tool.argv, repoOnly: tool.kind != anyTool})
		}
	}
	return append(opts, openRepoOption{label: "Dismiss", dismiss: true})
}

func (m Model) filteredOpenRepoOptions() []openRepoOption {
	query := strings.ToLower(strings.TrimSpace(m.open.input.Value()))
	if command, ok := strings.CutPrefix(query, openRepoCmdPrefix); ok {
		return m.openRepoCommandOptions(strings.TrimSpace(command))
	}
	var filtered []openRepoOption
	for _, opt := range m.openRepoOptions() {
		if strings.Contains(strings.ToLower(opt.label+" "+opt.helper), query) {
			filtered = append(filtered, opt)
		}
	}
	return filtered
}

func (m Model) openRepoCommandOptions(query string) []openRepoOption {
	var options []openRepoOption
	for _, alias := range openRepoAliases(m.open.repo.VCS) {
		if strings.Contains(alias.label, query) {
			options = append(options, alias)
		}
	}
	for _, bin := range m.open.binaries {
		if strings.Contains(strings.ToLower(bin), query) {
			options = append(options, openRepoOption{label: ":" + bin, helper: "run binary from PATH", argv: []string{bin}})
		}
	}
	return options
}

func (m Model) openRepoVisibleRows() int {
	return m.modalRows(11, 8)
}

func (m *Model) enterOpenRepoMode(repo model.Repo) {
	m.state = StateOpenRepo
	m.open.repo = repo
	if m.open.installed == nil {
		m.open.binaries = listAvailableBinaries()
		m.open.installed = map[string]bool{}
		for _, tool := range openRepoTools {
			_, err := exec.LookPath(tool.argv[0])
			m.open.installed[tool.argv[0]] = err == nil
		}
	}
	m.open.list = listCursor{}
	m.open.input.SetValue("")
	m.open.input.Focus()
}

func (m *Model) exitOpenRepoMode() {
	m.state = m.homeState()
	m.open.input.Blur()
}

func (m Model) handleOpenRepoMode(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	opts := m.filteredOpenRepoOptions()
	key := msg.String()
	switch key {
	case "esc":
		m.exitOpenRepoMode()
		return m, nil
	case "enter":
		return m.handleOpenRepoEnter(opts)
	}
	if m.open.list.handleKey(key, len(opts), m.openRepoVisibleRows()) {
		return m, nil
	}
	var cmd tea.Cmd
	m.open.input, cmd = m.open.input.Update(msg)
	m.open.list = listCursor{}
	return m, cmd
}

func (m Model) handleOpenRepoEnter(opts []openRepoOption) (tea.Model, tea.Cmd) {
	if m.open.list.index < len(opts) {
		return m.runOpenRepoOption(opts[m.open.list.index])
	}
	command, ok := strings.CutPrefix(strings.TrimSpace(m.open.input.Value()), openRepoCmdPrefix)
	if command = strings.TrimSpace(command); !ok || command == "" {
		m.statusMsg = "No matching options. Use ':<command>' to run a shell command."
		return m, nil
	}
	return m.runOpenRepoOption(openRepoOption{label: command, command: command})
}

func (m Model) runOpenRepoOption(opt openRepoOption) (tea.Model, tea.Cmd) {
	m.exitOpenRepoMode()
	if opt.dismiss {
		return m, nil
	}
	var cmd *exec.Cmd
	if opt.command != "" {
		// It waits for a key, or the output would vanish as soon as it is printed.
		cmd = shellCommand(opt.command)
	} else {
		cmd = exec.Command(opt.argv[0], opt.argv[1:]...)
	}
	if cmd.Err != nil {
		m.statusMsg = fmt.Sprintf("❌ %s not found in PATH", cmd.Args[0])
		return m, nil
	}
	m.statusMsg = fmt.Sprintf("Opening %s with %s...", m.open.repo.Name, opt.label)
	cmd.Dir = m.open.repo.Path
	if opt.command != "" || opt.repoOnly {
		cmd.Env = vcs.Env(cmd.Dir)
	}
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return editorClosedMsg{err: err} })
}

func listAvailableBinaries() []string {
	seen := map[string]bool{}
	var bins []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			// Stat follows symlinks, which is how Homebrew installs programs.
			info, err := os.Stat(filepath.Join(dir, entry.Name()))
			if err != nil || info.IsDir() || !isExecutable(info) || seen[entry.Name()] {
				continue
			}
			seen[entry.Name()] = true
			bins = append(bins, entry.Name())
		}
	}
	sort.Strings(bins)
	return bins
}
