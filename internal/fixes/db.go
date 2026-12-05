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

package fixes

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// DB holds loaded fix entries, local ones first.
type DB struct {
	local []Entry
	index []Entry
	// tooNew lists IDs of entries that need a newer windoof. They are not errors.
	tooNew []string
}

// Query describes the program to look up.
type Query struct {
	SHA256     string
	ExeName    string
	Product    string
	SteamAppID int
}

// Load reads all *.toml files of both directories. Invalid index entries are
// skipped and returned as errors; local entries are not validated against
// the env allowlist, since they are the user's own.
func Load(indexFixesDir, localDir string) (*DB, []error) {
	var errs []error
	db := &DB{}
	db.index = loadDir(indexFixesDir, "index", true, false, &errs, &db.tooNew)
	plainTooNew := slices.Clone(db.tooNew)
	gated := loadDir(filepath.Join(indexFixesDir, "gated"), "index", true, true, &errs, &db.tooNew)
	seen := map[string]bool{}
	for _, e := range db.index {
		seen[e.ID] = true
	}
	for _, id := range plainTooNew {
		seen[id] = true
	}
	for _, e := range gated {
		if seen[e.ID] {
			errs = append(errs, ui.ErrEntryDuplicateGated(e.ID))
			continue
		}
		seen[e.ID] = true
		db.index = append(db.index, e)
	}
	db.local = loadDir(localDir, "local", false, false, &errs, &db.tooNew)
	return db, errs
}

// TooNew returns the IDs of entries skipped because they need a newer windoof.
func (db *DB) TooNew() []string {
	if db == nil {
		return nil
	}
	return db.tooNew
}

func loadDir(dir, source string, validate, gated bool, errs *[]error, tooNew *[]string) []Entry {
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil {
		*errs = append(*errs, err)
		return nil
	}
	sort.Strings(files)
	var out []Entry
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			*errs = append(*errs, err)
			continue
		}
		var e Entry
		if err := toml.Unmarshal(data, &e); err != nil {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, err))
			continue
		}
		if e.ID == "" {
			e.ID = strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		}
		e.Source = source
		if err := CheckMinWindoof(e.ID, e.MinWindoof); err != nil {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, err))
			continue
		}
		if gated && e.MinWindoof == "" {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, ui.ErrEntryGatedNoMinWindoof(e.ID)))
			continue
		}
		if NeedsNewer(e.MinWindoof, ClientVersion) {
			*tooNew = append(*tooNew, e.ID)
			continue
		}
		if validate {
			if err := Validate(e); err != nil {
				*errs = append(*errs, fmt.Errorf("%s: %w", f, err))
				continue
			}
		} else if ReservedID(e.ID) {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, ui.ErrEntryReservedID(e.ID, ReservedIDPrefix)))
			continue
		} else if e.Match.SHA256 == nil && e.Match.Exe == "" && e.Match.SteamAppID == 0 {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, errors.New(ui.MsgNoMatch)))
			continue
		} else if err := CheckGameFiles(e); err != nil {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, err))
			continue
		}
		out = append(out, e)
	}
	return out
}

// Lookup finds the best entry: local before index, Steam app ID, then SHA-256, then name.
func (db *DB) Lookup(q Query) (Entry, bool) {
	if db == nil {
		return Entry{}, false
	}
	for _, list := range [][]Entry{db.local, db.index} {
		if e, ok := lookupIn(list, q); ok {
			return e, true
		}
	}
	return Entry{}, false
}

// LookupLazy is Lookup for a Steam game with the given AppID. It calls exe
// for the SHA-256, name and product of the game exe only when they are
// needed: when no entry of a list matches the AppID and the list has entries
// that match by SHA-256 or exe name. The result is the same as Lookup with
// the full query. exe is called at most once.
func (db *DB) LookupLazy(appid int, exe func() Query) (Entry, bool) {
	if db == nil {
		return Entry{}, false
	}
	var q Query
	asked := false
	for _, list := range [][]Entry{db.local, db.index} {
		if e, ok := lookupIn(list, Query{SteamAppID: appid}); ok {
			return e, true
		}
		if !slices.ContainsFunc(list, func(e Entry) bool { return len(e.Match.SHA256) > 0 || e.Match.Exe != "" }) {
			continue
		}
		if !asked {
			q, asked = exe(), true
			q.SteamAppID = 0 // checked above
		}
		if e, ok := lookupIn(list, q); ok {
			return e, true
		}
	}
	return Entry{}, false
}

func lookupIn(list []Entry, q Query) (Entry, bool) {
	if q.SteamAppID != 0 {
		for _, e := range list {
			if e.Match.SteamAppID != 0 && e.Match.SteamAppID == q.SteamAppID {
				return e, true
			}
		}
	}
	if q.SHA256 != "" {
		for _, e := range list {
			for _, h := range e.Match.SHA256 {
				if strings.EqualFold(h, q.SHA256) {
					return e, true
				}
			}
		}
	}
	for _, e := range list {
		if e.Match.Exe == "" || !strings.EqualFold(e.Match.Exe, q.ExeName) {
			continue
		}
		if e.Match.Product == "" || strings.EqualFold(e.Match.Product, q.Product) {
			return e, true
		}
	}
	return Entry{}, false
}

// Count returns the number of loaded entries (local and index).
func (db *DB) Count() int {
	if db == nil {
		return 0
	}
	return len(db.local) + len(db.index)
}

// Drop removes every entry (index and local) for which check returns an
// error. It returns those errors, wrapped with the entry ID.
func (db *DB) Drop(check func(Entry) error) []error {
	if db == nil {
		return nil
	}
	var errs []error
	keep := func(list []Entry) []Entry {
		out := list[:0]
		for _, e := range list {
			if err := check(e); err != nil {
				errs = append(errs, ui.ErrEntryWrap(e.ID, err))
				continue
			}
			out = append(out, e)
		}
		return out
	}
	db.local = keep(db.local)
	db.index = keep(db.index)
	return errs
}
