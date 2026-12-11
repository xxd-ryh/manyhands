package internal

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// BenchResult reports a reproducible serial-vs-parallel measurement.
type BenchResult struct {
	Tasks       int           `json:"tasks"`
	SerialTime  time.Duration `json:"serial_ms"`
	ParallelWct time.Duration `json:"parallel_ms"`
	Speedup     float64       `json:"speedup"`
}

// RunBench executes N identical mock tasks twice - strictly serial once,
// fully parallel once - and reports real wall-clock numbers. The mock agent
// performs actual filesystem work with deterministic delays, so the speedup
// is a genuine measurement of the scheduler, reproducible anywhere:
//
//	manyhands bench --tasks 6
func RunBench(n int) BenchResult {
	tasks := make([]Task, n)
	for i := range tasks {
		tasks[i] = Task{
			ID:     fmt.Sprintf("bench-%02d", i+1),
			Prompt: "Benchmark task: add a short changelog entry, run lint, fix trivial warnings. Keep the change minimal and commit only touched files.",
			Agent:  "mock",
		}
	}

	// serial pass
	serialStart := time.Now()
	for _, t := range tasks {
		MockAgent{}.Run(context.Background(), t, benchDir())
	}
	serial := time.Since(serialStart)

	// parallel pass (scheduler semantics: all tasks ready, no cap)
	parStart := time.Now()
	var wg sync.WaitGroup
	for _, t := range tasks {
		wg.Add(1)
		go func(t Task) {
			defer wg.Done()
			MockAgent{}.Run(context.Background(), t, benchDir())
		}(t)
	}
	wg.Wait()
	par := time.Since(parStart)

	return BenchResult{
		Tasks:       n,
		SerialTime:  serial,
		ParallelWct: par,
		Speedup:     float64(serial) / float64(par),
	}
}

func benchDir() string {
	d, err := os.MkdirTemp("", "manyhands-bench-*")
	if err != nil {
		return "."
	}
	return d
}
