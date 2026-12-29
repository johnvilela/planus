package ui

import (
	"charm.land/lipgloss/v2"

	"planus/src/task"
)

// The theme uses the colours of the terminal. Each state also has its
// own mark or word, so the screens read the same without colour.
var (
	colorAccent = lipgloss.Color("6")
	colorDim    = lipgloss.Color("8")

	styleTitle   = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleAccent  = lipgloss.NewStyle().Foreground(colorAccent)
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleDim     = lipgloss.NewStyle().Foreground(colorDim)
	styleError   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	styleDone    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	styleOverdue = lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Bold(true)
	styleTab     = lipgloss.NewStyle().Foreground(colorAccent).Bold(true).Reverse(true)

	stylePriority = map[string]lipgloss.Style{
		task.High:   lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		task.Medium: lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		task.Low:    lipgloss.NewStyle().Foreground(lipgloss.Color("4")),
	}
)
