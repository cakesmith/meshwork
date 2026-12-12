// A portable stand-in for a text filter installed only on the worker.
package main

import (
	"io"
	"log"
	"os"
	"strings"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	if _, err = io.WriteString(os.Stdout, strings.ToUpper(string(data))); err != nil {
		log.Fatal(err)
	}
}
