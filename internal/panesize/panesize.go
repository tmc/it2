// Package panesize judges whether a pane is big enough to drive.
//
// A pane can be alive and unreachable at the same time. At 80x1 it hosts a
// running agent that cannot render a TUI and cannot be sent text, and nothing
// in a session listing says so — the rows are reported, the judgement is not,
// so every consumer invents its own threshold or skips the check.
//
// The thresholds here are deliberately modest: they mark the panes that cannot
// be used at all, not the panes that are merely cramped.
package panesize

import "fmt"

// Default thresholds. Twenty rows is about the least that a full-screen TUI
// can draw into; eighty columns is the traditional terminal width, and below
// it most agent output wraps into unreadability.
const (
	DefaultMinRows = 20
	DefaultMinCols = 80
)

// Usable reports whether a pane of the given size can be driven, and if not,
// why. A non-positive threshold disables that dimension's check.
func Usable(rows, cols, minRows, minCols int) (bool, string) {
	switch {
	case rows <= 0 || cols <= 0:
		return false, "size unknown"
	case minRows > 0 && rows < minRows && minCols > 0 && cols < minCols:
		return false, fmt.Sprintf("%dx%d is below %dx%d", cols, rows, minCols, minRows)
	case minRows > 0 && rows < minRows:
		return false, fmt.Sprintf("%d rows is below %d", rows, minRows)
	case minCols > 0 && cols < minCols:
		return false, fmt.Sprintf("%d columns is below %d", cols, minCols)
	default:
		return true, fmt.Sprintf("%dx%d", cols, rows)
	}
}

// AfterSplit returns the size each half of a pane would have. The divider
// costs one row or column, and iTerm2 gives the remainder to the existing
// pane, so the new one is the half to judge.
func AfterSplit(rows, cols int, vertical bool) (newRows, newCols int) {
	if vertical {
		return rows, (cols - 1) / 2
	}
	return (rows - 1) / 2, cols
}
