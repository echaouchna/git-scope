package tui

import (
	"image/color"

	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
)

// Tuimorphic Color Palette - Inspired by modern TUI designs
// Dark theme with GitHub-style colors and strong visual hierarchy
var (
	// Primary accent (purple - brand color)
	primaryColor = lipgloss.Color("#7C3AED")
	primaryDim   = lipgloss.Color("#A78BFA")

	// Secondary colors
	secondaryColor = lipgloss.Color("#10B981") // Green
	accentColor    = lipgloss.Color("#F59E0B") // Amber

	// Semantic status colors
	cleanColor = lipgloss.Color("#22c55e") // Green - clean/success
	dirtyColor = lipgloss.Color("#eab308") // Amber/Yellow - dirty/warning
	errorColor = lipgloss.Color("#ef4444") // Red - error

	// Background layers (dark theme - GitHub style)
	bgSurface   = lipgloss.Color("#21262d") // Elevated surfaces
	borderColor = lipgloss.Color("#30363d") // Subtle borders

	// Text hierarchy
	textPrimary   = lipgloss.Color("#f0f6fc") // Primary text
	textSecondary = lipgloss.Color("#8b949e") // Secondary/muted
	textTertiary  = lipgloss.Color("#6e7681") // Tertiary/hints

	// Text on colored backgrounds
	textOnDark   = lipgloss.Color("#FFFFFF")
	textOnBright = lipgloss.Color("#000000")
	textOnPastel = lipgloss.Color("#111827")

	// Colors with a single purpose
	disabledColor = lipgloss.Color("#8B82B8")
	versionColor  = lipgloss.Color("#6B7280")
	bookmarkColor = lipgloss.Color("#FBBF24")
	pathColor     = lipgloss.Color("#93C5FD")
	infoColor     = lipgloss.Color("#60A5FA")
	cyanColor     = lipgloss.Color("#22D3EE")
	nudgeColor    = lipgloss.Color("#FCD34D")

	// Legacy aliases for compatibility
	textColor  = textPrimary
	mutedColor = textSecondary
)

// Application styles
var (
	// App container - darker background
	appStyle = lipgloss.NewStyle().
			Padding(1, 2)

	// Header / Title
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(textOnDark).
			Background(primaryColor).
			Padding(0, 2).
			MarginBottom(1)

	// Subtitle with stats
	subtitleStyle = lipgloss.NewStyle().
			Foreground(mutedColor).
			MarginBottom(1)

	// Stats badges
	statsBadgeStyle = lipgloss.NewStyle().
			Foreground(textPrimary).
			Background(bgSurface).
			Padding(0, 1).
			MarginRight(1)

	// Keybindings bar styles (Tuimorphic - always visible at bottom)
	keyBindingsBarStyle = lipgloss.NewStyle().
				Foreground(textSecondary).
				MarginTop(1)

	keyBindingKeyStyle = lipgloss.NewStyle().
				Foreground(primaryDim).
				Bold(true)

	keyBindingSepStyle = lipgloss.NewStyle().
				Foreground(borderColor)

	// Inline hint style
	hintStyle = lipgloss.NewStyle().
			Foreground(textTertiary)

	// Help footer (legacy - now using keybindings bar)
	helpStyle = lipgloss.NewStyle().
			Foreground(mutedColor).
			MarginTop(1)

	helpKeyStyle = lipgloss.NewStyle().
			Foreground(primaryColor).
			Bold(true)

	// Status message
	statusStyle = lipgloss.NewStyle().
			Foreground(accentColor).
			MarginTop(1)

	// Loading styling
	loadingStyle = lipgloss.NewStyle().
			Foreground(secondaryColor).
			Bold(true)

	// Scanning paths list
	pathStyle = lipgloss.NewStyle().
			Foreground(textColor).
			PaddingLeft(2)

	pathBulletStyle = lipgloss.NewStyle().
			Foreground(primaryColor).
			Bold(true)

	// Compact legend styles
	dirtyDotStyle = lipgloss.NewStyle().
			Foreground(dirtyColor).
			Bold(true)

	cleanDotStyle = lipgloss.NewStyle().
			Foreground(cleanColor)

	legendStyle = lipgloss.NewStyle().
			Foreground(textTertiary)
)

// Plain text styles
var (
	textStyle    = lipgloss.NewStyle().Foreground(textPrimary)
	mutedStyle   = lipgloss.NewStyle().Foreground(mutedColor)
	successStyle = lipgloss.NewStyle().Foreground(cleanColor)
	warningStyle = lipgloss.NewStyle().Foreground(accentColor)
	errorStyle   = lipgloss.NewStyle().Foreground(errorColor)
	versionStyle = lipgloss.NewStyle().Foreground(versionColor)
	spinnerStyle = lipgloss.NewStyle().Foreground(primaryColor)
	nudgeStyle   = lipgloss.NewStyle().Foreground(nudgeColor).Italic(true)

	successBoldStyle = successStyle.Bold(true)
	warningBoldStyle = warningStyle.Bold(true)
	errorBoldStyle   = errorStyle.Bold(true)

	// Titles and the highlighted line of a list
	highlightStyle    = lipgloss.NewStyle().Foreground(primaryDim).Bold(true)
	highlightDimStyle = lipgloss.NewStyle().Foreground(disabledColor).Bold(true)

	// Labels of text fields
	labelStyle = lipgloss.NewStyle().Foreground(primaryColor).Bold(true)

	// Lines of the log screen
	logRepoStyle   = lipgloss.NewStyle().Foreground(infoColor).Bold(true)
	logBranchStyle = lipgloss.NewStyle().Foreground(cyanColor)
)

// Badges and boxes
var (
	accentBadgeStyle   = badge(textOnDark, primaryColor)
	pageBadgeStyle     = badge(textOnDark, secondaryColor)
	pathBadgeStyle     = badge(textPrimary, bgSurface)
	pathLabelStyle     = badge(textOnPastel, pathColor).Bold(true)
	bookmarkBadgeStyle = badge(textOnPastel, bookmarkColor).Bold(true)
	selectedBadgeStyle = badge(textOnBright, accentColor).Bold(true)
	filterBadgeStyle   = badge(textOnBright, infoColor).Bold(true)
	dirtyBadgeStyle    = badge(textOnBright, dirtyColor).Bold(true)
	cleanBadgeStyle    = badge(textOnBright, cleanColor).Bold(true)
	brokenBadgeStyle   = badge(textOnDark, errorColor).Bold(true)
	unpushedBadgeStyle = badge(textOnBright, cyanColor).Bold(true)

	searchBoxStyle   = inputBox(primaryColor)
	bookmarkBoxStyle = inputBox(accentColor)
)

func badge(text, background color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(text).Background(background).Padding(0, 1)
}

func inputBox(border color.Color) lipgloss.Style {
	return lipgloss.NewStyle().BorderStyle(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1)
}

func tableStyles() table.Styles {
	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(primaryColor).
		BorderBottom(true).
		Bold(true).
		Foreground(textOnDark).
		Background(primaryColor).
		Padding(0, 1)
	s.Selected = s.Selected.
		Foreground(textOnBright).
		Background(primaryDim).
		Bold(true)
	s.Cell = s.Cell.Padding(0, 1)
	return s
}

// Simpler logo for compact mode
func compactLogo() string {
	return titleStyle.Render(" 🔍 git-scope ")
}
