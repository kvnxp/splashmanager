// Package logbuf is the app's log ring buffer: process output, process
// events and relay request lines, pushed to the UI as they land.
package logbuf

import (
	"sync"
	"time"
)

const maxLines = 2000

// Line is one log line.
type Line struct {
	Source string `json:"source"` // process | engine | api | app
	At     string `json:"at"`
	Text   string `json:"text"`
}

// Buffer is a bounded FIFO.
type Buffer struct {
	mu    sync.Mutex
	lines []Line
	subs  []chan Line
}

// New creates a buffer prefilled with nothing.
func New() *Buffer { return &Buffer{} }

// Push appends a line and notifies subscribers.
func (b *Buffer) Push(source, text string) {
	if text == "" {
		return
	}
	// split multi-line dumps
	for _, l := range splitLines(text) {
		line := Line{Source: source, At: time.Now().Format("15:04:05"), Text: l}
		b.mu.Lock()
		b.lines = append(b.lines, line)
		if len(b.lines) > maxLines {
			b.lines = b.lines[len(b.lines)-maxLines:]
		}
		subs := append([]chan Line(nil), b.subs...)
		b.mu.Unlock()
		for _, ch := range subs {
			select {
			case ch <- line:
			default: // slow subscriber drops
			}
		}
	}
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Recent returns the last n lines (0 = all buffered).
func (b *Buffer) Recent(n int) []Line {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 || n > len(b.lines) {
		n = len(b.lines)
	}
	out := make([]Line, n)
	copy(out, b.lines[len(b.lines)-n:])
	return out
}

// Clear empties the buffer. Subscribers stay subscribed: lines pushed
// after the clear are delivered (and buffered) as usual.
func (b *Buffer) Clear() {
	b.mu.Lock()
	b.lines = nil
	b.mu.Unlock()
}

// Subscribe returns a channel of new lines.
func (b *Buffer) Subscribe() chan Line {
	ch := make(chan Line, 256)
	b.mu.Lock()
	b.subs = append(b.subs, ch)
	b.mu.Unlock()
	return ch
}

// Unsubscribe drops a subscriber channel.
func (b *Buffer) Unsubscribe(ch chan Line) {
	b.mu.Lock()
	for i, c := range b.subs {
		if c == ch {
			b.subs = append(b.subs[:i], b.subs[i+1:]...)
			break
		}
	}
	b.mu.Unlock()
}
