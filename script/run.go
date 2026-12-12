package script

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/cakesmith/meshwork/meshwork"
)

// Observer receives each successful committed transition.
type Observer func(transition meshwork.AtomicTransition)

// Session advances an instantiated plan in ready waves. Callers may inspect
// public outputs or add later public inputs between calls to Advance.
type Session struct {
	plan    Plan
	runtime *meshwork.Runtime
	done    map[string]bool
	observe Observer
}

// NewSession creates a driver for an already instantiated plan.
func NewSession(plan Plan, runtime *meshwork.Runtime, observe Observer) *Session {
	return &Session{plan: plan, runtime: runtime, done: map[string]bool{}, observe: observe}
}

// Complete reports whether every transition committed successfully.
func (s *Session) Complete() bool { return len(s.done) == len(s.plan.Graph.Transitions) }

// Advance starts every currently enabled transition, waits for that ready wave,
// and reports whether work progressed.
func (s *Session) Advance(ctx context.Context) (bool, error) {
	transitions := append([]meshwork.AtomicTransition(nil), s.plan.Graph.Transitions...)
	sort.Slice(transitions, func(i, j int) bool { return transitions[i].Name < transitions[j].Name })
	type started struct {
		transition meshwork.AtomicTransition
		attempt    *meshwork.Attempt
	}
	// Snapshot the wave before launching work. A fast completion must
	// not change the current wave or hide an early public output.
	available := map[string]bool{}
	for _, p := range s.runtime.Snapshot() {
		if p.State == "full" {
			available[p.Name] = true
		}
	}
	var ready []started
	for _, transition := range transitions {
		if s.done[transition.Name] {
			continue
		}
		enabled := true
		for _, n := range transition.Inputs {
			if _, ok := available[n]; !ok {
				enabled = false
				break
			}
		}
		if !enabled {
			continue
		}
		attempt, err := s.runtime.Start(ctx, transition.Name)
		if errors.Is(err, meshwork.ErrNotEnabled) {
			continue
		}
		if err != nil {
			return false, err
		}
		ready = append(ready, started{transition: transition, attempt: attempt})
	}
	if len(ready) == 0 {
		return false, nil
	}
	var first error
	for _, item := range ready {
		if err := item.attempt.Wait(ctx); err != nil {
			if first == nil {
				first = fmt.Errorf("%s failed: %w", item.transition.Implementation, err)
			}
			continue
		}
		s.done[item.transition.Name] = true
		if s.observe != nil {
			s.observe(item.transition)
		}
	}
	return true, first
}

// RunOneShot executes every transition in an acyclic plan once. Independent
// ready transitions start together. The supplied runtime may use local or
// remote executors; all reservation and commit semantics remain in Meshwork.
func RunOneShot(ctx context.Context, plan Plan, runtime *meshwork.Runtime, observe Observer) error {
	session := NewSession(plan, runtime, observe)
	for !session.Complete() {
		progress, err := session.Advance(ctx)
		if err != nil {
			return err
		}
		if !progress {
			return fmt.Errorf("script stalled before every transition completed")
		}
	}
	return nil
}
