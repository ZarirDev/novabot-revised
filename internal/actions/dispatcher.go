package actions

import (
	"fmt"
	"os"
	"strings"
	"time"

	"novabot/internal/music"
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
	music    *MusicActionHandlers
	notes    string
}

func NewDispatcher(notesPath string, mp *music.Player) *Dispatcher {
	d := &Dispatcher{
		handlers: make(map[string]Handler),
		music:    NewMusicActionHandlers(mp),
		notes:    notesPath,
	}
	d.handlers["note"] = d.handleNote
	d.handlers["timer"] = d.handleTimer
	d.handlers["greeting"] = func(t Task) string { return "Hello! How can I help?" }
	d.handlers["play"] = d.handlePlay
	d.handlers["pause"] = d.handlePause
	d.handlers["resume"] = d.handleResume
	d.handlers["stop"] = d.handleStop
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
	f, err := os.OpenFile(d.notes, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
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
	var n int
	var unit string
	fmt.Sscanf(dur, "%d %s", &n, &unit)
	if n <= 0 {
		return "I didn't catch the duration."
	}
	var d2 time.Duration
	if unit == "minute" || unit == "minutes" || unit == "min" {
		d2 = time.Duration(n) * time.Minute
	} else {
		d2 = time.Duration(n) * time.Second
	}
	go func() {
		time.Sleep(d2)
		fmt.Printf("\n[Timer] %s elapsed\n", dur)
	}()
	return fmt.Sprintf("Timer set for %s.", dur)
}

func (d *Dispatcher) handlePlay(t Task) string {
	text := t.Args["text"]
	if text == "" {
		text = t.Reply
	}
	query := trimPlayPrefix(text)
	return d.music.Play(query)
}

func (d *Dispatcher) handlePause(t Task) string {
	return d.music.Pause()
}

func (d *Dispatcher) handleResume(t Task) string {
	return d.music.Resume()
}

func (d *Dispatcher) handleStop(t Task) string {
	return d.music.Stop()
}

// trimPlayPrefix removes a leading "play" (case-insensitive) from the query.
func trimPlayPrefix(text string) string {
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(strings.ToLower(text), "play")
	return strings.TrimSpace(text)
}

// MusicPlaying returns true if music is currently playing (not idle, not paused).
func (d *Dispatcher) MusicPlaying() bool {
	if d.music == nil {
		return false
	}
	return d.music.IsPlaying()
}

// PauseMusic pauses music playback silently.
func (d *Dispatcher) PauseMusic() error {
	if d.music == nil {
		return fmt.Errorf("music player not available")
	}
	return d.music.PauseSilently()
}

// ResumeMusic resumes music playback silently.
func (d *Dispatcher) ResumeMusic() error {
	if d.music == nil {
		return fmt.Errorf("music player not available")
	}
	return d.music.ResumeSilently()
}