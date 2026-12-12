package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/cakesmith/meshwork/meshwork"
	"github.com/cakesmith/meshwork/script"
)

type undoRule struct {
	Step    string
	Command []string
}
type receipt struct {
	Step    string
	Outputs map[string]json.RawMessage
}
type compensation struct {
	commands map[string][]string
	policy   string
	pending  []receipt
}

func loadCompensation(path string, p script.Plan, retries map[string]script.RetryPolicy) (*compensation, error) {
	c := &compensation{commands: map[string][]string{}}
	if path == "" {
		return c, nil
	}
	data, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var rules []undoRule
	if e = decoder.Decode(&rules); e != nil || len(rules) == 0 || decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected a list of compensation rules")
	}
	known := map[string]bool{}
	for _, step := range p.Graph.Transitions {
		known[step.Name] = true
	}
	for _, r := range rules {
		if !known[r.Step] || c.commands[r.Step] != nil || len(r.Command) == 0 || r.Command[0] == "" {
			return nil, fmt.Errorf("invalid or duplicate compensation for %s", r.Step)
		}
		if _, ok := retries[r.Step]; ok {
			return nil, fmt.Errorf("cannot auto-retry a compensated action %s", r.Step)
		}
		if _, e := exec.LookPath(r.Command[0]); e != nil {
			return nil, e
		}
		c.commands[r.Step] = r.Command
	}
	c.policy = fmt.Sprintf("|undo:%x", sha256.Sum256(data))
	return c, nil
}

// Called after a successful atomic commit, before the next group can
// consume its outputs. Only explicit rules authorize a compensating action.
func (c *compensation) record(t meshwork.AtomicTransition, r *meshwork.Runtime) {
	if c.commands[t.Name] == nil {
		return
	}
	entry := receipt{Step: t.Name, Outputs: map[string]json.RawMessage{}}
	for i, p := range t.Outputs {
		tok, _ := r.Token(p)
		entry.Outputs[t.OutputPorts[i]] = tok.Data
	}
	c.pending = append(c.pending, entry)
}

func (c *compensation) rollback(parent context.Context, cause error, log io.Writer) error {
	problems := []error{cause}
	for i := len(c.pending) - 1; i >= 0; i-- {
		entry := c.pending[i]
		cmd := c.commands[entry.Step]
		if len(cmd) == 0 {
			problems = append(problems, fmt.Errorf("missing undo for %s", entry.Step))
			continue
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 30*time.Second)
		task := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
		task.WaitDelay = time.Second
		data, e := json.Marshal(entry)
		if e == nil {
			task.Stdin = bytes.NewReader(data)
			task.Stderr = log
			e = task.Run()
		}
		cancel()
		if e != nil {
			problems = append(problems, fmt.Errorf("compensating %s failed, reconcile manually: %w", entry.Step, e))
		} else {
			fmt.Fprintln(log, "compensated", entry.Step)
		}
	}
	c.pending = nil
	return errors.Join(problems...)
}
