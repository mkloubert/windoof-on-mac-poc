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

// Package paths describes the layout of the windoof data directory.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// Layout is the data directory of windoof.
type Layout struct{ Root string }

// Default returns the layout for WINDOOF_HOME, or the platform default.
func Default() (Layout, error) {
	if v := os.Getenv("WINDOOF_HOME"); v != "" {
		return Layout{Root: v}, nil
	}
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Layout{}, err
		}
		return Layout{Root: filepath.Join(home, "Library", "Application Support", "windoof")}, nil
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		return Layout{}, err
	}
	return Layout{Root: filepath.Join(cfg, "windoof")}, nil
}

func (l Layout) Config() string           { return filepath.Join(l.Root, "config.toml") }
func (l Layout) IndexDir() string         { return filepath.Join(l.Root, "index") }
func (l Layout) LocalFixes() string       { return filepath.Join(l.Root, "fixes", "local") }
func (l Layout) Runtime(id string) string { return filepath.Join(l.Root, "runtimes", id) }
func (l Layout) Overlays() string         { return filepath.Join(l.Root, "runtimes", ".overlays") }
func (l Layout) Component(name, ver string) string {
	return filepath.Join(l.Root, "components", name, ver)
}
func (l Layout) Prefix(name string) string { return filepath.Join(l.Root, "prefixes", name) }
func (l Layout) Apps() string              { return filepath.Join(l.Root, "apps.json") }
func (l Layout) Cache() string             { return filepath.Join(l.Root, "cache") }
func (l Layout) Logs(name string) string   { return filepath.Join(l.Root, "logs", name) }
