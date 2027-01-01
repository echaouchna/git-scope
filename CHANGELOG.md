# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.6.0] - Unreleased

### Added
- Unpublished work is found: commits on a branch without an upstream or on a detached HEAD count as commits to push (`↑`), and `⇡` counts other branches with commits that no remote has. Repositories without a remote are not affected. A repository with a remote that nothing was pushed to counts too. Other branches whose upstream was deleted are listed in the details, but need no attention, since they were usually merged.
- Details screen (`d`) with changed files, recent commits, upstream, unpushed branches and the last fetch.
- `groups` in the config file, used with `--group` on the command line and from the command palette.
- Filters such as `is:dirty branch:feat/* -vcs:jj`, in the search and with `--filter`.
- `git-scope pick` prints the path of the chosen repository, for `cd "$(git-scope pick)"`.
- Actions check every repository first. Those where the action can't work are skipped with a reason, and the dashboard asks before it runs in the others.
- `push` says which branches it leaves unpushed, since git only pushes the checked-out one.
- `standup --format markdown` and `--format json`.
- The dashboard finds newly cloned repositories by itself.
- The time of the last fetch in the details line and in `scan`.

### Changed
- `standup` reports local branches only, as documented. It used to include commits that others pushed.
- Batch commands report skipped repositories separately. They still end with an error if any was skipped.
- The arrow keys move through the results while you type a search.

### Fixed
- Actions in the dashboard run in the repositories that were targeted when the modal or the palette was opened, and the modal names them. A background refresh could change the target.
- Commands in a repository with a broken `.git` directory no longer change the repository around it, and its status is an error instead of that of its parent.
- A `GIT_DIR` in the environment, as in git hooks, no longer sends every command to that repository.
- A `-config` file that doesn't exist, a variable in `roots` that isn't set, and empty arguments are errors. They used to select the current directory. The dashboard still creates the default config file, but not one given with `-config`; use `git-scope -config <path> init`.
- Actions don't run if another branch or commit was checked out since they were planned, for example while the command line waited for an answer.
- Batch commands refuse to run if a configured directory is missing or unreadable. `status` and the other reports print a warning.
- Quitting stops a running action, also when the terminal is closed. It used to go on in the background. Commands can now clean up their lock files when they are cancelled.
- Changes to `Cargo.lock`, `yarn.lock` and other `.lock` files in a working tree refresh the dashboard.
- Creating a branch in several worktrees of one repository no longer fails in all but the first.

## [1.5.1] - 2026-12-31

### Fixed
- Scans skip system and tool directories such as `~/Library`, `.cache`, `.cargo` and cloud-sync folders again, unless one is a root. Version 1.5.0 went through them, which made `scan-all` slow, listed third-party repositories and could trigger macOS permission prompts.
- On Windows, an `editor` path in single quotes did not work.
- The first config file is written in one step, so two instances started together cannot leave a broken one.

## [1.5.0] - 2026-12-31

### Changed
- Scans are about 3 times faster. git-scope remembers the directory tree in `~/.cache/git-scope/dirs` and only lists directories again that changed, reads statuses while it still looks for repositories, and starts one git process per repository instead of two.
- Changes show up in well under 100 ms instead of a quarter of a second or more.
- On macOS, one workspace with too many files no longer turns off instant updates for all of it. Only the repositories that don't fit are polled, every 2 seconds instead of 5, and commits in them usually still show up at once.
- Background refreshes redraw the table once instead of three times.
- `scan` prints the checked-out commit of git repositories.

## [1.4.1] - 2026-12-31

### Fixed
- In terminals 30 rows high, the last 4 repositories of each page were not shown.
- `git-scope -config <path> init` wrote to the default path instead.
- Bookmarks did not match their repository if one of the two paths went through a symlink.
- On Windows, commands in the open menu needed `sh`, and programs from `PATH` were not listed.
- On Windows, changes in ignored directories refreshed the repository.
- Directories that could not be watched still counted towards the file limit of the watcher.

### Changed
- `XDG_CONFIG_HOME` and `XDG_CACHE_HOME` are honored. An existing `~/.config/git-scope/config.yml` is still used if the XDG location has none.
- The config file is replaced in one step, so a crash cannot leave half of it. Symlinked config files stay symlinks.

## [1.4.0] - 2026-12-31

### Added
- Persistent repository bookmarks stored in config and preserved across rescans/restarts.
- Dedicated bookmarks screen for viewing only bookmarked repositories.
- Fuzzy bookmark search within the bookmarks screen.
- Command Palette entries for opening bookmarks and toggling the current repository bookmark.
- jj (Jujutsu) support for status, standup and all actions, including colocated repositories and secondary workspaces. Reading status does not touch the operation log.
- Sync column with commits to push and pull, and a details line with upstream, stashes and unfinished operations.
- "Needs attention" and "Unpushed" filters.
- `git-scope status`, a plain-text list of repositories that need attention.
- `fetch` and `push` actions, on the command line and in the dashboard.
- `--dry-run`, `--yes`, `--jobs` and `--interactive` for batch commands.
- Command preview in the actions modal.
- The configured editor, lazygit, jjui and lazyjj in the open menu.
- `includeSubmodules` setting.

### Changed
- Repository rows now visually mark bookmarked repositories.
- Bookmarked repositories now show a more visible trailing star after the repository name instead of in the status column.
- Clean repository status now uses a distinct hollow-circle icon to avoid colliding visually with the selection checkmark.
- Command Palette search now uses fuzzy matching for easier command discovery.
- Shortcuts/help text now includes bookmark actions (`b` to toggle, `B` to open bookmarks).
- **Breaking:** batch commands that change repositories ask for confirmation. Scripts must pass `--yes`.
- Batch commands run in parallel with a timeout. Use `--interactive` if git or ssh needs to ask for a password.
- Repositories are sorted by urgency by default: errors, conflicts, uncommitted changes, then out of sync.
- The dashboard opens from the cache at any age and refreshes in the background, and only changed repositories are re-read.
- Only the dashboard creates a missing config file; other commands just read.
- `pageSize` is no longer read; pages already followed the terminal height.
- Upgraded to Bubble Tea, Bubbles and Lip Gloss v2, and all other dependencies. Building needs Go 1.26.

### Fixed
- Repositories with merge conflicts were shown as clean.
- Repositories whose status could not be read were shown as clean.
- Linked worktrees were not found.
- Branch names containing `j`, `k`, `l` or `1`-`4` could not be typed in the actions modal, nor `j` and `k` in other text fields.
- Enter on an empty branch name switched to the alphabetically first branch.
- `q` and `Ctrl+C` did nothing while loading.
- Rescanning after a workspace switch went back to the configured roots.
- Background refreshes could move a different repository under the cursor, or bring back repositories of the previous workspace.
- Saving a bookmark rewrote the whole config file, dropping comments and storing roots given on the command line.
- Roots that are symlinks, or whose own name matches an ignore rule, were skipped.
- The file watcher ignored `glob:`, `path:` and `regex:` rules and watched the whole git object store.
- Modals did not fit 80x24 terminals.
- Mistyped commands opened an empty dashboard instead of reporting an error.
- `just fmt-check` always failed, and the complexity limit was never applied.

### Removed
- Unused statistics code.

## [1.3.0] - 2026-03-08

### Added
- New `standup` command for workspace-wide multi-repo reporting.
- Standup period selection (default `24h`) with shorthand durations like `12h`, `3d`, `2w`.
- Standup all-branches mode (now default) with explicit `--current-branch` override.
- Standup author filter option (`--author "<name>"`) for contributor-focused summaries.
- TUI Command Palette entries for standup presets:
  - all-branches: `24h`, `3d`, `7d`
  - current-branch variants for the same periods
- TUI Command Palette autocomplete entries for active standup authors (last 24h, all branches).
- Standup summary output integrated with the existing TUI logs modal.
- Last Action Logs modal filter input with Tab autocomplete for detected commit authors.
- Dedicated standup tests covering period normalization, default/override parsing, and all-branches commit behavior.

### Changed
- Git Actions modal now dims the action list while a batch run is in progress to emphasize live progress state.
- When the configured config file path is missing, git-scope now creates the config directory and writes an initial config from the sample template automatically.
- `buildRunConfig` now relies on config auto-create behavior and no longer keeps an unreachable "missing config -> smart defaults" branch.
- Open Project command execution now requires explicit `:<command>` opt-in when no menu option matches.
- Open Project `:` mode now autocompletes available binaries from `PATH`.
- Open Project command mode now includes built-in aliases with short helper descriptions.
- Open Project shell-command execution now uses the user's default shell (`$SHELL`) instead of hardcoded `sh`.
- Default generated config template now comments out the `roots` section and documents fallback behavior.
- Ignore matching now uses explicit semantics and predictable defaults:
  - default exact directory-name matching
  - `glob:...` name matching
  - `path:...` root-relative matching
  - `regex:...` and `/.../` regex matching
- Scan/status refresh now uses bounded worker pools for faster large-workspace performance.
- Standup collection (CLI + TUI) now runs per-repo git-log collection in parallel with bounded workers.
- Standup output now includes improved colorized formatting in both CLI and TUI displays.
- Standup commit lines now show commit author names in both CLI and TUI output.
- Last Action Logs filtering now preserves repository header/context lines to keep filtered output readable.
- Git Actions parallel execution now uses dynamic bounded worker sizing for faster large-batch runs.
- Git Actions heartbeat now reports elapsed/idle progress without applying a batch-level idle watchdog cancellation.
- Canceling a running Git Action now immediately releases modal controls so users can re-run another action or return to the main screen.

### Fixed
- Filesystem watcher now gracefully falls back to periodic polling when OS watcher limits are reached (for example inotify/file-descriptor limits), with user-facing remediation guidance.
- Non-fatal errors are no longer silently swallowed for key paths (for example cache save and browser open); failures are surfaced in status messages and debug logs.
- Last Action Logs key handling no longer closes the modal when typing `l` inside the filter input.
- Git Actions runs no longer hang indefinitely on interactive credential/network waits: commands now run non-interactively, support cancel on `Esc`, and enforce per-repo timeouts.
- Git Action command cancellation/timeout now force-terminates the full process group (for example `git` + child `ssh`) to prevent long-running stuck batches.
- Stale progress events from canceled runs are now ignored/drained so a canceled run cannot re-lock or corrupt a new run's UI state.

## [1.2.0] - 2026-03-06

### Added
- Pre-commit configuration with recommended repository hygiene hooks.
- Local pre-commit hook to validate that `internal/app/version.go` matches the latest version entry in `CHANGELOG.md` (including unreleased versions).
- Dedicated non-tag GitHub Actions workflow to publish nightly/snapshot builds from `main`.
- Dedicated GoReleaser tip configuration for snapshot publishing.
- Homebrew tip cask publishing as `git-scope-tip` while keeping the installed binary name as `git-scope`.
- Added `justfile` with common developer commands (build, `/tmp` build, test, lint, release checks).
- Added strict cyclomatic-complexity repro config via `.golangci-gocyclo.yml` and `just cyclo`.

### Changed
- Open Project modal now uses a single input for both option search and custom command entry.
- When no open-option matches are found, pressing `Enter` now runs the typed command in the selected repository directory.
- Removed the explicit `Run command...` entry from the Open Project menu.
- Updated Open Project modal/help text to reflect the new search-or-run behavior.
- Main dashboard now shows a dedicated selected-repo path bar for easier identification when repositories share the same name.
- Main dashboard selected-repo path bar now truncates long paths from the beginning (`.../tail`) to preserve the most relevant trailing segments.
- Repository column now shows only repository names; inline parent-path suffixes were removed to reduce visual noise.
- Repository search now matches full repository paths in addition to name/branch, with stricter multi-term matching to reduce irrelevant fuzzy results.
- Status column keeps plain symbol labels (`● Dirty` / `✓ Clean`) for broad terminal compatibility.
- Last Action Logs modal now colorizes log output for clearer scanability (`OK`/additions in green, `ERROR`/deletions in red).
- Last Action Logs modal scrolling now keeps the modal border stable and prevents offset/render desynchronization.
- Removed disk-usage and timeline panel views/shortcuts from the main screen to simplify navigation.
- Main dashboard now always renders the repository table at full width (no split-pane mode).
- Main table column sizing is now responsive across small and large terminals, distributing available width across all columns with emphasis on Repository/Branch.
- Table rows no longer pre-truncate Repository/Branch/Last Commit values before rendering, reducing unnecessary clipping when column space is available.
- Git Actions modal now updates Progress/Success/Failed counters live while batch actions are running (per-repository completion updates).
- CI and snapshot Homebrew publishing workflows were merged into a single `ci.yml`.
- Tip Homebrew publish now derives the version from the top (unreleased) version in `CHANGELOG.md`.
- Tip Homebrew publish no longer requires creating a git tag; it uses an ephemeral `GORELEASER_CURRENT_TAG`.
- Tip Homebrew publish skips GoReleaser git-tag validation to support no-tag snapshot publishing.
- Refactored TUI handlers/render helpers to reduce cyclomatic complexity and satisfy strict `>15` checks.
- Open-project menu now caches tool availability checks (`nvim`, `gitui`, `tig`) to speed up opening the menu.

## [1.1.0] - 2026-03-05

### Added
- Background filesystem watcher for real-time status refresh of dirty/staged/untracked repository state.

### Changed
- Batch git actions now run in parallel (bounded worker pool).
- Git actions modal keeps the last run status/progress summary visible after completion.
- Git actions modal now shows a live spinner while batch actions are running.
- Git actions completion summary is now colorized:
  - green when all repositories succeed
  - red when one or more repositories fail

### Fixed
- GoReleaser/Homebrew publishing configuration updated to current `homebrew_casks`.
- Release workflow now uses split tokens: default `GITHUB_TOKEN` for release assets and dedicated tap token for Homebrew repo updates.
- GoReleaser release retries now replace existing artifacts instead of failing on duplicate asset names.

## [1.0.0] - 2026-03-05

### Added
- TUI dashboard for scanning and managing multiple Git repositories.
- Configurable ignored folders during scan (for example: `.terraform`).
- In-TUI batch git actions:
  - `pull --rebase`
  - `switch branch`
  - `create branch`
  - `merge --no-ff`
- Branch autocomplete in git actions using common branches across selected targets.
- Repo multi-select workflow (`Space`, `Ctrl+A`) for batch operations.
- Command palette (`Ctrl+P`) with searchable actions.
- Keyboard shortcuts overlay (`?`) with scroll support.
- Last action logs viewer (`l`) with explicit open/close behavior.
- Workspace switch modal (`w`) with path autocomplete and default current workspace.
- Open project menu on `Enter` with Neovim (when installed) and VS Code options.
- Open-project menu now includes `gitui` and `tig`.
- GitHub Actions workflows for CI and release automation.
- GoReleaser configuration including Homebrew tap publishing.
- MIT license and refreshed README documentation.
