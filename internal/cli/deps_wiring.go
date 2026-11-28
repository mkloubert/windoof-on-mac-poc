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
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/deps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
)

// newLaunchDeps loads the index and builds the launch.Deps that commands
// working with prefixes share.
func newLaunchDeps(cmd *cobra.Command) (launch.Deps, error) {
	e, store, err := loadRuntimeEnv(cmd)
	if err != nil {
		return launch.Deps{}, err
	}
	return buildDeps(cmd, e, store), nil
}

// newLocalDeps builds launch.Deps without the index: from the data
// directory, the global config and the installed runtimes only. Commands
// that only work with existing prefixes use it, so they work offline and
// never wait for an index update.
func newLocalDeps(cmd *cobra.Command) (launch.Deps, error) {
	layout, err := paths.Default()
	if err != nil {
		return launch.Deps{}, err
	}
	g, err := config.LoadGlobal(layout.Config())
	if err != nil {
		return launch.Deps{}, err
	}
	e := env{Layout: layout, Global: g}
	return buildDeps(cmd, e, newStore(cmd, e)), nil
}

func buildDeps(cmd *cobra.Command, e env, store wdruntime.Store) launch.Deps {
	fetcher := download.Fetcher{Client: http.DefaultClient, CacheDir: e.Layout.Cache(), Progress: cmd.ErrOrStderr()}
	return launch.Deps{
		Layout:       e.Layout,
		Global:       e.Global,
		Index:        e.Index,
		Runtimes:     store,
		Components:   component.Store{Layout: e.Layout, Index: e.Index, Fetcher: fetcher},
		Prefixes:     prefix.Manager{Layout: e.Layout, Version: cmd.Root().Version},
		DepInstaller: deps.Installer{Index: e.Index, Fetcher: fetcher},
		Apps:         apps.Registry{Path: e.Layout.Apps()},
		Out:          cmd.ErrOrStderr(),
		Now:          time.Now,
	}
}
