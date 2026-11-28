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
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// DB holds loaded fix entries, local ones first.
type DB struct {
	local []Entry
	index []Entry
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
	db.index = loadDir(indexFixesDir, "index", true, &errs)
	db.local = loadDir(localDir, "local", false, &errs)
	return db, errs
}

func loadDir(dir, source string, validate bool, errs *[]error) []Entry {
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
		if validate {
			if err := Validate(e); err != nil {
				*errs = append(*errs, fmt.Errorf("%s: %w", f, err))
				continue
			}
		} else if e.Match.SHA256 == nil && e.Match.Exe == "" && e.Match.SteamAppID == 0 {
			*errs = append(*errs, fmt.Errorf("%s: %w", f, errors.New(ui.MsgNoMatch)))
			continue
		}
		out = append(out, e)
	}
	return out
}

// Lookup finds the best entry: local before index, SHA-256 before name.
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

func lookupIn(list []Entry, q Query) (Entry, bool) {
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
