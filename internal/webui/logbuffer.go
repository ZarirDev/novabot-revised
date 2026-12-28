package webui

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

// LogBuffer is a ring buffer of recent log lines, exposed via the webui.
type LogBuffer struct {
	mu    sync.Mutex
	lines []string
	cap   int
}

func NewLogBuffer(cap int) *LogBuffer {
	return &LogBuffer{cap: cap}
}

func (b *LogBuffer) Write(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, line)
	if len(b.lines) > b.cap {
		b.lines = b.lines[len(b.lines)-b.cap:]
	}
}

func (b *LogBuffer) Last(n int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 || n > len(b.lines) {
		n = len(b.lines)
	}
	out := make([]string, n)
	copy(out, b.lines[len(b.lines)-n:])
	return out
}

// BufferHandler wraps a slog.Handler and mirrors records into a LogBuffer.
type BufferHandler struct {
	inner slog.Handler
	buf   *LogBuffer
}

func NewBufferHandler(inner slog.Handler, buf *LogBuffer) *BufferHandler {
	return &BufferHandler{inner: inner, buf: buf}
}

func (h *BufferHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *BufferHandler) Handle(ctx context.Context, r slog.Record) error {
	h.buf.Write(fmt.Sprintf("%s %s %s", r.Time.Format("15:04:05"), r.Level.String(), r.Message))
	return h.inner.Handle(ctx, r)
}

func (h *BufferHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &BufferHandler{inner: h.inner.WithAttrs(attrs), buf: h.buf}
}

func (h *BufferHandler) WithGroup(name string) slog.Handler {
	return &BufferHandler{inner: h.inner.WithGroup(name), buf: h.buf}
}
