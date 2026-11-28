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
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
)

const stateFile = "prefix.json"

// Manager reads and writes prefixes in the data directory.
type Manager struct {
	Layout  paths.Layout
	Now     func() time.Time
	Version string
	Log     io.Writer // optional: output of the Wine steps of Create
}

func (m Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// Load reads the state of a prefix.
func (m Manager) Load(name string) (State, error) {
	data, err := os.ReadFile(filepath.Join(m.Layout.Prefix(name), stateFile))
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, err
	}
	return st, nil
}

// Save writes the state of a prefix. The prefix folder must exist.
func (m Manager) Save(st State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dir := m.Layout.Prefix(st.Name)
	tmp, err := os.CreateTemp(dir, ".prefix-json-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, stateFile)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Exists reports whether the prefix is complete (prefix.json is present).
func (m Manager) Exists(name string) bool {
	_, err := os.Stat(filepath.Join(m.Layout.Prefix(name), stateFile))
	return err == nil
}

// List returns all complete prefixes, sorted by name.
func (m Manager) List() ([]State, error) {
	entries, err := os.ReadDir(filepath.Dir(m.Layout.Prefix("x")))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []State
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || !m.Exists(e.Name()) {
			continue
		}
		st, err := m.Load(e.Name())
		if err != nil {
			continue
		}
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b State) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Remove deletes a prefix.
func (m Manager) Remove(name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	return os.RemoveAll(m.Layout.Prefix(name))
}
