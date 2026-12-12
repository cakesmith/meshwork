package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/cakesmith/meshwork/script"
	"os"
	"path/filepath"
)

// A waiting file is consumed before work starts. An interrupted run never
// silently repeats commands. This protocol assumes a private local directory.
type waitState struct {
	Pending []receipt
	Run     string
	Marking script.Checkpoint
	Policy  string
}
type waitStore struct {
	dir     string
	state   waitState
	resumed bool
}

func openWait(dir, policy string) (*waitStore, error) {
	s := &waitStore{dir: dir}
	err := os.Mkdir(dir, 0700)
	fresh := err == nil
	if !fresh && !os.IsExist(err) {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(dir, "lock"), 0700); err != nil {
		return nil, fmt.Errorf("state already locked or inaccessible: %w", err)
	}
	success := false
	defer func() {
		if !success {
			s.close()
		}
	}()
	if fresh {
		var id [24]byte
		if _, err := rand.Read(id[:]); err != nil {
			return nil, err
		}
		s.state = waitState{Run: hex.EncodeToString(id[:]), Policy: policy}
	} else {
		data, err := os.ReadFile(filepath.Join(dir, "waiting.json"))
		if err != nil {
			return nil, fmt.Errorf("no waiting checkpoint (completed or interrupted run): %w", err)
		}
		var saved struct {
			Payload json.RawMessage
			Digest  string
		}
		if json.Unmarshal(data, &saved) != nil || saved.Digest != fmt.Sprintf("%x", sha256.Sum256(saved.Payload)) || json.Unmarshal(saved.Payload, &s.state) != nil || s.state.Run == "" || s.state.Policy != policy {
			return nil, fmt.Errorf("invalid state or changed execution policy")
		}
		s.resumed = true
	}
	success = true
	return s, nil
}
func (s *waitStore) close() { _ = os.Remove(filepath.Join(s.dir, "lock")) }
func (s *waitStore) claim() error {
	if !s.resumed {
		return nil
	}
	return os.Rename(filepath.Join(s.dir, "waiting.json"), filepath.Join(s.dir, "claimed.json"))
}
func (s *waitStore) save(session *script.Session) error {
	c, err := session.Checkpoint()
	if err != nil {
		return err
	}
	s.state.Marking = c
	b, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(struct {
		Payload json.RawMessage
		Digest  string
	}{b, fmt.Sprintf("%x", sha256.Sum256(b))})
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, "waiting.json"))
}
