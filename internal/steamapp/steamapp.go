// WinDoof
// Copyright (C) 2026  Marcel Joachim Kloubert
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

// Package steamapp runs Windows Steam in the shared prefix "steam": it
// installs Steam, applies the fixes of installed games and lists them.
package steamapp

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	// PrefixName is the name of the shared Steam prefix.
	PrefixName = "steam"
	// ProfileName is the graphics profile of the Steam prefix.
	ProfileName = "steam"
)

// Service works with the Steam prefix.
type Service struct {
	D    launch.Deps
	Out  io.Writer        // status output (nil: none)
	Warn io.Writer        // warnings (nil: Out)
	Now  func() time.Time // nil: time.Now
	// PollInterval is how often the watcher of Open looks for new games
	// (0: every 5 seconds).
	PollInterval time.Duration
	// StopWait is how long Stop waits for Steam to end (0: 20 seconds).
	StopWait time.Duration
	// FlushWait is how long sync waits for Wine to save the registry before
	// a backup (0: 20 seconds).
	FlushWait time.Duration
	// ReadyWait is how long Run waits for a Steam it started (0: 60
	// seconds). ReadyInterval is how often it checks (0: every second).
	ReadyWait     time.Duration
	ReadyInterval time.Duration
	// CancelWait is how long Open lets Steam shut down after a cancel
	// before it ends Steam hard (0: 10 seconds).
	CancelWait time.Duration
	// SetupWait is how long Setup waits for the programs that the Steam
	// installer started (0: 120 seconds).
	SetupWait time.Duration
}

const (
	defaultPollInterval  = 5 * time.Second
	defaultStopWait      = 20 * time.Second
	defaultFlushWait     = 20 * time.Second
	defaultReadyWait     = 60 * time.Second
	defaultReadyInterval = time.Second
	defaultCancelWait    = 10 * time.Second
	defaultSetupWait     = 120 * time.Second
)

// orDefault returns v, or def if v is not set.
func orDefault(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

func (s Service) flushWait() time.Duration  { return orDefault(s.FlushWait, defaultFlushWait) }
func (s Service) readyWait() time.Duration  { return orDefault(s.ReadyWait, defaultReadyWait) }
func (s Service) cancelWait() time.Duration { return orDefault(s.CancelWait, defaultCancelWait) }
func (s Service) setupWait() time.Duration  { return orDefault(s.SetupWait, defaultSetupWait) }
func (s Service) readyInterval() time.Duration {
	return orDefault(s.ReadyInterval, defaultReadyInterval)
}

func (s Service) pollInterval() time.Duration { return orDefault(s.PollInterval, defaultPollInterval) }
func (s Service) stopWait() time.Duration     { return orDefault(s.StopWait, defaultStopWait) }

func (s Service) warn() io.Writer {
	if s.Warn != nil {
		return s.Warn
	}
	return s.out()
}

// deps returns D with the clock and output of s.
func (s Service) deps() launch.Deps {
	d := s.D
	if s.Now != nil {
		d.Now = s.Now
		d.Prefixes.Now = s.Now
	}
	if s.Out != nil {
		d.Out = s.Out
	}
	return d
}

func (s Service) now() time.Time {
	switch {
	case s.Now != nil:
		return s.Now()
	case s.D.Now != nil:
		return s.D.Now()
	}
	return time.Now()
}

func (s Service) out() io.Writer {
	if s.Out != nil {
		return s.Out
	}
	return io.Discard
}

// prefixDir is the unix path of the Steam prefix.
func (s Service) prefixDir() string { return s.D.Layout.Prefix(PrefixName) }

// SteamDir returns the unix path of the Steam folder in the prefix (the
// default folder of Valve's installer).
func (s Service) SteamDir() string {
	return filepath.Join(s.prefixDir(), "drive_c", "Program Files (x86)", "Steam")
}

// steamEntry turns the [steam] table into a fix entry, so its registry
// values follow the same revision rules as fixes.
func steamEntry(m index.SteamManifest) fixes.Entry {
	return fixes.Entry{ID: fixes.SteamFixID, Revision: m.Revision, Registry: m.Registry, Source: "index"}
}

// loadState loads the state of the Steam prefix and checks its kind.
func (s Service) loadState() (prefix.State, error) {
	if !s.D.Prefixes.Exists(PrefixName) {
		return prefix.State{}, ui.ErrSteamNotInstalled
	}
	st, err := s.D.Prefixes.Load(PrefixName)
	if err != nil {
		return prefix.State{}, err
	}
	if st.Kind != prefix.KindSteam {
		return prefix.State{}, ui.ErrSteamPrefixKind(PrefixName, st.Kind)
	}
	return st, nil
}

// lazyLog opens the log file of the Steam prefix only when something is
// written. So a sync that has nothing to do leaves no log behind (the
// watcher syncs every few seconds, and only the newest logs are kept).
type lazyLog struct {
	d     launch.Deps
	f     *os.File
	tried bool
}

// file returns the open log file, or nil if it cannot be opened.
func (l *lazyLog) file() *os.File {
	if !l.tried {
		l.tried = true
		if f, err := launch.OpenLog(l.d, PrefixName); err == nil {
			l.f = f
		}
	}
	return l.f
}

func (l *lazyLog) Write(p []byte) (int, error) {
	if f := l.file(); f != nil {
		return f.Write(p)
	}
	return len(p), nil
}

func (l *lazyLog) Close() {
	if l.f != nil {
		l.f.Close()
	}
}
