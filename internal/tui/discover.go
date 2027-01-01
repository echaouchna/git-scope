package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/echaouchna/git-scope/internal/scan"
)

// discoverEvery is how often to look for new repositories. The watcher only
// knows about those that were there when it started.
const discoverEvery = 30 * time.Second

type discoverTickMsg struct {
	seq  int  // of the scan that it follows
	once bool // on top of the regular ones
}

type discoveredMsg struct {
	seq   int
	paths []string
	took  time.Duration
	once  bool
}

// discoverLater looks for new repositories after a delay, and then regularly
// if the delay is not zero.
func (m Model) discoverLater(delay time.Duration) tea.Cmd {
	tick := discoverTickMsg{seq: m.scan.seq, once: delay == 0}
	if tick.once {
		return func() tea.Msg { return tick }
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return tick })
}

func (m Model) handleDiscoveryMsgs(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case discoverTickMsg:
		switch {
		case msg.seq != m.scan.seq || m.state == StateLoading:
			return m, nil, true
		case m.watch.blurred && msg.once:
			return m, nil, true // the regular ones go on
		case m.watch.blurred:
			return m, m.discoverLater(discoverEvery), true
		}
		opts := m.scanOptions()
		return m, func() tea.Msg {
			start := time.Now()
			paths := scan.Find(opts)
			return discoveredMsg{seq: msg.seq, once: msg.once, paths: paths, took: time.Since(start)}
		}, true
	case discoveredMsg:
		if msg.seq != m.scan.seq || m.state == StateLoading {
			return m, nil, true
		}
		known := map[string]bool{}
		for _, repo := range m.repos {
			known[repo.Path] = true
		}
		found := 0
		for _, path := range msg.paths {
			if !known[path] {
				found++
			}
		}
		if found > 0 {
			m.scan.found = found
			return m, m.startScan(false), true
		}
		if msg.once {
			return m, nil, true
		}
		// Large trees are searched less often.
		return m, m.discoverLater(max(discoverEvery, 50*msg.took)), true
	default:
		return m, nil, false
	}
}
