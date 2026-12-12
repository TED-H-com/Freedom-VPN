// Command unzst decompresses a zstd stream from stdin to stdout. The release
// dry run uses it to unpack source.tar.zst on hosts without the zstd tool.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
)

func main() {
	dec, err := zstd.NewReader(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "unzst:", err)
		os.Exit(1)
	}
	defer dec.Close()
	if _, err := io.Copy(os.Stdout, dec); err != nil {
		fmt.Fprintln(os.Stderr, "unzst:", err)
		os.Exit(1)
	}
}
