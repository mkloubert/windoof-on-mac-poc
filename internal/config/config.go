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

// Package config holds windoof's settings model, its layered merge and the
// global configuration file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Backend names a graphics backend.
type Backend string

const (
	Auto     Backend = "auto"
	D3DMetal Backend = "d3dmetal"
	DXMT     Backend = "dxmt"
	DXVK     Backend = "dxvk"
	WineD3D  Backend = "wined3d"
	Vulkan   Backend = "vulkan"
)

// ParseBackend converts s to a Backend, rejecting unknown names.
func ParseBackend(s string) (Backend, error) {
	switch b := Backend(s); b {
	case Auto, D3DMetal, DXMT, DXVK, WineD3D, Vulkan:
		return b, nil
	}
	return "", ui.ErrUnknownBackend(s)
}

// Settings is one layer of per-program configuration.
type Settings struct {
	Gfx            *Backend          `toml:"gfx,omitempty"`
	Runtime        *string           `toml:"runtime,omitempty"`
	WindowsVersion *string           `toml:"windows_version,omitempty"`
	Args           []string          `toml:"args,omitempty"`
	Env            map[string]string `toml:"env,omitempty"`
	DLLOverrides   map[string]string `toml:"dll_overrides,omitempty"`
	Deps           []string          `toml:"deps,omitempty"`
}

// Merge combines layers; later layers win.
func Merge(layers ...Settings) Settings {
	var out Settings
	seenDep := map[string]bool{}
	for _, l := range layers {
		if l.Gfx != nil {
			v := *l.Gfx
			out.Gfx = &v
		}
		if l.Runtime != nil {
			v := *l.Runtime
			out.Runtime = &v
		}
		if l.WindowsVersion != nil {
			v := *l.WindowsVersion
			out.WindowsVersion = &v
		}
		if l.Args != nil {
			out.Args = append([]string{}, l.Args...)
		}
		for k, v := range l.Env {
			if out.Env == nil {
				out.Env = map[string]string{}
			}
			out.Env[k] = v
		}
		for k, v := range l.DLLOverrides {
			if out.DLLOverrides == nil {
				out.DLLOverrides = map[string]string{}
			}
			out.DLLOverrides[k] = v
		}
		for _, d := range l.Deps {
			if !seenDep[d] {
				seenDep[d] = true
				out.Deps = append(out.Deps, d)
			}
		}
	}
	return out
}

// Global is the user-wide configuration file.
type Global struct {
	DefaultRuntime string   `toml:"default_runtime"`
	IndexURL       string   `toml:"index_url"`
	Defaults       Settings `toml:"defaults"`
}

func readTOML(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := toml.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// checkGfx rejects an unknown backend name in a settings file of the user.
func checkGfx(path string, s Settings) error {
	if s.Gfx == nil {
		return nil
	}
	if _, err := ParseBackend(string(*s.Gfx)); err != nil {
		return ui.ErrSettingsFile(path, err)
	}
	return nil
}

// LoadGlobal reads the global config; a missing file yields the zero value.
func LoadGlobal(path string) (Global, error) {
	var g Global
	if err := readTOML(path, &g); err != nil {
		return Global{}, err
	}
	if err := checkGfx(path, g.Defaults); err != nil {
		return Global{}, err
	}
	return g, nil
}

// SaveGlobal writes the global config, creating parent directories.
func SaveGlobal(path string, g Global) error {
	data, err := toml.Marshal(g)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// LoadSettings reads a windoof.toml; a missing file yields the zero value.
func LoadSettings(path string) (Settings, error) {
	var s Settings
	if err := readTOML(path, &s); err != nil {
		return Settings{}, err
	}
	if err := checkGfx(path, s); err != nil {
		return Settings{}, err
	}
	return s, nil
}
