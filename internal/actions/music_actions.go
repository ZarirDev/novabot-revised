package actions

import (
	"fmt"

	"novabot/internal/music"
)

// MusicActionHandlers holds music-specific action handlers.
type MusicActionHandlers struct {
	player *music.Player
}

func NewMusicActionHandlers(player *music.Player) *MusicActionHandlers {
	return &MusicActionHandlers{player: player}
}

// Play searches for and plays the first matching track. If something is
// already loaded but paused, it resumes playback instead of searching again.
func (m *MusicActionHandlers) Play(query string) string {
	if m.player == nil {
		return "Music player is not available."
	}

	// If there's already something loaded but paused, just resume.
	status := m.player.Status()
	if !status.Idle && status.Paused {
		if err := m.player.SetPause(false); err != nil {
			return "Failed to resume playback."
		}
		return "Resumed playback."
	}

	if query == "" {
		return "What should I play?"
	}

	tracks, err := music.Search(query, 1)
	if err != nil {
		return "Search failed for " + query + "."
	}
	if len(tracks) == 0 {
		return "I couldn't find anything matching " + query + "."
	}

	track := tracks[0]
	if err := m.player.Load(track.URL); err != nil {
		return "Playback failed for " + track.Title + "."
	}
	return "Now playing: " + track.Title + " by " + track.Artist
}

// Pause pauses playback.
func (m *MusicActionHandlers) Pause() string {
	if m.player == nil {
		return "Music player is not available."
	}
	if err := m.player.SetPause(true); err != nil {
		return "Failed to pause playback."
	}
	return "Paused."
}

// Resume resumes playback.
func (m *MusicActionHandlers) Resume() string {
	if m.player == nil {
		return "Music player is not available."
	}
	if err := m.player.SetPause(false); err != nil {
		return "Failed to resume playback."
	}
	return "Resumed playback."
}

// Stop stops playback entirely.
func (m *MusicActionHandlers) Stop() string {
	if m.player == nil {
		return "Music player is not available."
	}
	if err := m.player.StopPlayback(); err != nil {
		return "Failed to stop playback."
	}
	return "Stopped."
}

// IsPlaying returns true if something is loaded and not paused.
func (m *MusicActionHandlers) IsPlaying() bool {
	if m.player == nil {
		return false
	}
	s := m.player.Status()
	return !s.Idle && !s.Paused
}

// PauseSilently pauses playback without returning a spoken reply.
func (m *MusicActionHandlers) PauseSilently() error {
	if m.player == nil {
		return fmt.Errorf("music player not available")
	}
	return m.player.SetPause(true)
}

// ResumeSilently resumes playback without returning a spoken reply.
func (m *MusicActionHandlers) ResumeSilently() error {
	if m.player == nil {
		return fmt.Errorf("music player not available")
	}
	return m.player.SetPause(false)
}

var _ = fmt.Sprintf
