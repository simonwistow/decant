//go:build race

package site

// raceEnabled skips allocation budgets, which the race detector inflates.
const raceEnabled = true
