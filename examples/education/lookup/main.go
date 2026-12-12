// This stand-in for a read-only index is unavailable on its first call
// in a new working directory. Only the demo's failure marker changes.
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	marker, err := os.OpenFile("lookup.started", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		marker.Close()
		fmt.Fprintln(os.Stderr, "index temporarily unavailable")
		os.Exit(1)
	}
	if !os.IsExist(err) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
		os.Exit(1)
	}
}
