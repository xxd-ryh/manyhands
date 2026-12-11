package internal

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// WorktreeManager owns the .manyhands-worktrees directory inside each repo.
type WorktreeManager struct {
	DirName string
}

func NewWorktreeManager() *WorktreeManager { return &WorktreeManager{DirName: ".manyhands"} }

func (m *WorktreeManager) dir(repo string) string {
	return filepath.Join(repo, m.DirName)
}

// IsRepo checks that path is inside a git repository.
func IsRepo(path string) bool {
	cmd := exec.Command("git", "-C", path, "rev-parse", "--git-dir")
	return cmd.Run() == nil
}

// Create makes an isolated worktree + branch for a task and returns its path.
func (m *WorktreeManager) Create(taskID, repo, base string) (string, error) {
	if !IsRepo(repo) {
		return "", fmt.Errorf("%s is not a git repository", repo)
	}
	wtDir := m.dir(repo)
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		return "", err
	}
	branch := "manyhands/" + sanitize(taskID)
	wtPath := filepath.Join(wtDir, sanitize(taskID))
	if base == "" {
		base = "HEAD"
	}
	// idempotent: drop leftovers from a crashed previous run
	_ = runGit(repo, "worktree", "remove", "--force", wtPath)
	_ = runGit(repo, "branch", "-D", branch)
	if err := runGit(repo, "worktree", "add", "-b", branch, wtPath, base); err != nil {
		return "", fmt.Errorf("worktree add: %w", err)
	}
	return wtPath, nil
}

// Remove deletes a task's worktree (branch is kept for merging/inspection).
func (m *WorktreeManager) Remove(taskID, repo string) error {
	wtPath := filepath.Join(m.dir(repo), sanitize(taskID))
	if err := runGit(repo, "worktree", "remove", "--force", wtPath); err != nil {
		// tolerate already-gone worktrees
		return nil
	}
	return nil
}

// ChangedFiles lists files a task's branch touched relative to base.
func ChangedFiles(repo, branch, base string) ([]string, error) {
	if base == "" {
		base = "HEAD"
	}
	out, err := gitOut(repo, "diff", "--name-only", base+"..."+branch)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

// MergeResult summarizes applying one task branch onto the base.
type MergeResult struct {
	TaskID   string
	Branch   string
	Applied  bool
	Conflict string // non-empty when merge conflicts
}

// ApplyMerge merges a task branch into the current branch of repo.
// On conflict it aborts the merge immediately - never leave a dirty tree.
func ApplyMerge(taskID, repo, branch string) MergeResult {
	res := MergeResult{TaskID: taskID, Branch: branch}
	// inline identity: merge commits need an author even on CI runners
	// that have no global git config
	err := runGit(repo,
		"-c", "user.name=manyhands", "-c", "user.email=manyhands@localhost",
		"merge", "--no-ff", "--no-edit", branch)
	if err != nil {
		_ = runGit(repo, "merge", "--abort")
		res.Conflict = "merge failed; conflicts (if any) left unapplied, tree aborted back to clean"
		return res
	}
	res.Applied = true
	return res
}

func sanitize(id string) string {
	r := strings.NewReplacer("/", "-", " ", "_", "\\", "-", ":", "-")
	return r.Replace(id)
}

func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
