package internal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// RunResult captures what one agent run produced.
type RunResult struct {
	OK        bool
	Output    string
	TokenIn   int
	TokenOut  int
	Duration  time.Duration
	ErrDetail string
}

// Agent is a pluggable coding-CLI adapter. Adapters translate one Task into
// a concrete non-interactive CLI invocation; upstream CLI changes only touch
// this file.
type Agent interface {
	Name() string
	// Run executes the task inside the given working directory.
	Run(ctx context.Context, task Task, workdir string) RunResult
}

// ---------------------------------------------------------------- mock ----

// MockAgent simulates a coding agent deterministically: it appends to a file
// named after the task, sleeps briefly, and reports fixed token counts.
// It powers tests, the benchmark, and agent-less evaluation on any machine.
type MockAgent struct{}

func (MockAgent) Name() string { return "mock" }

func (MockAgent) Run(ctx context.Context, task Task, workdir string) RunResult {
	start := time.Now()
	// each task writes its own change file, mirroring how real agents touch
	// task-scoped files inside their worktree
	dir := filepath.Join(workdir, "mock-changes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return RunResult{OK: false, ErrDetail: err.Error(), Duration: time.Since(start)}
	}
	out := filepath.Join(dir, sanitizeID(task.ID)+".txt")
	f, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return RunResult{OK: false, ErrDetail: err.Error(), Duration: time.Since(start)}
	}
	fmt.Fprintf(f, "task %s: %s\n", task.ID, firstLine(task.Prompt))
	f.Close()
	// commit inside the worktree so diffs and conflict detection see the
	// change; inline identity so it works on CI runners with no git config
	if _, err := gitOut(workdir, "rev-parse", "--is-inside-work-tree"); err == nil {
		if err := runGit(workdir, "add", "-A"); err == nil {
			_ = runGit(workdir, "-c", "user.name=manyhands-mock",
				"-c", "user.email=manyhands@localhost",
				"commit", "-m", "manyhands(mock): "+task.ID)
		}
	}
	select {
	case <-ctx.Done():
		return RunResult{OK: false, ErrDetail: "cancelled", Duration: time.Since(start)}
	case <-time.After(mockDuration(task)):
	}
	return RunResult{OK: true, Output: "mock agent finished " + task.ID,
		TokenIn: 1200, TokenOut: 800, Duration: time.Since(start)}
}

func sanitizeID(id string) string {
	return strings.NewReplacer("/", "-", " ", "_", "\\", "-").Replace(id)
}

// mockDuration derives a deterministic sleep from the prompt length so the
// benchmark measures real wall-clock parallelism, not a fixed stub.
func mockDuration(task Task) time.Duration {
	n := len(task.Prompt)
	if n > 300 {
		n = 300
	}
	return time.Duration(300+n) * time.Millisecond
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ------------------------------------------------------------ claude code ----

// ClaudeAgent runs `claude` in non-interactive print mode.
type ClaudeAgent struct{ Bin string }

func (a ClaudeAgent) Name() string { return "claude" }

func (a ClaudeAgent) Run(ctx context.Context, task Task, workdir string) RunResult {
	return runCLI(ctx, a.bin(), []string{"-p", task.Prompt, "--output-format", "text"}, workdir)
}

func (a ClaudeAgent) bin() string {
	if a.Bin != "" {
		return a.Bin
	}
	return "claude"
}

// ------------------------------------------------------------------ codex ----

// CodexAgent runs `codex exec` (non-interactive mode).
type CodexAgent struct{ Bin string }

func (a CodexAgent) Name() string { return "codex" }

func (a CodexAgent) Run(ctx context.Context, task Task, workdir string) RunResult {
	return runCLI(ctx, a.bin(), []string{"exec", "--full-auto", task.Prompt}, workdir)
}

func (a CodexAgent) bin() string {
	if a.Bin != "" {
		return a.Bin
	}
	return "codex"
}

// ------------------------------------------------------------------ aider ----

// AiderAgent runs `aider --message` non-interactively.
type AiderAgent struct{ Bin string }

func (a AiderAgent) Name() string { return "aider" }

func (a AiderAgent) Run(ctx context.Context, task Task, workdir string) RunResult {
	return runCLI(ctx, a.bin(), []string{"--yes", "--message", task.Prompt}, workdir)
}

func (a AiderAgent) bin() string {
	if a.Bin != "" {
		return a.Bin
	}
	return "aider"
}

// ---------------------------------------------------------------- plumbing ----

func runCLI(ctx context.Context, bin string, args []string, workdir string) RunResult {
	start := time.Now()
	if _, err := exec.LookPath(bin); err != nil {
		return RunResult{OK: false, ErrDetail: fmt.Sprintf("%s not found on PATH (install it or use agent: mock)", bin), Duration: time.Since(start)}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workdir
	out, err := cmd.CombinedOutput()
	res := RunResult{Output: truncate(string(out), 8000), Duration: time.Since(start)}
	if err != nil {
		if ctx.Err() != nil {
			res.ErrDetail = "timeout or cancelled"
			return res
		}
		res.OK = false
		res.ErrDetail = err.Error()
		return res
	}
	res.OK = true
	res.TokenIn, res.TokenOut = estimateTokens(res.Output)
	return res
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…(truncated)"
}

// estimateTokens is a coarse throughput estimate from output size; the cost
// report marks it as estimated, never as an authoritative meter.
func estimateTokens(out string) (int, int) {
	words := len(strings.Fields(out))
	return words * 6, words * 2
}

// AgentFor returns the adapter for a task, erroring on unknown agents.
func AgentFor(name string) (Agent, error) {
	switch strings.ToLower(name) {
	case "mock":
		return MockAgent{}, nil
	case "claude", "claude-code":
		return ClaudeAgent{}, nil
	case "codex":
		return CodexAgent{}, nil
	case "aider":
		return AiderAgent{}, nil
	default:
		return nil, fmt.Errorf("unknown agent %q (supported: mock, claude, codex, aider)", name)
	}
}

// PlatformNote is used by docs/tests.
func PlatformNote() string { return runtime.GOOS }
