package main

import (
	"fmt"
	"os"
)

func noticeTestMode(enabled bool) {
	if enabled {
		fmt.Fprintln(os.Stderr, "TEST ONLY. test_mode requires isolated state_dir, identity_dir, journal_dir and test_timing_path.")
	}
}
