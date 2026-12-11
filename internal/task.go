package internal

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Task is one unit of agent work, declared in tasks.yaml.
type Task struct {
	ID      string   `yaml:"id"`
	Prompt  string   `yaml:"prompt"`
	Agent   string   `yaml:"agent"`             // claude | codex | aider | mock
	Repo    string   `yaml:"repo"`              // path to git repo; defaults to "."
	Base    string   `yaml:"base"`              // base branch for worktree; defaults to current HEAD
	Deps    []string `yaml:"deps"`              // task IDs that must finish first
	Timeout int      `yaml:"timeout_sec"`       // per-task hard timeout; 0 = global default
	Files   []string `yaml:"expected_files"`    // optional hint used by the planner (informational)
}

// Config is the whole tasks.yaml.
type Config struct {
	Tasks       []Task `yaml:"tasks"`
	MaxParallel int    `yaml:"max_parallel"`        // 0 = unlimited
	TimeoutSec  int    `yaml:"default_timeout_sec"` // global default (600)
	SkipDone    bool   `yaml:"skip_done"`           // idempotent: skip tasks already completed per checkpoint
}

// LoadConfig reads and validates a tasks.yaml.
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate enforces structural rules beyond the DAG.
func (c *Config) Validate() error {
	if len(c.Tasks) == 0 {
		return fmt.Errorf("tasks.yaml declares no tasks")
	}
	seen := map[string]bool{}
	for i := range c.Tasks {
		t := &c.Tasks[i]
		if t.ID == "" {
			return fmt.Errorf("task #%d: missing id", i+1)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate task id %q", t.ID)
		}
		seen[t.ID] = true
		if t.Prompt == "" {
			return fmt.Errorf("task %q: missing prompt", t.ID)
		}
		if t.Agent == "" {
			t.Agent = "mock"
		}
		if t.Repo == "" {
			t.Repo = "."
		}
		abs, err := filepath.Abs(t.Repo)
		if err != nil {
			return fmt.Errorf("task %q: bad repo path: %w", t.ID, err)
		}
		t.Repo = abs
	}
	for _, t := range c.Tasks {
		for _, d := range t.Deps {
			if !seen[d] {
				return fmt.Errorf("task %q depends on unknown task %q", t.ID, d)
			}
		}
	}
	return nil
}

// ByID returns a pointer to the task with the given id (or nil).
func (c *Config) ByID(id string) *Task {
	for i := range c.Tasks {
		if c.Tasks[i].ID == id {
			return &c.Tasks[i]
		}
	}
	return nil
}
