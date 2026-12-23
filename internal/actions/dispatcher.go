package actions

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Task is a parsed, actionable request.
type Task struct {
	Type   string            `json:"type"`
	Args   map[string]string `json:"args"`
	Reply  string            `json:"reply"`
}

// Handler executes a task and returns a spoken reply.
type Handler func(t Task) string

// Dispatcher routes tasks to handlers.
type Dispatcher struct {
	handlers map[string]Handler
	notesPath string
}

func NewDispatcher(notesPath string) *Dispatcher {
	d := &Dispatcher{handlers: make(map[string]Handler), notesPath: notesPath}
	d.handlers["note"] = d.handleNote
	d.handlers["timer"] = d.handleTimer
	d.handlers["greeting"] = func(t Task) string { return "Hello! How can I help?" }
	d.handlers["unknown"] = func(t Task) string {
		return "I can't do that yet."
	}
	return d
}

func (d *Dispatcher) Dispatch(t Task) string {
	h, ok := d.handlers[t.Type]
	if !ok {
		return "I can't do that yet."
	}
	reply := h(t)
	if reply == "" {
		reply = t.Reply
	}
	if reply == "" {
		reply = "Done."
	}
	return reply
}

func (d *Dispatcher) handleNote(t Task) string {
	text := t.Args["text"]
	if text == "" {
		text = t.Reply
	}
	if text == "" {
		return "What should I note?"
	}
	f, err := os.OpenFile(d.notesPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return "Couldn't save the note."
	}
	defer f.Close()
	fmt.Fprintf(f, "%s: %s\n", time.Now().Format("2006-01-02 15:04"), text)
	return "Noted: " + text
}

func (d *Dispatcher) handleTimer(t Task) string {
	dur := t.Args["duration"]
	if dur == "" {
		return "How long should the timer be?"
	}
	// parse simple "N minutes" / "N seconds"
	var n int
	var unit string
	fmt.Sscanf(dur, "%d %s", &n, &unit)
	if n <= 0 {
		return "I didn't catch the duration."
	}
	var dur2 time.Duration
	if strings.HasPrefix(unit, "min") {
		dur2 = time.Duration(n) * time.Minute
	} else {
		dur2 = time.Duration(n) * time.Second
	}
	go func() {
		time.Sleep(dur2)
		// In a real impl, speak via TTS; here just log.
		fmt.Printf("\n[Timer] %s elapsed\n", dur)
	}()
	return fmt.Sprintf("Timer set for %s.", dur)
}