package internal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRepo creates a git repo with one commit on branch main.
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-b", "main")
	// local identity: worktrees share the repo config, so commits made by
	// tests and by the mock agent inside worktrees also inherit it (CI
	// runners have no global git identity).
	git("config", "user.email", "t@t")
	git("config", "user.name", "t")
	os.WriteFile(filepath.Join(dir, "app.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	git("add", ".")
	git("commit", "-m", "init")
	return dir
}

func TestTopoOrdersDAG(t *testing.T) {
	tasks := []Task{
		{ID: "b", Deps: []string{"a"}},
		{ID: "c", Deps: []string{"a", "b"}},
		{ID: "a"},
	}
	layers, err := TopoOrders(tasks)
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 3 {
		t.Fatalf("expected 3 layers, got %d: %v", len(layers), layers)
	}
	if layers[0][0] != "a" || layers[1][0] != "b" || layers[2][0] != "c" {
		t.Fatalf("wrong order: %v", layers)
	}
}

func TestTopoOrdersDetectsCycle(t *testing.T) {
	tasks := []Task{
		{ID: "a", Deps: []string{"b"}},
		{ID: "b", Deps: []string{"a"}},
	}
	if _, err := TopoOrders(tasks); err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestConfigValidation(t *testing.T) {
	yaml := `
tasks:
  - id: t1
    prompt: do a thing
    agent: mock
  - id: t2
    prompt: depends
    agent: mock
    deps: [t1]
`
	p := filepath.Join(t.TempDir(), "tasks.yaml")
	os.WriteFile(p, []byte(yaml), 0o644)
	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Tasks) != 2 || cfg.Tasks[1].Deps[0] != "t1" {
		t.Fatalf("bad parse: %+v", cfg.Tasks)
	}
	// unknown dep must fail
	bad := strings.Replace(yaml, "deps: [t1]", "deps: [nope]", 1)
	os.WriteFile(p, []byte(bad), 0o644)
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("expected unknown-dep error")
	}
}

func TestWorktreeIsolationAndConflictReport(t *testing.T) {
	repo := initRepo(t)
	wm := NewWorktreeManager()

	// task A: two agents touch the same file -> conflict
	wtA, err := wm.Create("task-a", repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(wtA, "app.go"), []byte("package main\n\n// A was here\nfunc main() {}\n"), 0o644)
	if err := runGit(wtA, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if err := runGit(wtA, "commit", "-m", "task a"); err != nil {
		t.Fatal(err)
	}

	wtB, err := wm.Create("task-b", repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(wtB, "app.go"), []byte("package main\n\n// B was here\nfunc main() {}\n"), 0o644)
	if err := runGit(wtB, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if err := runGit(wtB, "commit", "-m", "task b"); err != nil {
		t.Fatal(err)
	}

	// main branch untouched (isolation guarantee)
	mainFile, _ := os.ReadFile(filepath.Join(repo, "app.go"))
	if strings.Contains(string(mainFile), "was here") {
		t.Fatal("main branch was polluted by task work")
	}

	// files changed per branch
	filesA, err := ChangedFiles(repo, "manyhands/task-a", "main")
	if err != nil || len(filesA) != 1 || filesA[0] != "app.go" {
		t.Fatalf("changed files A: %v %v", filesA, err)
	}

	// conflict report sees the overlap
	cfg := &Config{Tasks: []Task{
		{ID: "task-a", Repo: repo, Agent: "mock"},
		{ID: "task-b", Repo: repo, Agent: "mock"},
	}}
	st := &State{Tasks: map[string]*TaskState{
		"task-a": {Status: StatusDone, Branch: "manyhands/task-a"},
		"task-b": {Status: StatusDone, Branch: "manyhands/task-b"},
	}}
	rep := CollectChanges(cfg, st)
	if len(rep.Conflicts) != 1 || rep.Conflicts[0].File != "app.go" {
		t.Fatalf("expected 1 conflict on app.go, got %+v", rep.Conflicts)
	}
	if !strings.Contains(rep.Render(), "never auto-merges") {
		t.Fatal("report must state the no-auto-merge policy")
	}
}

func TestMergeConflictAbortsCleanly(t *testing.T) {
	repo := initRepo(t)
	// conflicting branches (both edit app.go, then merge one, then the other)
	for _, id := range []string{"a", "b"} {
		wm := NewWorktreeManager()
		wt, err := wm.Create(id, repo, "main")
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(wt, "app.go"), []byte(fmt.Sprintf("package main\n\n// %s\n", id)), 0o644)
		runGit(wt, "add", "-A")
		if err := runGit(wt, "commit", "-m", id); err != nil {
			t.Fatal(err)
		}
	}
	r1 := ApplyMerge("a", repo, "manyhands/a")
	if !r1.Applied {
		t.Fatalf("first merge should succeed: %+v", r1)
	}
	r2 := ApplyMerge("b", repo, "manyhands/b")
	if r2.Applied {
		t.Fatal("second merge should conflict")
	}
	// tree must be clean after abort (never dirty); ignore the .manyhands
	// worktree directory itself, which is intentionally untracked
	out, _ := gitOut(repo, "status", "--porcelain")
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" && !strings.Contains(line, ".manyhands") {
			t.Fatalf("merge abort left dirty tree: %q", out)
		}
	}
}

func TestMockAgentProducesChanges(t *testing.T) {
	dir := t.TempDir()
	res := MockAgent{}.Run(context.Background(), Task{ID: "m1", Prompt: "write tests"}, dir)
	if !res.OK {
		t.Fatalf("mock failed: %s", res.ErrDetail)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "mock-changes", "m1.txt"))
	if !strings.Contains(string(data), "m1") {
		t.Fatal("mock did not write its change")
	}
}
