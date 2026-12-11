<h1 align="center">manyhands</h1>

<p align="center">
  <b>Fire N coding agents from one YAML. Merge with confidence.</b><br>
  A declarative batch orchestrator for Claude Code / Codex / Aider:
  worktree isolation, parallel dispatch, live board, aggregated diffs
  and a conflict report that <b>never auto-merges</b>.
</p>

<p align="center">
  <a href="#-quick-start">Quick start</a> ·
  <a href="#-how-conflicts-are-handled">Conflict handling</a> ·
  <a href="#-benchmark">Benchmark</a> ·
  <a href="#-why-manyhands">Why</a>
</p>

---

You run coding agents all day, and one at a time is slow: three tasks = one hour
of coffee. Opening three terminals yourself gives you three agents fighting over
the same checkout — and three diffs to reconcile by hand at 1am.

**manyhands** is the missing loop between "one agent at a time" and "10 terminals
of chaos":

```yaml
# tasks.yaml — three tasks, two repos, one file
tasks:
  - id: migrate-auth
    agent: claude          # claude | codex | aider | mock
    repo: ./services/auth
    prompt: Migrate password hashing from bcrypt to argon2id...

  - id: upgrade-deps
    agent: codex
    repo: ./services/billing
    prompt: Upgrade patch-level deps and fix build errors...

  - id: changelog
    agent: mock
    repo: ./services/billing
    deps: [upgrade-deps]   # DAG: waits for upgrade-deps
```

```bash
manyhands run tasks.yaml
```

```
manyhands: ✔ migrate-auth done (214.3s)
manyhands: ✔ upgrade-deps done (312.8s)
manyhands: ▶ changelog 12s
manyhands: ✔ changelog done (41.2s)
```

Each task gets its own **git worktree + branch** — main stays untouched until you
merge. Agents can't stomp on each other, and `manyhands report` shows exactly
what each task changed, plus which files two tasks both touched.

## 🚀 Quick start

```bash
go install github.com/xxd-ryh/manyhands@latest
manyhands run tasks.example.yaml      # mock agents: zero risk, any machine
```

Or build from source:

```bash
git clone https://github.com/xxd-ryh/manyhands && cd manyhands
go build -o manyhands .
```

Point `tasks.yaml` at your real repos with `agent: claude` / `agent: codex` /
`agent: aider` and the same pipeline runs your real CLIs non-interactively.
See [INSTALL.md](INSTALL.md) (also written for agents to install it themselves).

## 🧯 How conflicts are handled

This is the part that keeps you up at night, so it gets its own section.

1. **Isolation prevents most conflicts before they exist.** Every task works in
   its own worktree + `manyhands/<task>` branch. Nobody sees anyone else's edits.
2. **Deterministic conflict detection.** After the batch, `manyhands report`
   diffs every task branch against its base and builds the file → tasks map.
   Any file touched by ≥ 2 tasks lands in the conflict list — no LLM judgment,
   pure `git diff --name-only` facts.
3. **Never auto-merge.** `manyhands merge` applies only conflict-free branches.
   Conflicting work is listed with the task ids that overlap and left for you.
   If a merge hits a conflict, it aborts immediately — your tree is never left
   dirty.
4. **Planner guidance.** Declare `expected_files` per task; the report calls out
   overlaps so you can split tasks by module before burning tokens.

## 📊 Benchmark

Self-reported speedups are worthless without a script, so the benchmark is a
subcommand:

```bash
$ manyhands bench --tasks 6
manyhands bench (mock engine, 6 tasks, real wall-clock)
  serial:   2.66s
  parallel: 0.44s
  speedup:  5.99x
```

The mock agent does real filesystem work with deterministic delays — the 5.99x
on 6 tasks is a genuine measurement of the scheduler, identical on your machine
(CI runs it on every commit). For real-agent benchmarks, point the same
harness at `agent: claude` / `codex` on the same repo; the per-task timings and
estimated token counts are in the run summary and `.manyhands-state.json`.

## 🧩 Features

| | |
|---|---|
| **Declarative batch** | one `tasks.yaml`; every run is a reproducible operation |
| **Worktree isolation** | automatic `git worktree add` per task; main untouched |
| **Parallel + DAG** | tasks run as soon as their deps finish; cycle detection with a readable error |
| **Live board** | per-task status, elapsed time; plain-log mode for CI |
| **Mixed agent pool** | different tasks can use different agents (claude/codex/aider/mock) |
| **Conflict report** | per-task diffs + file-overlap matrix; **never auto-merges** |
| **Idempotent re-runs** | `--skip-done` skips tasks already completed (checkpoint persisted) |
| **Resume after crash** | `.manyhands-state.json` checkpoint; worktrees/branches are cleaned or reused |
| **Timeouts** | per-task and batch-level; failed tasks don't poison the batch |
| **Cost visibility** | per-task duration + estimated tokens in the summary |

## 🤖 Why "manyhands"

*Many hands make light work.* Also: every task is a hand, and the warden — sorry,
the foreman — makes sure nobody saws the same board twice. (See our sibling
project [axwarden](https://github.com/xxd-ryh/axwarden) for GUI-level agent safety.)

**Engine-agnostic by design**: manyhands is the orchestration layer, not a fork of
any agent. Adapters live behind one tiny interface — upstream CLI changes touch
one file. If Claude Code ships native parallelism tomorrow, manyhands still
gives you cross-repo batches, mixed agents, DAG deps, idempotency and the
conflict report in one place.

## 🛠 Development

```bash
go test ./...
go build -o manyhands . && manyhands bench --tasks 4
```

## License

MIT
