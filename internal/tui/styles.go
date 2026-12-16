package tui

import "github.com/charmbracelet/lipgloss"

// Text keeps the terminal's own foreground so the UI follows the user's
// theme; color is saved for focus and state.
var (
	accent = lipgloss.AdaptiveColor{Light: "#1D4ED8", Dark: "#7AA2F7"}
	muted  = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#8B909A"}
	subtle = lipgloss.AdaptiveColor{Light: "#D4D6DB", Dark: "#3B3F47"}
	red    = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F7768E"}
	amber  = lipgloss.AdaptiveColor{Light: "#A16207", Dark: "#E0AF68"}
	green  = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#9ECE6A"}

	plainStyle  = lipgloss.NewStyle()
	boldStyle   = lipgloss.NewStyle().Bold(true)
	mutedStyle  = lipgloss.NewStyle().Foreground(muted)
	accentStyle = lipgloss.NewStyle().Foreground(accent)
	ruleStyle   = lipgloss.NewStyle().Foreground(subtle)
	errorStyle  = lipgloss.NewStyle().Foreground(red)
	warnStyle   = lipgloss.NewStyle().Foreground(amber)
	okStyle     = lipgloss.NewStyle().Foreground(green)

	activeTabStyle   = lipgloss.NewStyle().Foreground(accent).Bold(true).Underline(true)
	inactiveTabStyle = lipgloss.NewStyle().Foreground(muted)
	selectedStyle    = lipgloss.NewStyle().Foreground(accent).Bold(true)
)
