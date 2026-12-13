package script

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/cakesmith/meshwork/meshwork"
)

// Checkpoint captures a quiescent session. Its host owns exclusive access
// to the runtime during save and restore, including public output tokens.
type Checkpoint struct {
	PlanHash string
	Done     []string
	Tokens   map[string]meshwork.Token
}

func (p Plan) fingerprint() string {
	data, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// Checkpoint records the actual marking, including private places.
func (s *Session) Checkpoint() (Checkpoint, error) {
	c := Checkpoint{PlanHash: s.plan.fingerprint(), Tokens: map[string]meshwork.Token{}}
	for _, t := range s.plan.Graph.Transitions {
		if s.done[t.Name] {
			c.Done = append(c.Done, t.Name)
		}
	}
	for _, p := range s.runtime.Snapshot() {
		switch p.State {
		case "empty":
		case "full":
			token, ok := s.runtime.Token(p.Name)
			if !ok {
				return Checkpoint{}, fmt.Errorf("marking changed at %s", p.Name)
			}
			c.Tokens[p.Name] = token
		default:
			return Checkpoint{}, fmt.Errorf("cannot checkpoint busy place %s", p.Name)
		}
	}
	return c, nil
}

// Restore loads a checkpoint into a fresh, empty session. Discard the
// session on error. The returned set includes already consumed public inputs.
func (s *Session) Restore(c Checkpoint) (map[string]bool, error) {
	if len(s.done) != 0 || c.PlanHash != s.plan.fingerprint() {
		return nil, fmt.Errorf("checkpoint does not match fresh session and plan")
	}
	for _, p := range s.runtime.Snapshot() {
		if p.State != "empty" {
			return nil, fmt.Errorf("restore requires an empty runtime")
		}
	}
	done := map[string]bool{}
	for _, name := range c.Done {
		done[name] = true
	}
	produced, consumed := map[string]bool{}, map[string]bool{}
	count := 0
	for _, t := range s.plan.Graph.Transitions {
		if done[t.Name] {
			count++
			for _, p := range t.Inputs {
				consumed[p] = true
			}
			for _, p := range t.Outputs {
				produced[p] = true
			}
		}
	}
	if count != len(c.Done) {
		return nil, fmt.Errorf("invalid checkpoint transition list")
	}
	supplied := map[string]bool{}
	for name := range s.plan.Boundary.Inputs {
		p := "/script/" + name
		if _, ok := c.Tokens[p]; ok || consumed[p] {
			supplied[name] = true
			produced[p] = true
		}
	}
	for _, p := range s.plan.Graph.Places {
		_, exists := c.Tokens[p.Name]
		if (consumed[p.Name] && !produced[p.Name]) || exists != (produced[p.Name] && !consumed[p.Name]) {
			return nil, fmt.Errorf("inconsistent checkpoint place %s", p.Name)
		}
	}
	for n, t := range c.Tokens {
		if err := s.runtime.Restore(n, t); err != nil {
			return nil, err
		}
	}
	s.done = done
	return supplied, nil
}
