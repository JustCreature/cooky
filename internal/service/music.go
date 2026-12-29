package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/spotify"
)

// TopicMusic is published when something else plays, or in another way.
const TopicMusic = "music"

// Spotify counts requests, so the server asks rarely, and only while a screen is open.
const (
	pollPlaying = 10 * time.Second
	pollIdle    = 30 * time.Second
	pollScreens = 2 * time.Second        // how soon a newly opened screen is noticed; asks nobody
	settle      = 500 * time.Millisecond // Spotify needs a moment until it reports a change
)

// Music controls Spotify and remembers what plays, so that all screens share one connection.
type Music struct {
	spotify *spotify.Client
	hub     *events.Hub
	wake    chan struct{}

	mu    sync.Mutex
	state domain.Music
}

// NewMusic returns a Music service.
func NewMusic(client *spotify.Client, hub *events.Hub) *Music {
	s := &Music{spotify: client, hub: hub, wake: make(chan struct{}, 1), state: domain.Music{Configured: client.ClientID != ""}}
	s.takeAccounts()
	return s
}

// State returns what plays, as far as the server knows.
func (s *Music) State() domain.Music {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// update changes the state and tells the screens if anything is different.
func (s *Music) update(change func(*domain.Music)) {
	s.mu.Lock()
	before := s.state
	change(&s.state)
	changed := !reflect.DeepEqual(s.state, before)
	s.mu.Unlock()
	if changed {
		s.hub.Publish(TopicMusic)
	}
}

// LoginURL returns the Spotify page where someone signs in.
func (s *Music) LoginURL() (string, error) {
	if !s.State().Configured {
		return "", fmt.Errorf("%w: SPOTIFY_CLIENT_ID is not set", domain.ErrUnavailable)
	}
	return s.spotify.LoginURL(), nil
}

// FinishLogin completes the sign-in. The refusal is why Spotify sent no code; a person who cancels is not an error.
func (s *Music) FinishLogin(ctx context.Context, state, code, refusal string) error {
	if refusal == "access_denied" {
		s.spotify.CancelLogin(state)
		return nil
	}
	err := s.changed(s.spotify.FinishLogin(ctx, state, code))
	if err == nil {
		s.update(func(m *domain.Music) { m.Problem = "" }) // signing in fails for an account that Spotify refuses
	}
	return err
}

// UseAccount lets another account play that has signed in before.
func (s *Music) UseAccount(id string) error { return s.changed(s.spotify.Use(id)) }

// ForgetAccount removes an account. When it was the one that plays, nobody is connected until someone chooses another one.
func (s *Music) ForgetAccount(id string) error { return s.changed(s.spotify.Forget(id)) }

func (s *Music) changed(err error) error {
	if err == nil {
		s.takeAccounts()
		s.refreshSoon()
	}
	return err
}

// takeAccounts shows who has signed in. What another account played is no longer true.
func (s *Music) takeAccounts() {
	accounts := s.spotify.Accounts()
	s.update(func(m *domain.Music) {
		before := active(*m)
		if m.Accounts = accounts; active(*m) != before {
			*m = domain.Music{Configured: m.Configured, Accounts: accounts}
		}
		m.Connected = m.Configured && active(*m) != ""
	})
}

// active is the id of the account that plays, if any.
func active(m domain.Music) string {
	if at := slices.IndexFunc(m.Accounts, func(a domain.MusicAccount) bool { return a.Active }); at >= 0 {
		return m.Accounts[at].ID
	}
	return ""
}

// Music commands.
const (
	MusicPlay     = "play"
	MusicPause    = "pause"
	MusicNext     = "next"
	MusicPrevious = "previous"
)

// Command plays, pauses or skips.
func (s *Music) Command(ctx context.Context, command string) error {
	run, after := s.spotify.Play, func(m *domain.Music) { m.Playing = true }
	switch command {
	case MusicPause:
		run, after = s.spotify.Pause, func(m *domain.Music) { m.Playing = false }
	case MusicNext:
		run = s.spotify.Next
	case MusicPrevious:
		run = s.spotify.Previous
	}
	return s.do(func() error { return run(ctx) }, after)
}

// SetVolume changes the volume of the active speaker.
func (s *Music) SetVolume(ctx context.Context, percent int) error {
	return s.do(func() error { return s.spotify.SetVolume(ctx, percent) }, func(m *domain.Music) { m.Speaker.Volume = percent })
}

// Speakers lists the devices that are online.
func (s *Music) Speakers(ctx context.Context) ([]domain.Speaker, error) {
	var speakers []domain.Speaker
	err := s.ask(func() (err error) {
		speakers, err = s.spotify.Speakers(ctx)
		return err
	})
	return speakers, err
}

// MoveTo continues the music on another speaker.
func (s *Music) MoveTo(ctx context.Context, speaker string) error {
	return s.do(func() error { return s.spotify.MoveTo(ctx, speaker) }, func(*domain.Music) {})
}

// do shows the expected result at once and lets Spotify confirm it a moment later.
func (s *Music) do(command func() error, after func(*domain.Music)) error {
	if err := s.ask(command); err != nil {
		return err
	}
	s.update(after)
	s.refreshSoon()
	return nil
}

// ask sends something to Spotify, and remembers whether it accepts the account.
func (s *Music) ask(send func() error) error {
	account := active(s.State())
	err := send()
	problem := ""
	switch {
	case errors.Is(err, spotify.ErrSignedOut):
		s.takeAccounts()
		return err
	case errors.Is(err, spotify.ErrUnknownAccount): // removed from the dashboard since the sign-in
		problem = "Spotify refuses this account"
	case err != nil:
		return err
	}
	s.update(func(m *domain.Music) {
		if active(*m) == account { // nobody has chosen another one meanwhile
			m.Problem = problem
		}
	})
	return err
}

func (s *Music) refreshSoon() {
	select {
	case s.wake <- struct{}{}:
	default: // already awake
	}
}

// Run keeps the state up to date until ctx ends.
func (s *Music) Run(ctx context.Context) {
	if err := s.spotify.Identify(ctx); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "the owner of the spotify account stays unknown until the next start", "err", err)
	}
	s.takeAccounts()
	var next time.Time // when Spotify may be asked again
	for {
		if s.hub.Watched() && s.State().Connected && !time.Now().Before(next) {
			next = time.Now().Add(s.refresh(ctx))
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			next = time.Time{}
			select {
			case <-ctx.Done():
				return
			case <-time.After(settle):
			}
		case <-time.After(pollScreens):
		}
	}
}

// refresh asks Spotify what plays and returns how long to wait until the next time.
func (s *Music) refresh(ctx context.Context) time.Duration {
	account := active(s.State())
	var now spotify.Playback
	if err := s.ask(func() (err error) {
		now, err = s.spotify.Playback(ctx)
		return err
	}); err != nil {
		var limit *spotify.LimitError
		if errors.As(err, &limit) {
			slog.WarnContext(ctx, "spotify limit reached", "wait", limit.Wait)
			return max(limit.Wait, pollIdle)
		}
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "spotify playback failed", "err", err)
		}
		return pollIdle
	}
	s.update(func(m *domain.Music) {
		if m.Connected && active(*m) == account { // nobody has chosen another one meanwhile
			now.Configured, now.Connected, now.Accounts = true, true, m.Accounts
			*m = now.Music
		}
	})
	if !now.Playing {
		return pollIdle
	}
	return min(pollPlaying, max(now.Left, 0)+time.Second)
}
