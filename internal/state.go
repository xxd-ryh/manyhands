package internal

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// TaskStatus is the lifecycle of one task within a batch run.
type TaskStatus string

const (
	StatusPending    TaskStatus = "pending"
	StatusRunning    TaskStatus = "running"
	StatusDone       TaskStatus = "done"
	StatusFailed     TaskStatus = "failed"
	StatusSkipped    TaskStatus = "skipped" // idempotent: already done in checkpoint
	StatusCancelled  TaskStatus = "cancelled"
)

// TaskState is the persisted per-task state used for resume/idempotency.
type TaskState struct {
	Status      TaskStatus `json:"status"`
	Branch      string     `json:"branch,omitempty"`
	Worktree    string     `json:"worktree,omitempty"`
	DurationSec float64    `json:"duration_sec,omitempty"`
	TokenIn     int        `json:"token_in,omitempty"`
	TokenOut    int        `json:"token_out,omitempty"`
	Error       string     `json:"error,omitempty"`
	FinishedAt  string     `json:"finished_at,omitempty"`
}

// State is the batch checkpoint: resume-safe, crash-safe.
type State struct {
	BatchID   string               `json:"batch_id"`
	YAMLPath  string               `json:"yaml_path"`
	StartedAt string               `json:"started_at"`
	Tasks     map[string]*TaskState `json:"tasks"`
	mu        sync.Mutex           `json:"-"`
	path      string               `json:"-"`
}

// LoadState reads (or initializes) the checkpoint next to the yaml.
func LoadState(yamlPath string) *State {
	dir := filepath.Dir(yamlPath)
	s := &State{
		YAMLPath:  yamlPath,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Tasks:     map[string]*TaskState{},
		path:      filepath.Join(dir, ".manyhands-state.json"),
	}
	if raw, err := os.ReadFile(s.path); err == nil {
		var prev State
		if json.Unmarshal(raw, &prev) == nil && prev.Tasks != nil {
			s.Tasks = prev.Tasks
			s.StartedAt = prev.StartedAt
			s.BatchID = prev.BatchID
		}
	}
	if s.BatchID == "" {
		s.BatchID = fmt.Sprintf("b%d", time.Now().Unix())
	}
	return s
}

// Path returns the checkpoint file location.
func (s *State) Path() string { return s.path }

// Get returns the state of one task (nil if absent).
func (s *State) Get(id string) *TaskState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Tasks[id]
}

// Set updates and flushes one task state.
func (s *State) Set(id string, ts *TaskState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Tasks[id] = ts
	s.flushLocked()
}

// DoneTaskIDs lists ids recorded as done in any previous run.
func (s *State) DoneTaskIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for id, ts := range s.Tasks {
		if ts.Status == StatusDone {
			out = append(out, id)
		}
	}
	return out
}

// All returns a copy of all task states.
func (s *State) All() map[string]*TaskState {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make(map[string]*TaskState, len(s.Tasks))
	for k, v := range s.Tasks {
		cp[k] = v
	}
	return cp
}

func (s *State) flushLocked() {
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, s.path)
	}
}
