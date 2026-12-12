// Package command binds operator-defined text filters to named worker exports.
// Neither the executable nor any argument comes from a remote request.
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cakesmith/meshwork/meshwork"
)

const MaxText = 512 << 10

var validName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

// ValidName distinguishes export identifiers from inline command vectors.
func ValidName(name string) bool { return validName.MatchString(name) }

type definition struct {
	Name    string
	Argv    []string
	Timeout string
}

// Load compiles a trusted, local operator manifest once at worker startup.
func Load(path string) (map[string]meshwork.Compute, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var defs []definition
	if err := decoder.Decode(&defs); err != nil {
		return nil, err
	}
	if len(defs) == 0 || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected one nonempty JSON array of exports")
	}
	registry := map[string]meshwork.Compute{}
	slots := make(chan struct{}, 4)
	for _, def := range defs {
		if !ValidName(def.Name) || registry[def.Name] != nil || len(def.Argv) == 0 || !filepath.IsAbs(def.Argv[0]) {
			return nil, fmt.Errorf("invalid or duplicate command export %q (absolute executable required)", def.Name)
		}
		for _, arg := range def.Argv {
			if strings.ContainsRune(arg, 0) {
				return nil, fmt.Errorf("invalid argument for %s", def.Name)
			}
		}
		if _, err := exec.LookPath(def.Argv[0]); err != nil {
			return nil, err
		}
		timeout, err := time.ParseDuration(def.Timeout)
		if err != nil || timeout <= 0 || timeout > 10*time.Minute {
			return nil, fmt.Errorf("export %s requires timeout up to 10m", def.Name)
		}
		registry[def.Name] = filter(def.Argv, timeout, slots)
	}
	return registry, nil
}

type limitedOutput struct {
	b        bytes.Buffer
	overflow bool
}

func (o *limitedOutput) Write(data []byte) (int, error) {
	if len(data) > MaxText-o.b.Len() {
		o.overflow = true
		return 0, fmt.Errorf("output limit exceeded")
	}
	return o.b.Write(data)
}
func filter(argv []string, timeout time.Duration, slots chan struct{}) meshwork.Compute {
	return func(parent context.Context, input map[string]meshwork.Token) (map[string]meshwork.Token, error) {
		tok := input["input"]
		var value *string
		if len(input) != 1 || tok.Type != "Text" || tok.Decode(&value) != nil || value == nil || len(*value) > MaxText {
			return nil, fmt.Errorf("expected one bounded Text input")
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			return nil, fmt.Errorf("worker command capacity reached")
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		dir, err := os.MkdirTemp("", "meshwork-filter-*")
		if err != nil {
			return nil, fmt.Errorf("cannot prepare command directory")
		}
		defer os.RemoveAll(dir)
		var output limitedOutput
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir = dir
		cmd.Env = []string{}
		cmd.Stdin = strings.NewReader(*value)
		cmd.Stdout = &output
		cmd.Stderr = io.Discard
		cmd.WaitDelay = time.Second
		err = cmd.Run()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if output.overflow {
			return nil, fmt.Errorf("command output limit exceeded")
		}
		if err != nil {
			return nil, fmt.Errorf("exported command failed")
		}
		if !utf8.Valid(output.b.Bytes()) {
			return nil, fmt.Errorf("command output must be UTF-8")
		}
		result, err := meshwork.NewToken("Text", output.b.String())
		if err != nil {
			return nil, err
		}
		return map[string]meshwork.Token{"output": result}, nil
	}
}
