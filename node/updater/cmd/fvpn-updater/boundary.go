package main

import (
	"fmt"
	"io"
)

func noticeLoopback(stderr io.Writer, enabled bool) {
	if enabled {
		fmt.Fprintln(stderr, "TEST ONLY. allow_loopback requires a separate lab journal, release tree and trust directory.")
	}
}
