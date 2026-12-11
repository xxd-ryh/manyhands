# Installing manyhands (agent-readable)

This file is written for both humans and coding agents (Claude Code, Codex,
Aider) that need to install and verify manyhands without asking questions.

## Decision tree

### 1. Is Go installed (>= 1.22)?

```bash
go version
```

- **Yes** → go to step 2.
- **No** → install Go: https://go.dev/dl/ then go to step 2.

### 2. Install

```bash
go install github.com/xxd-ryh/manyhands@latest
```

If `go install` fails behind a proxy:

```bash
git clone https://github.com/xxd-ryh/manyhands
cd manyhands && go build -o manyhands .
```

Put the resulting binary on PATH or call it by full path.

### 3. Verify (no accounts, no API keys needed)

```bash
manyhands bench --tasks 4   # expect a speedup > 1.0x
manyhands version           # expect: manyhands 0.1.0
```

### 4. First real run

- Create `tasks.yaml` (copy `tasks.example.yaml`).
- Prefer a first run with `agent: mock` — it exercises the full pipeline
  (worktrees, parallelism, report, merge) without calling any LLM.
- Switch `agent:` to `claude` / `codex` / `aider` per task. Each agent CLI must
  be installed and authenticated **before** `manyhands run`:

| agent | install | non-interactive check |
|---|---|---|
| claude | https://claude.com/claude-code | `claude -p "say ok"` |
| codex | `npm i -g @openai/codex` | `codex exec "say ok"` |
| aider | `pip install aider-chat` | `aider --version` |

- If an agent CLI is missing, manyhands fails that task with
  `<agent> not found on PATH` and other tasks continue.

### 5. Common failures

| symptom | fix |
|---|---|
| `dependency cycle detected` | fix `deps:` in tasks.yaml (printed chain) |
| `not a git repository` | `repo:` path must be a git repo |
| merge says FAILED | run `manyhands report` and resolve conflicts by hand |
| tasks re-run instead of skipping | pass `--skip-done` (default on for `run`) |

## Safety notes

- Worktrees and branches live under `<repo>/.manyhands/` and
  `manyhands/<task>` branches; delete them with `git worktree prune` +
  `git branch -D manyhands/<task>` after merging.
- manyhands never pushes, never force-merges, never deletes your branches.
