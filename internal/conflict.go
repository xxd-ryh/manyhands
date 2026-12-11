package internal

import (
	"fmt"
	"sort"
	"strings"
)

// FileOverlap records which tasks touched the same file.
type FileOverlap struct {
	File  string
	Tasks []string
}

// ConflictReport is the aggregate of per-task diffs across the batch.
type ConflictReport struct {
	Files     map[string][]string // file -> task ids that changed it
	Branches  map[string]string   // task id -> branch
	Conflicts []FileOverlap       // files touched by >= 2 tasks
}

// CollectChanges inspects each done task's branch against its base and
// builds the file->tasks map. Non-git/mock results are skipped silently.
func CollectChanges(cfg *Config, state *State) *ConflictReport {
	rep := &ConflictReport{
		Files:    map[string][]string{},
		Branches: map[string]string{},
	}
	for i := range cfg.Tasks {
		t := &cfg.Tasks[i]
		ts := state.Get(t.ID)
		if ts == nil || ts.Status != StatusDone || ts.Branch == "" {
			continue
		}
		files, err := ChangedFiles(t.Repo, ts.Branch, t.Base)
		if err != nil {
			continue
		}
		rep.Branches[t.ID] = ts.Branch
		for _, f := range files {
			rep.Files[f] = append(rep.Files[f], t.ID)
		}
	}
	for f, ids := range rep.Files {
		if len(ids) >= 2 {
			sort.Strings(ids)
			rep.Conflicts = append(rep.Conflicts, FileOverlap{File: f, Tasks: ids})
		}
	}
	sort.Slice(rep.Conflicts, func(i, j int) bool {
		return rep.Conflicts[i].File < rep.Conflicts[j].File
	})
	return rep
}

// Render prints the human-readable aggregate: per-task changes + conflict
// matrix. Conflicts NEVER auto-merge; the report is the deliverable.
func (rep *ConflictReport) Render() string {
	var b strings.Builder
	b.WriteString("── per-task changes ──\n")
	tasks := make([]string, 0, len(rep.Branches))
	for id := range rep.Branches {
		tasks = append(tasks, id)
	}
	sort.Strings(tasks)
	for _, id := range tasks {
		var files []string
		for f, ids := range rep.Files {
			if contains(ids, id) {
				files = append(files, f)
			}
		}
		sort.Strings(files)
		fmt.Fprintf(&b, "  %s (%s):\n", id, rep.Branches[id])
		if len(files) == 0 {
			b.WriteString("    (no file changes)\n")
		}
		for _, f := range files {
			fmt.Fprintf(&b, "    M %s\n", f)
		}
	}

	if len(rep.Conflicts) == 0 {
		b.WriteString("\n── conflicts ──\n  none: no file touched by two tasks. Safe to merge.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\n── conflicts: %d file(s) touched by multiple tasks ──\n", len(rep.Conflicts))
	b.WriteString("  (manyhands never auto-merges conflicting work; resolve by hand)\n")
	for _, c := range rep.Conflicts {
		fmt.Fprintf(&b, "  ! %s\n      touched by: %s\n", c.File, strings.Join(c.Tasks, ", "))
	}
	return b.String()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
