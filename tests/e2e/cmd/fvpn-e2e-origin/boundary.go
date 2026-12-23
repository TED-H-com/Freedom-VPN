package main

import (
	"fmt"
	"os"
)

func noticeLabService() {
	fmt.Fprintln(os.Stderr, "TEST ONLY. This service uses simulated data and credentials from the isolated E2E stack.")
}
