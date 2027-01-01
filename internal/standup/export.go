package standup

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type exportedCommit struct {
	ID      string `json:"id"`
	Author  string `json:"author"`
	Subject string `json:"subject"`
}

type exportedRepo struct {
	Name    string           `json:"name"`
	Path    string           `json:"path"`
	Branch  string           `json:"branch"`
	Dirty   bool             `json:"is_dirty"`
	Changes string           `json:"changes,omitempty"`
	Commits []exportedCommit `json:"commits"`
	Error   string           `json:"error,omitempty"`
}

func export(e Entry) exportedRepo {
	status := e.Repo.Status
	out := exportedRepo{
		Name: e.Repo.Name, Path: e.Repo.Path, Branch: status.Branch,
		Dirty: status.IsDirty, Changes: status.ChangesLabel(), Commits: []exportedCommit{},
	}
	for _, line := range e.Commits { // "<id> <author> | <subject>"
		id, rest, _ := strings.Cut(line, " ")
		author, subject, _ := strings.Cut(rest, " | ")
		out.Commits = append(out.Commits, exportedCommit{ID: id, Author: author, Subject: subject})
	}
	if e.Err != nil {
		out.Error = e.Err.Error()
	}
	return out
}

// WriteJSON prints a report for other programs.
func WriteJSON(w io.Writer, opts Options, entries []Entry) error {
	report := struct {
		Since       string         `json:"since"`
		AllBranches bool           `json:"all_branches"`
		Author      string         `json:"author,omitempty"`
		Repos       []exportedRepo `json:"repos"`
	}{opts.Since, opts.AllBranches, opts.Author, []exportedRepo{}}
	for _, e := range entries {
		report.Repos = append(report.Repos, export(e))
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

var markdownEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "|", `\|`,
)

// WriteMarkdown prints a report to paste into a chat or an issue.
func WriteMarkdown(w io.Writer, opts Options, entries []Entry) error {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n", markdownEscaper.Replace(opts.Title()))
	if len(entries) == 0 {
		b.WriteString("\nNo changes.\n")
	}
	for _, e := range entries {
		repo := export(e)
		fmt.Fprintf(&b, "\n### %s", markdownEscaper.Replace(repo.Name))
		if repo.Branch != "" {
			fmt.Fprintf(&b, " (%s)", markdownEscaper.Replace(repo.Branch))
		}
		b.WriteString("\n\n")
		for _, c := range repo.Commits {
			fmt.Fprintf(&b, "- %s (%s, `%s`)\n", markdownEscaper.Replace(c.Subject), markdownEscaper.Replace(c.Author), c.ID)
		}
		if repo.Dirty {
			fmt.Fprintf(&b, "- Uncommitted changes: `%s`\n", repo.Changes)
		}
		if repo.Error != "" {
			fmt.Fprintf(&b, "- Could not read commits: %s\n", markdownEscaper.Replace(repo.Error))
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
