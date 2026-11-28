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

package cli

import (
	"context"
	"os"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
)

// env is what most commands need: the data directory, the global config and the index.
type env struct {
	Layout paths.Layout
	Global config.Global
	Index  *index.Index
	Warn   string // warning from loading the index, may be empty
}

// loadIndex loads the global config and ensures a usable index. With force
// set, it refreshes the index even if it was checked recently.
func loadIndex(ctx context.Context, force bool) (env, error) {
	layout, err := paths.Default()
	if err != nil {
		return env{}, err
	}
	g, err := config.LoadGlobal(layout.Config())
	if err != nil {
		return env{}, err
	}
	url := index.DefaultURL
	if g.IndexURL != "" {
		url = g.IndexURL
	}
	if v := os.Getenv("WINDOOF_INDEX_URL"); v != "" {
		url = v
	}
	key, err := index.KeyFromEnv()
	if err != nil {
		return env{}, err
	}
	u := index.Updater{URL: url, PublicKey: key, Layout: layout}
	idx, warn, err := u.Ensure(ctx, force)
	if err != nil {
		return env{}, err
	}
	return env{Layout: layout, Global: g, Index: idx, Warn: warn}, nil
}
