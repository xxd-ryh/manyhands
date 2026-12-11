// Command manyhands is a declarative batch orchestrator for coding agents:
// one tasks.yaml, N isolated worktrees, parallel execution, aggregated diffs
// and a conflict report that never auto-merges.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/xxd-ryh/manyhands/internal"
)

func main() {
	// reorder so flags may appear anywhere: `merge x.yaml --yes` == `merge --yes x.yaml`
	os.Args = reorderFlags(os.Args, map[string]bool{"yes": true, "skip-done": true, "quiet": true})
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "merge":
		err = cmdMerge(os.Args[2:])
	case "bench":
		err = cmdBench(os.Args[2:])
	case "report":
		err = cmdReport(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println("manyhands", internal.Version)
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// reorderFlags keeps argv[1] (the subcommand) in place and moves
// "--flag [value]" tokens in the remaining args to the front, so the stdlib
// flag package (which stops at the first positional) sees them.
func reorderFlags(argv []string, boolFlags map[string]bool) []string {
	if len(argv) < 2 {
		return argv
	}
	var flags, rest []string
	i := 2
	for i < len(argv) {
		tok := argv[i]
		if strings.HasPrefix(tok, "-") && tok != "-" && tok != "--" {
			name := strings.TrimLeft(tok, "-")
			hasValue := strings.Contains(name, "=")
			if !hasValue && !boolFlags[name] && i+1 < len(argv) {
				flags = append(flags, tok, argv[i+1])
				i += 2
				continue
			}
			flags = append(flags, tok)
			i++
			continue
		}
		rest = append(rest, tok)
		i++
	}
	return append([]string{argv[0], argv[1]}, append(flags, rest...)...)
}

func usage() {
	fmt.Print(`manyhands — fire N coding agents from one YAML. Merge with confidence.

Usage:
  manyhands run <tasks.yaml> [--max N] [--skip-done] [--timeout S] [--quiet]
  manyhands merge <tasks.yaml> [--task ID]... [--yes]
  manyhands report <tasks.yaml>
  manyhands bench [--tasks N]

Commands:
  run     execute the batch: worktree isolation + parallel agents + live board
  merge   apply done task branches onto their base; conflicts are listed,
          never auto-merged
  report  show per-task changes and the file-overlap conflict matrix
  bench   reproducible serial-vs-parallel measurement (mock engine)

Docs: https://github.com/xxd-ryh/manyhands
`)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	maxP := fs.Int("max", 0, "max parallel agents")
	skipDone := fs.Bool("skip-done", true, "skip tasks completed in a previous run (idempotent)")
	timeout := fs.Int("timeout", 600, "default per-task timeout seconds")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: manyhands run <tasks.yaml>")
	}

	cfg, err := internal.LoadConfig(fs.Arg(0))
	if err != nil {
		return err
	}
	cfg.MaxParallel = *maxP
	cfg.SkipDone = *skipDone
	cfg.TimeoutSec = *timeout

	state := internal.LoadState(fs.Arg(0))
	board := internal.NewBoard()
	runner := &internal.Runner{Cfg: cfg, State: state, Board: board}

	if err := runner.RunBatch(context.Background()); err != nil {
		return err
	}
	printSummary(cfg, state)

	// exit non-zero when any task failed, so CI can gate on it
	for _, ts := range state.All() {
		if ts != nil && ts.Status == internal.StatusFailed {
			os.Exit(1)
		}
	}
	return nil
}

func cmdMerge(args []string) error {
	fs := flag.NewFlagSet("merge", flag.ExitOnError)
	yes := fs.Bool("yes", false, "apply merges for conflict-free tasks")
	taskFilter := fs.String("task", "", "merge only this task (repeatable via multiple flags not supported; use report first)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: manyhands merge <tasks.yaml>")
	}
	cfg, err := internal.LoadConfig(fs.Arg(0))
	if err != nil {
		return err
	}
	state := internal.LoadState(fs.Arg(0))
	rep := internal.CollectChanges(cfg, state)

	if len(rep.Conflicts) > 0 && !*yes {
		fmt.Print(rep.Render())
		fmt.Println("\nconflicting files detected - manyhands will not auto-merge them.")
		fmt.Println("resolve by hand, or merge only clean tasks: --task <id>")
		return nil
	}

	ids := make([]string, 0, len(rep.Branches))
	for id := range rep.Branches {
		if *taskFilter != "" && id != *taskFilter {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	conflictFree := map[string]bool{}
	for _, c := range rep.Conflicts {
		for _, id := range c.Tasks {
			conflictFree[id] = false
		}
	}
	for _, id := range rep.Branches {
		if _, ok := conflictFree[id]; !ok {
			conflictFree[id] = true
		}
	}

	applied := 0
	for _, id := range ids {
		if !conflictFree[id] && !*yes {
			fmt.Printf("  skip %s (touches conflicting files; merge manually)\n", id)
			continue
		}
		task := cfg.ByID(id)
		res := internal.ApplyMerge(id, task.Repo, rep.Branches[id])
		if res.Applied {
			applied++
			fmt.Printf("  merged %s (%s)\n", id, res.Branch)
		} else {
			fmt.Printf("  FAILED %s: %s\n", id, res.Conflict)
		}
	}
	fmt.Printf("\n%d task(s) merged onto their base branches. Review with git log.\n", applied)
	return nil
}

func cmdReport(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: manyhands report <tasks.yaml>")
	}
	cfg, err := internal.LoadConfig(args[0])
	if err != nil {
		return err
	}
	state := internal.LoadState(args[0])
	fmt.Print(internal.CollectChanges(cfg, state).Render())
	return nil
}

func cmdBench(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ExitOnError)
	n := fs.Int("tasks", 6, "number of mock tasks")
	fs.Parse(args)
	res := internal.RunBench(*n)
	fmt.Printf("manyhands bench (mock engine, %d tasks, real wall-clock)\n", res.Tasks)
	fmt.Printf("  serial:   %.2fs\n", res.SerialTime.Seconds())
	fmt.Printf("  parallel: %.2fs\n", res.ParallelWct.Seconds())
	fmt.Printf("  speedup:  %.2fx\n\n", res.Speedup)
	fmt.Println("reproduce: go install github.com/xxd-ryh/manyhands@latest && manyhands bench")
	return nil
}

func printSummary(cfg *internal.Config, state *internal.State) {
	var totalTok int
	var totalSec float64
	counts := map[internal.TaskStatus]int{}
	fmt.Println("\n── task summary ──")
	for _, t := range cfg.Tasks {
		ts := state.Get(t.ID)
		st := internal.StatusPending
		dur := ""
		if ts != nil {
			st = ts.Status
			if ts.DurationSec > 0 {
				dur = fmt.Sprintf(" %.1fs", ts.DurationSec)
			}
			totalTok += ts.TokenIn + ts.TokenOut
			totalSec += ts.DurationSec
		}
		counts[st]++
		fmt.Printf("  %-9s %s%s\n", st, t.ID, dur)
	}
	fmt.Printf("\nagents wall-clock total: %.1fs | est. tokens: %d | %s\n",
		totalSec, totalTok, countsLine(counts))
}

func countsLine(counts map[internal.TaskStatus]int) string {
	var parts []string
	order := []internal.TaskStatus{internal.StatusDone, internal.StatusFailed, internal.StatusSkipped, internal.StatusCancelled, internal.StatusPending, internal.StatusRunning}
	for _, st := range order {
		if c := counts[st]; c > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c, st))
		}
	}
	return strings.Join(parts, ", ")
}
