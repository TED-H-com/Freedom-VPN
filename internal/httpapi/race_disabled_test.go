//go:build !race

package httpapi

// raceEnabled reports a race-detector build. Its instrumentation changes
// allocation counts, so tests that measure allocation skip under it.
const raceEnabled = false
