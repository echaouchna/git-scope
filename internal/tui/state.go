package tui

import (
	"time"

	"charm.land/bubbles/v2/textinput"
	"github.com/echaouchna/git-scope/internal/model"
	"github.com/echaouchna/git-scope/internal/vcs"
)

// searchState is the search on the main screen.
type searchState struct {
	input    textinput.Model
	query    string
	previous string // restored when a search is cancelled, here or in bookmarks
}

// bookmarksState is the bookmarks and their screen.
type bookmarksState struct {
	paths map[string]bool
	open  bool // the bookmarks screen is shown, or below a modal
	input textinput.Model
	query string
}

// workspaceState is the temporary workspace and the modal that switches it.
type workspaceState struct {
	input     textinput.Model
	err       string
	active    string // replaces the configured roots, unless it is empty
	switching bool   // the running scan is the first of this workspace
}

// paletteState is the command palette.
type paletteState struct {
	input   textinput.Model
	list    listCursor
	authors []string // offered for standups
}

// actionState is the git action modal.
type actionState struct {
	kind   vcs.Action
	cursor int
	err    string

	input           textinput.Model // branch name
	loadingBranches bool
	branches        []string // exist in every target repository
	matches         []string // branches that start with what was typed
	nextMatch       int      // offered by the next Tab

	runID int // of the latest run, so that late messages are recognized
	run   actionRun
}

// actionRun is the progress of a git action. It stays after the end, to show
// the result.
type actionRun struct {
	active     bool
	cancelled  bool
	runner     *gitActionRunner
	scope      string
	total      int
	done       int
	succeeded  int
	failed     int
	firstError string
	repo       string // the latest to start or finish
	startedAt  time.Time
	progressAt time.Time
	log        []string
}

// logsState is the log screen, for a running action or the last report.
type logsState struct {
	lines       []string // of the last finished action or standup
	summary     string
	returnState State
	offset      int
	live        bool // shows the running action
	follow      bool // keeps scrolling to the end

	input     textinput.Model
	typed     string // the filter before Tab completed it
	nextMatch int    // offered by the next Tab
}

// openState is the modal that opens a repository.
type openState struct {
	repo      model.Repo
	list      listCursor
	input     textinput.Model
	binaries  []string // programs in PATH
	installed map[string]bool
}

// scanState tracks scans. Only results of the latest one are used.
type scanState struct {
	seq      int
	announce bool // tell the user when it is done
}

// nudgeState is the hint about starring the project.
type nudgeState struct {
	visible bool
	shown   bool // at most once per session
}
