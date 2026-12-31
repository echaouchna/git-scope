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
	"mvdan.cc/sh/v3/shell"
)

const openRepoCmdPrefix = ":"

type openRepoOption struct {
	label  string
	helper string
	// Either a program with arguments, or a command line for the shell.
	argv    []string
	command string
	dismiss bool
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
			{label: ":pull", helper: "fetch and rebase on trunk", command: "jj git fetch --all-remotes && jj rebase --branch @ --onto 'trunk()'"},
			{label: ":lg", helper: "recent commits", command: "jj log --limit 20"},
			{label: ":undo", helper: "undo the last jj operation", command: "jj undo"},
		}
	}
	return append(aliases, openRepoOption{label: ":sh", helper: "open an interactive shell", argv: []string{userShellBinary()}})
}

// openRepoOptions lists the tools that are installed and suit the repository.
func (m Model) openRepoOptions() []openRepoOption {
	var opts []openRepoOption
	editor, err := shell.Fields(m.cfg.Editor, nil)
	if err == nil && len(editor) > 0 {
		opts = append(opts, openRepoOption{
			label:  "Editor",
			helper: m.cfg.Editor,
			argv:   append(editor, m.openRepo.Path),
		})
	}
	_, hasGit := vcs.GitDir(m.openRepo.Path)
	for _, tool := range openRepoTools {
		if (tool.kind == gitTool && !hasGit) || (tool.kind == jjTool && m.openRepo.VCS != model.JJ) {
			continue
		}
		if m.openRepoInstalled[tool.argv[0]] {
			opts = append(opts, openRepoOption{label: tool.label, argv: tool.argv})
		}
	}
	return append(opts, openRepoOption{label: "Dismiss", dismiss: true})
}

func (m Model) filteredOpenRepoOptions() []openRepoOption {
	query := strings.ToLower(strings.TrimSpace(m.openRepoInput.Value()))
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
	for _, alias := range openRepoAliases(m.openRepo.VCS) {
		if strings.Contains(alias.label, query) {
			options = append(options, alias)
		}
	}
	for _, bin := range m.openRepoBinaries {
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
	m.openRepo = repo
	if m.openRepoInstalled == nil {
		m.openRepoBinaries = listAvailableBinaries()
		m.openRepoInstalled = map[string]bool{}
		for _, tool := range openRepoTools {
			_, err := exec.LookPath(tool.argv[0])
			m.openRepoInstalled[tool.argv[0]] = err == nil
		}
	}
	m.openRepoList = listCursor{}
	m.openRepoInput.SetValue("")
	m.openRepoInput.Focus()
}

func (m *Model) exitOpenRepoMode() {
	m.state = m.homeState()
	m.openRepoInput.Blur()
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
	if m.openRepoList.handleKey(key, len(opts), m.openRepoVisibleRows()) {
		return m, nil
	}
	var cmd tea.Cmd
	m.openRepoInput, cmd = m.openRepoInput.Update(msg)
	m.openRepoList = listCursor{}
	return m, cmd
}

func (m Model) handleOpenRepoEnter(opts []openRepoOption) (tea.Model, tea.Cmd) {
	if m.openRepoList.index < len(opts) {
		return m.runOpenRepoOption(opts[m.openRepoList.index])
	}
	command, ok := strings.CutPrefix(strings.TrimSpace(m.openRepoInput.Value()), openRepoCmdPrefix)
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
	argv := opt.argv
	if opt.command != "" {
		// Wait for a key, or the output would vanish as soon as it is printed.
		argv = []string{"sh", "-c", opt.command + `; status=$?; printf '\n[exit %s] press enter to return ' "$status"; read -r _`}
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		m.statusMsg = fmt.Sprintf("❌ %s not found in PATH", argv[0])
		return m, nil
	}
	m.statusMsg = fmt.Sprintf("Opening %s with %s...", m.openRepo.Name, opt.label)
	cmd := exec.Command(bin, argv[1:]...)
	cmd.Dir = m.openRepo.Path
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg { return editorClosedMsg{err: err} })
}

func userShellBinary() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		return sh
	}
	return "sh"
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
			if err != nil || info.IsDir() || info.Mode()&0o111 == 0 || seen[entry.Name()] {
				continue
			}
			seen[entry.Name()] = true
			bins = append(bins, entry.Name())
		}
	}
	sort.Strings(bins)
	return bins
}
