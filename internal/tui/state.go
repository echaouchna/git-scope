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
	active    string // name of what replaces the configured roots, if anything
	roots     []string
	group     string // set if the workspace is a group
	switching bool   // the running scan is the first of this workspace
}

// paletteState is the command palette.
type paletteState struct {
	input   textinput.Model
	list    listCursor
	authors []string // offered for standups

	// What "selected or highlighted" meant when the palette was opened. A
	// refresh may move the highlight while the palette hides it.
	targets actionTargets
}

// actionTargets are the repositories that an action is for.
type actionTargets struct {
	repos  []model.Repo
	source string // "selected" or "highlighted"
}

// actionState is the git action modal.
type actionState struct {
	// targets stay as they were when the modal was opened, whatever background
	// refreshes do to the selection.
	targets actionTargets

	ran      bool       // the targets may have changed because of an action
	planning bool       // checking the targets before the run
	planID   int        // of the latest check, so that late results are recognized
	plan     []vcs.Step // has repositories to skip, and waits for a confirmation

	kind   vcs.Action
	cursor int
	err    string

	input           textinput.Model // branch name
	loadingBranches bool
	branches        []string // exist in every target repository
	matches         []string // branches that start with what was typed
	nextMatch       int      // offered by the next Tab

	stopping *gitActionRunner // cancelled, but its commands may still be ending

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
	skipped    int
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
	found    int  // new repositories that made it start
}

// nudgeState is the hint about starring the project.
type nudgeState struct {
	visible bool
	shown   bool // at most once per session
}

// detailsState is the screen about a single repository.
type detailsState struct {
	repo    model.Repo
	loading bool
	data    vcs.Details
	err     error
	offset  int
}

// pickState is used when the dashboard only chooses a repository.
type pickState struct {
	active bool
	path   string // the choice
}
