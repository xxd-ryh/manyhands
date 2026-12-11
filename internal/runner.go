package internal

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Runner schedules tasks across agents with worktree isolation, honoring
// DAG deps, max_parallel, timeouts, checkpoints and idempotent skips.
type Runner struct {
	Cfg     *Config
	State   *State
	Board   *Board
	Verbose bool
}

// RunBatch executes the whole config and returns per-task final states.
func (r *Runner) RunBatch(ctx context.Context) error {
	layers, err := TopoOrders(r.Cfg.Tasks)
	if err != nil {
		return err
	}
	r.Board.Init(len(r.Cfg.Tasks))

	maxP := r.Cfg.MaxParallel
	if maxP <= 0 {
		maxP = len(r.Cfg.Tasks)
	}

	var wg sync.WaitGroup
	for _, layer := range layers {
		sem := make(chan struct{}, maxP)
		for _, id := range layer {
			task := r.Cfg.ByID(id)
			if task == nil {
				return fmt.Errorf("internal: task %s vanished", id)
			}
			// idempotency: skip tasks already done in a previous run
			if r.Cfg.SkipDone {
				if prev := r.State.Get(id); prev != nil && prev.Status == StatusDone {
					r.State.Set(id, &TaskState{Status: StatusSkipped})
					r.Board.Update(id, StatusSkipped, 0)
					continue
				}
			}
			wg.Add(1)
			go func(t *Task) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				r.runOne(ctx, t)
			}(task)
		}
		wg.Wait()
	}
	r.Board.Finish()
	return nil
}

func (r *Runner) runOne(ctx context.Context, task *Task) {
	ts := &TaskState{Status: StatusRunning}
	r.State.Set(task.ID, ts)
	r.Board.Update(task.ID, StatusRunning, 0)

	agent, err := AgentFor(task.Agent)
	if err != nil {
		r.fail(task.ID, err.Error())
		return
	}

	wt := NewWorktreeManager()
	workdir := task.Repo
	branch := ""
	if task.Agent != "mock" || r.Cfg.useWorktrees() {
		wtp, err := wt.Create(task.ID, task.Repo, task.Base)
		if err != nil {
			r.fail(task.ID, err.Error())
			return
		}
		workdir = wtp
		branch = "manyhands/" + sanitize(task.ID)
	}

	timeout := time.Duration(task.Timeout) * time.Second
	if timeout == 0 {
		timeout = time.Duration(r.Cfg.TimeoutSec) * time.Second
	}
	if timeout == 0 {
		timeout = 600 * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	res := agent.Run(tctx, *task, workdir)

	ts = &TaskState{
		Branch:      branch,
		Worktree:    workdir,
		DurationSec: round2(res.Duration.Seconds()),
		TokenIn:     res.TokenIn,
		TokenOut:    res.TokenOut,
	}
	if res.OK {
		ts.Status = StatusDone
		ts.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		r.State.Set(task.ID, ts)
		r.Board.Update(task.ID, StatusDone, res.Duration)
	} else {
		ts.Status = StatusFailed
		ts.Error = res.ErrDetail
		r.State.Set(task.ID, ts)
		r.Board.Update(task.ID, StatusFailed, res.Duration)
	}
}

func (r *Runner) fail(id, msg string) {
	r.State.Set(id, &TaskState{Status: StatusFailed, Error: msg})
	r.Board.Update(id, StatusFailed, 0)
}

func (c *Config) useWorktrees() bool { return true }

func round2(f float64) float64 { return float64(int(f*100)) / 100 }
