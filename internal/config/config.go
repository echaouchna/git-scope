package config

import (
	"bytes"
	"fmt"
	"os"

	"github.com/echaouchna/git-scope/internal/paths"
	"github.com/echaouchna/git-scope/internal/scan"
	"gopkg.in/yaml.v3"
)

const sampleConfigTemplate = `# Git-Scope Configuration
# Copy this file to ~/.config/git-scope/config.yml

# Root directories to scan for git repositories (optional).
# If omitted, git-scope uses the current working directory by default.
# roots:
#   - ~/code
#   - ~/projects

# Directories to ignore during scanning.
# Rules:
# - node_modules or exact:node_modules  => exact directory-name match (default)
# - glob:*.cache                        => directory-name glob match
# - path:vendor/github.com              => root-relative path/subtree match
# - regex:^tmp-   or /^tmp-/            => regex match (name or relative path)
ignore:
  - node_modules
  - glob:*.cache
  - path:vendor/github.com
  - regex:^tmp-
  - .next
  - dist
  - build
  - target
  - .venv
  - vendor
  - .terraform

# Editor to open repos in (default: code)
# Options: code, idea, nvim, vim, etc.
editor: code

# List git submodules as separate repositories (default: false)
# includeSubmodules: true

# Named groups of repositories, for example for: git-scope fetch --group payments
# groups:
#   payments:
#     - ~/work/payment-api
#     - ~/work/payment-worker
#   personal:
#     - ~/personal/*

# Pinned repos shown in the bookmarks screen.
# bookmarks:
#   - ~/code/git-scope
`

// Config holds the application configuration
type Config struct {
	Roots             []string `yaml:"roots"`
	Ignore            []string `yaml:"ignore"`
	Editor            string   `yaml:"editor"`
	IncludeSubmodules bool     `yaml:"includeSubmodules,omitempty"`
	Bookmarks         []string `yaml:"bookmarks,omitempty"`
	// Groups are named lists of directories or patterns; see GroupRoots.
	Groups     map[string][]string `yaml:"groups,omitempty"`
	ConfigPath string              `yaml:"-"`
}

// ScanOptions returns the settings that decide which repositories are found.
func (c *Config) ScanOptions() scan.Options {
	return scan.Options{Roots: c.Roots, Ignore: c.Ignore, IncludeSubmodules: c.IncludeSubmodules}
}

// defaultConfig returns sensible defaults
// By default, scan the current directory so git-scope works out of the box
func defaultConfig() *Config {
	// Get current working directory as default root
	cwd, err := os.Getwd()
	if err != nil {
		// Fallback to home directory if cwd fails
		cwd, _ = os.UserHomeDir()
	}

	return &Config{
		Roots: []string{cwd},
		Ignore: []string{
			"node_modules",
			".next",
			"dist",
			"build",
			"target",
			".venv",
			"vendor",
			".terraform",
		},
		Editor: "code",
	}
}

// Load reads configuration from a YAML file. It returns the defaults if the
// file doesn't exist, and never creates it; see EnsureConfigFile.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := defaultConfig()
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.ConfigPath = path

	for i, root := range cfg.Roots {
		expanded, err := expandVariables(root)
		if err != nil {
			return nil, fmt.Errorf("roots in %s: %w", path, err)
		}
		cfg.Roots[i] = paths.Resolve(expanded)
	}
	// Repositories are compared by path, so bookmarks must be spelled like them.
	for i, bookmark := range cfg.Bookmarks {
		// One that can't be expanded matches nothing, but is kept in the file.
		if expanded, err := expandVariables(bookmark); err == nil {
			cfg.Bookmarks[i] = paths.Resolve(expanded)
		}
	}

	return cfg, nil
}

// EnsureConfigFile creates the config directory and writes an initial config
// from the sample template when the target file does not exist.
func EnsureConfigFile(path string) (created bool, err error) {
	if ConfigExists(path) {
		return false, nil
	}

	if err := paths.WriteFile(path, []byte(sampleConfigTemplate)); err != nil {
		return false, fmt.Errorf("write initial config: %w", err)
	}

	return true, nil
}

// ConfigExists checks if a config file exists at the given path
func ConfigExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// CreateConfig creates a new config file at the given path
func CreateConfig(path string, roots []string, editor string) error {
	cfg := &Config{
		Roots: roots,
		Ignore: []string{
			"node_modules",
			".next",
			"dist",
			"build",
			"target",
			".venv",
			"vendor",
			".terraform",
		},
		Editor: editor,
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	// Add header comment
	content := "# git-scope configuration\n# Edit this file to customize scanning behavior\n\n" + string(data)

	if err := paths.WriteFile(path, []byte(content)); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	return nil
}

// SaveBookmarks stores the bookmarks in the config file. Everything else in
// the file, comments included, stays as the user wrote it.
func (c *Config) SaveBookmarks(bookmarks []string) error {
	if c.ConfigPath == "" {
		return fmt.Errorf("config path is empty")
	}
	if _, err := EnsureConfigFile(c.ConfigPath); err != nil {
		return err
	}
	data, err := os.ReadFile(c.ConfigPath)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("parse config: expected key/value settings")
	}
	setBookmarks(root, bookmarks)

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := paths.WriteFile(c.ConfigPath, out.Bytes()); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	c.Bookmarks = bookmarks
	return nil
}

func setBookmarks(root *yaml.Node, bookmarks []string) {
	value := &yaml.Node{Kind: yaml.SequenceNode}
	for _, path := range bookmarks {
		value.Content = append(value.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: path})
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "bookmarks" {
			continue
		}
		if len(bookmarks) == 0 {
			root.Content = append(root.Content[:i], root.Content[i+2:]...)
		} else {
			root.Content[i+1] = value
		}
		return
	}
	if len(bookmarks) > 0 {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "bookmarks"}, value)
	}
}
