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

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Store manages the runtimes of one data directory.
type Store struct {
	Sources []Source
	Layout  paths.Layout
	Global  config.Global
	Index   *index.Index
}

// Ensure returns the runtime for spec, installing it if needed. An empty spec
// selects the default runtime.
func (s Store) Ensure(ctx context.Context, spec string) (Runtime, error) {
	if spec == "" {
		spec = s.Global.DefaultRuntime
	}
	if spec == "" && s.Index != nil {
		if m, ok := s.Index.DefaultRuntime(); ok {
			spec = m.ID
		}
	}
	if spec == "" {
		return Runtime{}, ui.ErrRuntimeNoDefault()
	}
	for _, src := range s.Sources {
		rt, ok, err := src.Resolve(ctx, spec)
		if ok {
			return rt, err
		}
	}
	return Runtime{}, ui.ErrRuntimeUnknown(spec)
}

// Load returns an installed runtime without using the network.
func (s Store) Load(id string) (Runtime, error) { return load(s.Layout, id) }

// Installed lists the ids of all installed runtimes, sorted.
func (s Store) Installed() ([]string, error) {
	root := filepath.Dir(s.Layout.Runtime("x"))
	ents, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		if _, err := load(s.Layout, e.Name()); err == nil {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// Remove deletes an installed runtime. It refuses if prefixes use it, unless force is set.
func (s Store) Remove(id string, inUse []string, force bool) error {
	if _, err := load(s.Layout, id); err != nil {
		return err
	}
	if len(inUse) > 0 && !force {
		return ui.ErrRuntimeInUse(id, inUse)
	}
	return os.RemoveAll(s.Layout.Runtime(id))
}
