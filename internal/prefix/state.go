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

package prefix

import (
	"slices"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
)

// KindSteam is the kind of the shared Steam prefix.
const KindSteam = "steam"

// State is stored as prefix.json inside every prefix.
type State struct {
	Name           string            `json:"name"`
	Kind           string            `json:"kind"` // "auto", "app" or "steam"
	RuntimeID      string            `json:"runtime_id"`
	WoW64New       bool              `json:"wow64_new"`
	Components     map[string]string `json:"components"`
	AppliedFixes   map[string]int    `json:"applied_fixes"`
	Deps           []string          `json:"deps"`
	WindowsVersion string            `json:"windows_version,omitempty"` // last value set with winecfg -v
	Created        time.Time         `json:"created"`
	LastUsed       time.Time         `json:"last_used"`
	WindoofVersion string            `json:"windoof_version"`
	LastExe        string            `json:"last_exe"` // absolute path, set by launch.Run
	// Profile is the graphics profile of the prefix (empty: none). With a
	// profile, launch uses its components instead of choosing a backend.
	Profile string `json:"profile,omitempty"`
	// ProfileComponents are the components of the profile in index order.
	ProfileComponents []string `json:"profile_components,omitempty"`
	// ProfileFilters holds one entry for every component of the profile.
	// Like the component versions, the profile is pinned when the prefix is
	// created. An index update never changes it; `windoof upgrade steam`
	// will change it.
	ProfileFilters map[string]index.ProfileFilter `json:"profile_filters,omitempty"`
	// SteamApplied records the fixes that sync applied per Steam app:
	// AppID, then fix ID, then revision. One fix can match several games,
	// and each game needs its own per-program values.
	SteamApplied map[int]map[string]int `json:"steam_applied,omitempty"`
	// SteamGameComponents records the game file components ("name@version")
	// that the applied fix revision of a Steam app wants, per AppID. Sync
	// uses it to place the files into the game folder.
	SteamGameComponents map[int][]string `json:"steam_game_components,omitempty"`
	// SteamHeld holds back fixes that `windoof upgrade steam --rollback`
	// undid: AppID, then fix ID, then the revision that was undone. Sync
	// does not apply that revision (or an older one) again. A newer
	// revision in the index clears the hold and is applied.
	SteamHeld map[int]map[string]int `json:"steam_held,omitempty"`
	// SteamChanges records fixes that sync applied again in a newer
	// revision, oldest first. Only the newest maxSteamChanges are kept.
	SteamChanges []SteamChange `json:"steam_changes,omitempty"`
}

// maxSteamChanges is how many SteamChanges a State keeps.
const maxSteamChanges = 20

// SteamChange says that the fix FixID for the Steam app AppID went from
// revision From to revision To at time At.
type SteamChange struct {
	AppID int       `json:"appid"`
	FixID string    `json:"fix_id"`
	From  int       `json:"from"`
	To    int       `json:"to"`
	At    time.Time `json:"at"`
}

// addSteamChange appends c and drops the oldest changes beyond the limit.
func (s *State) addSteamChange(c SteamChange) {
	s.SteamChanges = append(s.SteamChanges, c)
	if n := len(s.SteamChanges) - maxSteamChanges; n > 0 {
		s.SteamChanges = slices.Clone(s.SteamChanges[n:])
	}
}

// applied returns the revision of fix id that was applied for appid, and
// whether it was applied. appid 0 means the prefix itself (AppliedFixes).
func (s *State) applied(appid int, id string) (int, bool) {
	if appid == 0 {
		rev, ok := s.AppliedFixes[id]
		return rev, ok
	}
	rev, ok := s.SteamApplied[appid][id]
	return rev, ok
}

// setApplied records revision rev of fix id for appid (0: the prefix).
func (s *State) setApplied(appid int, id string, rev int) {
	if appid == 0 {
		if s.AppliedFixes == nil {
			s.AppliedFixes = map[string]int{}
		}
		s.AppliedFixes[id] = rev
		return
	}
	if s.SteamApplied == nil {
		s.SteamApplied = map[int]map[string]int{}
	}
	if s.SteamApplied[appid] == nil {
		s.SteamApplied[appid] = map[string]int{}
	}
	s.SteamApplied[appid][id] = rev
}

// SteamGameComponentsFor returns the game file components that the applied
// fix revision of appid wants. It is nil when there are none.
func (s State) SteamGameComponentsFor(appid int) []string {
	return s.SteamGameComponents[appid]
}

// setGameComponents records the wanted components of appid. An empty list
// deletes the record, and an empty map becomes nil. appid 0 never records.
func (s *State) setGameComponents(appid int, refs []string) {
	if appid == 0 {
		return
	}
	if len(refs) == 0 {
		delete(s.SteamGameComponents, appid)
		if len(s.SteamGameComponents) == 0 {
			s.SteamGameComponents = nil
		}
		return
	}
	if s.SteamGameComponents == nil {
		s.SteamGameComponents = map[int][]string{}
	}
	s.SteamGameComponents[appid] = slices.Clone(refs)
}

// SteamAppliedRev returns the revision of fix id that sync applied for the
// Steam app appid (0: the prefix itself), and whether it was applied.
func (s State) SteamAppliedRev(appid int, id string) (int, bool) { return s.applied(appid, id) }

// SteamHeldRev returns the revision of a fix that a rollback undid for app
// appid. ok is false if the fix is not held.
func (s State) SteamHeldRev(appid int, id string) (rev int, ok bool) {
	rev, ok = s.SteamHeld[appid][id]
	return rev, ok
}

// SteamHeldBlocks tells if sync must not apply revision rev of fix id for
// app appid, because a rollback undid that revision.
func (s State) SteamHeldBlocks(appid int, id string, rev int) bool {
	held, ok := s.SteamHeldRev(appid, id)
	return ok && rev <= held
}

func (s *State) clearSteamHeld(appid int, id string) {
	if _, ok := s.SteamHeld[appid][id]; !ok {
		return
	}
	delete(s.SteamHeld[appid], id)
	if len(s.SteamHeld[appid]) == 0 {
		delete(s.SteamHeld, appid)
	}
	if len(s.SteamHeld) == 0 {
		s.SteamHeld = nil
	}
}

// holdUndone adds a hold for every fix that before (the state before a
// rollback) had in a higher revision than s (the restored state). Holds of
// both states are kept. It returns true if s changed.
func (s *State) holdUndone(before State) bool {
	changed := false
	hold := func(appid int, id string, rev int) {
		if old, ok := s.SteamHeldRev(appid, id); ok && old >= rev {
			return
		}
		if s.SteamHeld == nil {
			s.SteamHeld = map[int]map[string]int{}
		}
		if s.SteamHeld[appid] == nil {
			s.SteamHeld[appid] = map[string]int{}
		}
		s.SteamHeld[appid][id] = rev
		changed = true
	}
	for appid, list := range before.SteamHeld {
		for id, rev := range list {
			hold(appid, id, rev)
		}
	}
	for appid, list := range before.SteamApplied {
		for id, rev := range list {
			// A fix the backup does not know was applied for the first time
			// after it; it is no undone update, so sync may apply it again.
			if old, ok := s.SteamApplied[appid][id]; ok && rev > old {
				hold(appid, id, rev)
			}
		}
	}
	return changed
}

// UsesProfile reports whether launch uses a graphics profile for this prefix.
func (s State) UsesProfile() bool { return s.Kind == KindSteam || s.Profile != "" }

// PinProfile records the profile p in the state: its name, its components in
// order and a filter for every component (an empty filter means all DLLs and overrides). The caller
// saves the state.
func (s *State) PinProfile(p index.ProfileManifest) {
	s.Profile = p.Name
	s.ProfileComponents = slices.Clone(p.Components)
	s.ProfileFilters = map[string]index.ProfileFilter{}
	for _, c := range p.Components {
		f := p.Filters[c]
		s.ProfileFilters[c] = index.ProfileFilter{PrefixDLLs: slices.Clone(f.PrefixDLLs), Overrides: slices.Clone(f.Overrides)}
	}
}

// MissingProfileComponents returns the components of the index profile that
// this prefix pinned under the same name, but does not have. It is empty
// when the prefix has no profile, the index is nil or does not know the
// profile.
func (s State) MissingProfileComponents(idx *index.Index) []string {
	if s.Profile == "" || idx == nil {
		return nil
	}
	p, ok := idx.Profile(s.Profile)
	if !ok {
		return nil
	}
	var missing []string
	for _, c := range p.Components {
		if !slices.Contains(s.ProfileComponents, c) {
			missing = append(missing, c)
		}
	}
	return missing
}
