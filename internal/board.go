package internal

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// ANSI colors. Windows Terminal / modern conhost support VT sequences.
const (
	cReset = "\x1b[0m"
	cDim   = "\x1b[2m"
	cRed   = "\x1b[31m"
	cGreen = "\x1b[32m"
	cYel   = "\x1b[33m"
	cCyan  = "\x1b[36m"
	cBold  = "\x1b[1m"
)

// Board is a lightweight live progress board: one line per task, refreshed
// in place. No external TUI dependency; degrades gracefully when stdout is
// not a terminal (CI logs stay readable).
type Board struct {
	mu       sync.Mutex
	total    int
	lines    []string
	active   map[string]time.Time
	startAt  time.Time
	nonTTY   bool
	finished bool
}

func NewBoard() *Board { return &Board{} }

func (b *Board) Init(total int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.total = total
	b.active = map[string]time.Time{}
	b.startAt = time.Now()
	b.nonTTY = !isTTY(os.Stdout)
	b.lines = []string{}
	fmt.Fprintf(os.Stderr, "%smanyhands: %d tasks queued%s\n", cBold, total, cReset)
}

// Update refreshes one task's status line.
func (b *Board) Update(id string, st TaskStatus, d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st == StatusRunning {
		b.active[id] = time.Now()
	} else {
		delete(b.active, id)
	}
	b.redrawLocked(id, st, d)
}

func (b *Board) redrawLocked(id string, st TaskStatus, d time.Duration) {
	line := ""
	switch st {
	case StatusRunning:
		elapsed := ""
		if t0, ok := b.active[id]; ok {
			elapsed = fmt.Sprintf(" %.0fs", time.Since(t0).Seconds())
		}
		line = fmt.Sprintf("%s▶ %s%s%s%s", cCyan, cBold, id, cReset, elapsed)
	case StatusDone:
		line = fmt.Sprintf("%s✔ %s%s %sdone%s", cGreen, cReset, id, cDim, elapsedSuffix(d))
	case StatusFailed:
		line = fmt.Sprintf("%s✘ %s%s %sfailed%s", cRed, cReset, id, cDim, elapsedSuffix(d))
	case StatusSkipped:
		line = fmt.Sprintf("%s● %s%s %sskipped (already done)%s", cYel, cReset, id, cDim, "")
	case StatusPending, StatusCancelled:
		line = fmt.Sprintf("%s· %s%s", cDim, id, cReset)
	}
	if b.nonTTY {
		fmt.Fprintf(os.Stderr, "manyhands: %s\n", plain(line))
		return
	}
	b.lines = append(b.lines, line)
	// erase previous lines and reprint the tail
	maxLines := 24
	start := 0
	if len(b.lines) > maxLines {
		start = len(b.lines) - maxLines
	}
	var sb strings.Builder
	sb.WriteString("\r\x1b[2K")
	for i := 1; i < len(b.lines)-start; i++ {
		sb.WriteString("\x1b[1A\x1b[2K")
	}
	for _, l := range b.lines[start:] {
		sb.WriteString(l + "\x1b[2K\n")
	}
	fmt.Fprint(os.Stderr, sb.String())
}

func (b *Board) Finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	b.finished = true
	if !b.nonTTY {
		fmt.Fprintf(os.Stderr, "\r\x1b[2K")
	}
	fmt.Fprintf(os.Stderr, "%sbatch finished in %.1fs%s\n", cBold, time.Since(b.startAt).Seconds(), cReset)
}

func elapsedSuffix(d time.Duration) string {
	if d > 0 {
		return fmt.Sprintf(" (%.1fs)", d.Seconds())
	}
	return ""
}

func plain(s string) string {
	// strip ANSI for non-TTY logs
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
