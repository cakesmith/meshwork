// This lesson owns one private working directory per job.
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"os"
)

const path = "staged.txt"

func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected save or undo")
	}
	switch os.Args[1] {
	case "save":
		page, err := io.ReadAll(os.Stdin)
		if err != nil {
			log.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			log.Fatal(err)
		}
		if _, err = f.Write(page); err != nil {
			log.Fatal(err)
		}
		if err = f.Close(); err != nil {
			log.Fatal(err)
		}
		if _, err = os.Stdout.Write(page); err != nil {
			log.Fatal(err)
		}
	case "undo":
		var receipt struct {
			Step    string
			Outputs map[string]string
		}
		if err := json.NewDecoder(os.Stdin).Decode(&receipt); err != nil {
			log.Fatal(err)
		}
		output, ok := receipt.Outputs["output"]
		if !ok || receipt.Step != "/script/steps/s1" {
			log.Fatal("unexpected receipt")
		}
		page, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return
		}
		if err != nil {
			log.Fatal(err)
		}
		if !bytes.Equal(page, []byte(output)) {
			log.Fatal("staged page changed")
		}
		if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
	default:
		log.Fatal("expected save or undo")
	}
}
