# git-scope

> **A fast TUI dashboard to view the status of all your git and [jj](https://github.com/jj-vcs/jj) repositories in one place.** Stop the `cd` -> `git status` loop.

[![Go Report Card](https://goreportcard.com/badge/github.com/echaouchna/git-scope)](https://goreportcard.com/report/github.com/echaouchna/git-scope)
[![GitHub Release](https://img.shields.io/github/v/release/echaouchna/git-scope?color=8B5CF6)](https://github.com/echaouchna/git-scope/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![GitHub stars](https://img.shields.io/github/stars/echaouchna/git-scope)](https://github.com/echaouchna/git-scope/stargazers)

---

## 🛡️ Trust & Safety

git-scope is designed to be safe to run frequently and safe to recommend.

- **Safe by default** — dashboard mode is read-only; write actions are explicit commands
- **Local-first** — no telemetry, no accounts, and no network access unless you run fetch, pull or push
- **Predictable** — no background services or daemons
- **Conservative scope** — focused on visibility, not automation

These choices make git-scope suitable for daily use and work environments where reliability and transparency matter.

---

## ⚡ Installation

Get started in seconds.

### Homebrew (macOS/Linux)
```bash
brew tap echaouchna/homebrew-tap && brew install --cask git-scope
```
### Update
```bash
brew upgrade --cask git-scope
```

### From Source (Windows)

```bash
go install github.com/echaouchna/git-scope/cmd/git-scope@latest
```

*If you find this useful, please consider giving it a ⭐ star to help others find it\!*

-----

## 🚀 Usage

Simply run it in any directory containing your projects:

```bash
git-scope
```

#### Commands
```bash
git-scope                       # Open the dashboard
git-scope ~/code ~/work         # Open it for specific directories
git-scope status                # List repos that need attention (--all for every repo)
git-scope scan                  # Print repos as JSON
git-scope scan-all              # Scan your whole home directory
git-scope standup               # Summarise recent work (default: 24h, all branches)
git-scope standup 3d --current-branch
git-scope standup 3d --author "Jane Doe"
git-scope standup --format markdown   # Or json, to paste or process it
git-scope pick                  # Choose a repo and print its path
git-scope init                  # Create the config file interactively
git-scope issue                 # Open the GitHub issues page
git-scope help                  # Show all commands and options
```

These act on every repository found:

| Command | git | jj |
| :--- | :--- | :--- |
| `fetch` | `git fetch --all --prune` | `jj git fetch --all-remotes` |
| `pull-rebase` | `git pull --rebase` | `jj git fetch --all-remotes`, then `jj rebase` onto `trunk()` |
| `push` | `git push` | `jj git push` |
| `switch main` | `git switch main` | `jj new` on the bookmark |
| `create-branch feat/x` | `git switch -c feat/x` | `jj bookmark create feat/x` on `@` |
| `merge-no-ff feat/x` | `git merge --no-ff feat/x` | `jj new` with both parents |

All of them except `fetch` list what will run and ask first. Options:

- `--dry-run` (`-n`): only show what would run.
- `--yes` (`-y`): don't ask. **Scripts need this.**
- `--jobs N` (`-j`): how many repositories to process at once.
- `--interactive` (`-i`): one at a time, so that git or ssh can ask for a password.

Every repository is checked first. Where the action can't work, for example because a merge is unfinished or the branch doesn't exist, it is skipped with the reason, and the command ends with an error.

#### Choose repositories

These work with the dashboard and every command above except `scan-all`, `init`, `issue` and `help`:

```bash
git-scope --group payments                    # A group from the config file
git-scope status --group payments
git-scope push --filter "is:ahead -is:dirty"  # Those that match
```

The same filters work in the search (`/`). All terms must match:

| Term | Matches |
| :--- | :--- |
| `is:dirty` | Also `clean`, `ahead`, `behind`, `unpushed`, `conflict`, `error`, `attention`, `stashed`, `worktree` |
| `branch:feat/*` | The branch; also `name:`, `path:` and `vcs:`. Without `*`, any part of it |
| `-is:dirty` | A leading `-` excludes |
| `api` | Name, branch, path or VCS |

#### Jump to a repository

`git-scope pick` opens the dashboard as a chooser. For your `.bashrc` or `.zshrc`:

```bash
gs() { local dir; dir="$(git-scope pick "$@")" && cd "$dir"; }
```

For fish:

```fish
function gs; set -l dir (git-scope pick $argv); and cd $dir; end
```

*By default, it recursively scans the current directory. You can configure permanent root paths later.*

-----

## 🆚 git-scope vs. lazygit


  * **git-scope** is for your **workspace** (bird's-eye view).
  * **lazygit** is for a specific **repository** (deep dive).

| Feature | **git-scope** | **lazygit** |
| :--- | :--- | :--- |
| **Scope** | **All repos at once** | One repo at a time |
| **Primary Goal** | Find what needs attention | Stage/Commit/Diff |
| **Search** | Find repo by name/branch | ❌ |
| **Integration** | Press `Enter` to open editor | Press `Enter` to stage files |
| **Performance** | \~10ms startup (cached) | Slower on large monorepos |

-----

## ✨ Features

  * **📁 Workspace Switch** — Switch root directories without quitting (`w`). Supports `~`, relative paths, and **symlinks**.
  * **🔍 Fast Search** — Find repos by name or branch (`/`).
  * **🥋 git and jj** — Both kinds of repository side by side, including colocated ones, linked worktrees and jj workspaces.
  * **🚦 Most Urgent First** — Errors, conflicts and unfinished merges or rebases come first, then uncommitted changes, then commits to push or pull.
  * **🔦 Forgotten Work** — Finds commits that are on no remote, even on branches without an upstream or ones you switched away from.
  * **🔬 Details** — Changed files, recent commits and the last fetch of a repo, without leaving the dashboard (`d`).
  * **🗂️ Groups** — Name sets of repos and use them everywhere (`--group`, or `Ctrl+P`).
  * **🛡️ Filters** — Show only dirty, clean or unpushed repos, or everything that needs attention (`f`).
  * **📄 Pagination** — Navigate large repo lists with page-by-page browsing (`[` / `]`). A page fills the terminal, and moving past the last row turns the page.
  * **🚀 Open Project Menu** — Open the selected repo with your editor, Neovim, lazygit, GitUI, Tig, jjui, lazyjj or VS Code (shown only when installed and suited to the repo).
  * **🔎 Searchable Open Menu** — Open options can be filtered by typing and are scrollable (`↑/↓`, `PgUp/PgDn`).
  * **☑ Selection Workflow** — Select/deselect repos inline (`Space`), with select/deselect-all (`Ctrl+A`) for filtered results.
  * **⚙️ In-TUI Git Actions** — Pull, switch, create branch, merge, fetch and push, with a preview of the commands and branch autocomplete (`a`).
  * **📦 Batch Actions** — Run actions on selected repos; if none are selected, runs on the highlighted repo. Repos where it can't work are listed before anything changes.
  * **🌿 Common Branch Suggestions** — For `switch` (and merge suggestions), branch autocomplete only suggests branches common across targets.
  * **📜 Action Logs On Demand** — Logs are available through the `l` shortcut from the dashboard or Git Actions modal.
  * **👀 Background File Watcher** — Only the repos that changed are refreshed, usually within 100 ms, and new clones show up by themselves. On macOS, repos with too many files to watch are polled instead.
  * **⚡ Blazing Fast** — The last known state shows at once while a fresh scan runs in the background.
  * **📊 Dashboard Stats** — See branch, commits to push (`↑`) and pull (`↓`), changed files, stashes and the age of the last commit.
  * **🔗 Symlink Support** — Symlinked directories resolve transparently (great for Codespaces/devcontainers).

-----

## 🔦 Commits to push

- `↑` counts commits that the upstream of the checked-out branch doesn't have. Without an upstream, or if it was deleted, it counts those that are on no remote.
- `⇡` counts the *other* local branches with commits that are on no remote.
- Other branches whose upstream was deleted were usually merged by squashing. They are listed as "Merged?" in the details (`d`), and don't count as needing attention.
- `push` only pushes what is checked out. It lists the branches that stay unpushed; switch to one, or use `git push <remote> <branch>`, to publish it.
- Repositories without a remote have nothing to push to, so none of this applies to them.

What counts is what you last fetched, so the details also show when that was.

-----

## 🥋 jj (Jujutsu) support

Repositories with a `.jj` directory are read with `jj`, whether or not they are colocated with git. If `jj` isn't installed, colocated ones are shown as git repositories.

- **Branch** is the nearest bookmark at or below the working copy, or the change ID if there is none.
- **Modified** counts the files changed in the working-copy commit (`@`); jj has no staging area.
- **`↑`** counts commits that are on no remote. **`↓`** counts commits that the bookmark has on the remote and you don't.
- **Reading status never adds to your operation log.** This needs a jj version with `--no-integrate-operation` (tested with 0.48). With older versions, file changes show up only after your next `jj` command.

Reading a repo with uncommitted changes leaves small unreferenced objects behind, which `jj util gc` removes.

-----

## 🎯 Use Cases

git-scope excels in environments where multi-repo complexity is a daily burden:

*   **Microservices Management** — Quickly verify if all your services are on the correct branch and have no unpushed changes.
*   **OSS Contribution Tracking** — Keep tabs on various upstream forks and personal branches in one view.
*   **Infrastructure as Code (IaC)** — Monitor multiple Terraform/CloudFormation repos for configuration drift or uncommitted edits.
*   **Context Recovery** — Instantly see where you left off after a weekend or a holiday without running `git status` 20 times.

-----

## 🏆 The git-scope Advantage

While many Git tools focus on the *micro* (committing, staging, diffing), git-scope is built for the *macro*.

Typical git workflows involve "tunnel vision"—working deep inside one repository. git-scope provides the "command center" view. It is **local-first** and **blazing fast** (<10ms), with optional explicit batch git commands when you want to take action across repositories.

-----

## ⌨️ Keyboard Shortcuts

| Key | Action |
| :--- | :--- |
| `w` | **Switch Workspace** (with Tab completion) |
| `/` | **Search** repositories (name, branch, path, `git` or `jj`) |
| `f` | **Filter** (Cycle: All / Dirty / Clean / Needs attention / Unpushed) |
| `s` | Cycle **Sort** Mode |
| `1`–`4` | Sort by: Most urgent / Name / Branch / Recent |
| `b` / `B` | Toggle **bookmark** / open bookmarks |
| `Space` | Select/Deselect current repo |
| `Ctrl+A` | Select/Deselect all filtered repos |
| `[` / `]` or `PgUp` / `PgDn` | **Page Navigation** (Previous / Next) |
| `Enter` | **Open Project Menu** |
| `d` | Show **Details** of the repo |
| `a` | Open the **Actions** modal (supports batch run) |
| `l` | Open **Last Action Logs** (`Ctrl+L` in the actions modal) |
| `Ctrl+P` | Open **Command Palette** (search + run commands) |
| `?` | Show **All Shortcuts** overlay |
| `c` | **Clear** search & filters |
| `r` | **Rescan** directories |
| `q` | Quit |

-----

## ⚙️ Configuration

Edit workspace location and code editor of your choice in `~/.config/git-scope/config.yml` (or under `$XDG_CONFIG_HOME`, or wherever `-config` points):


```yaml
# ~/.config/git-scope/config.yml
roots:
  - ~/code
  - ~/work/microservices
  - ~/personal/experiments

ignore:
  - node_modules
  - glob:*.cache
  - path:vendor/github.com
  - regex:^tmp-
  - .venv
  - dist
  - .terraform

editor: code # any executable command available in PATH

includeSubmodules: false # list git submodules as separate repos

groups: # git-scope --group payments
  payments:
    - ~/work/payment-api
    - ~/work/payment-worker
  personal:
    - ~/personal/* # every directory in it
```

Notes:
- `ignore` supports explicit rule types and defaults to exact name matching:
- `node_modules` or `exact:node_modules` -> exact directory-name match.
- `glob:*.cache` -> directory-name glob match.
- `path:vendor/github.com` -> root-relative path/subtree match.
- `regex:^tmp-` or `/^tmp-/` -> regular expression match.
- Invalid regex rules are ignored safely.
- System and tool directories, such as `~/Library`, `.cache`, `.cargo`, `.vscode` and cloud-sync folders, are always skipped. To scan one, make it (or a directory inside it) a root.
- Linked worktrees and jj workspaces are always listed. Batch actions include them.
- The dashboard creates this file if it is missing; other commands only read it. A file given with `-config` must exist; create it with `git-scope -config <path> init`.
- Paths may use `~` and variables such as `$HOME`. A variable that isn't set is an error.
- If a root is missing, for example on a disk that isn't mounted, reports print a warning and commands that act refuse to run.
- Every path or pattern of a group must match a directory, so that a typo doesn't leave a repo out.
- `standup` checks recent commits across all local branches by default; add `--current-branch` to limit to current branch only.
- `standup` supports `--author "<name>"` to filter commit output to a specific contributor.
- Use `Ctrl+P` (Command Palette) and run `Standup (..., all branches)` by default, or choose `current branch` variants.
- Command Palette also autocompletes `Standup ... by <author>` entries from active users (last 24h, all branches).
- In the open-project menu: type to filter options, use `↑/↓` and `PgUp/PgDn` to scroll, `Enter` to run.

-----

## 💡 Why I Built This

I work across dozens of small repositories—microservices, dotfiles, and side projects. I kept forgetting which repos had uncommitted changes or unpushed commits.

My mornings used to look like this:

```bash
cd repo-1 && git status
cd ../repo-2 && git status
# ... repeat for 20 repos
```

I built `git-scope` to solve the **"Multi-Repo Blindness"** problem. It gives me a single screen to see what is dirty, what is ahead/behind, and where I left off yesterday.

-----

## 🗺️ Roadmap

Ideas for what comes next:

  - [ ] Overview of a branch across repositories
  - [ ] Optional pull request and CI status from GitHub and GitLab, off by default
  - [ ] Animated demo in this README

What is done is in the [changelog](CHANGELOG.md).

## ❓ FAQ

### How do you manage multiple Git repositories locally?

git-scope provides a fast terminal dashboard that shows the status of many local Git repositories at once. It helps developers regain context across projects without switching directories or running commands repeatedly.

### What problem does git-scope solve?

git-scope reduces context switching when working across many Git repositories, such as microservices, tools, or configuration repos. It gives a single overview of repository state so developers can quickly see what needs attention.

### Is git-scope safe to use at work?

Yes. git-scope has no telemetry, uses the network only when you fetch, pull or push, and the dashboard only reads. Write operations are only executed when you explicitly run action commands.

### Does git-scope replace git commands?

Not entirely. The TUI focuses on visibility and orientation, and there are optional batch commands for `fetch`, `pull --rebase`, `push`, `switch`, `create-branch`, and `merge --no-ff`.

### Is git-scope suitable for monorepos?

git-scope is designed for multi-repo (polyrepo) workflows. It is not intended to manage monorepos.

### What platforms does git-scope support?

git-scope runs on macOS, Linux, and Windows.

### How does Homebrew publishing work?

Releases are built with GoReleaser and the formula is published to `echaouchna/homebrew-tap`.

### How is git-scope different from other git TUIs?

Most git TUIs focus on interacting with a single repository. git-scope focuses on visibility across many repositories with optional explicit multi-repo actions.

---

## 📄 License

MIT © [echaouchna](https://github.com/echaouchna)

---

## 🙏 Acknowledgements

Built with these amazing open-source projects:

- [Bubble Tea](https://github.com/charmbracelet/bubbletea) — The TUI framework
- [Lip Gloss](https://github.com/charmbracelet/lipgloss) — Style definitions
- [Bubbles](https://github.com/charmbracelet/bubbles) — TUI components (table, spinner, text input)

---

## ⭐ Star History

<a href="https://star-history.com/#echaouchna/git-scope&Date">
 <picture>
   <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=echaouchna/git-scope&type=Date&theme=dark" />
   <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=echaouchna/git-scope&type=Date" />
   <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=echaouchna/git-scope&type=Date" />
 </picture>
</a>

---

## 👥 Contributors

<a href="https://github.com/echaouchna/git-scope/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=echaouchna/git-scope" />
</a>

Made with [contrib.rocks](https://contrib.rocks).
