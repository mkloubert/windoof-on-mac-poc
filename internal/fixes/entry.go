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

// Package fixes implements the declarative per-program fix database.
package fixes

import "github.com/mkloubert/windoof-on-mac-poc/internal/config"

// Entry is one fix, stored as one TOML file.
type Entry struct {
	ID          string          `toml:"id"`
	Revision    int             `toml:"revision"`
	Match       Match           `toml:"match"`
	Settings    config.Settings `toml:"settings"`
	Registry    []RegValue      `toml:"registry"`
	Notes       string          `toml:"notes"`
	KnownBroken bool            `toml:"known_broken"`
	// NeedsWindoofRun says the program must be started by windoof (not by Steam).
	NeedsWindoofRun bool `toml:"needs_windoof_run"`
	// Anticheat is "", "eac" or "battleye".
	Anticheat string `toml:"anticheat"`
	Source    string `toml:"-"` // "index" or "local"
}

// Match says which programs an Entry applies to.
type Match struct {
	SHA256     []string `toml:"sha256"`
	Exe        string   `toml:"exe"`
	Product    string   `toml:"product"`
	SteamAppID int      `toml:"steam_appid"`
}

// RegValue is a registry value to set in the prefix.
type RegValue struct {
	Key   string `toml:"key"`
	Name  string `toml:"name"`
	Type  string `toml:"type"` // REG_SZ or REG_DWORD
	Value string `toml:"value"`
}

// Stateless returns only the settings that need no prefix state.
func (e Entry) Stateless() config.Settings {
	s := e.Settings
	return config.Settings{Gfx: s.Gfx, Env: s.Env, DLLOverrides: s.DLLOverrides, Args: s.Args}
}

// RequiresWindoofRun tells if the program must be started by windoof, because
// Steam alone cannot apply the settings of this entry. The gfx value never
// needs it: in the Steam prefix, the components of the Steam profile are
// always in place (KosmicKrisp too, for vulkan), and `windoof steam run`
// does not choose another backend. D3DMetal is not supported there at all
// (see WantsD3DMetal).
func (e Entry) RequiresWindoofRun() bool {
	return e.NeedsWindoofRun || len(e.Settings.Env) > 0 || len(e.Settings.Args) > 0
}

// WantsD3DMetal tells if the entry asks for the D3DMetal backend. The Steam
// prefix does not support it.
func (e Entry) WantsD3DMetal() bool {
	return e.Settings.Gfx != nil && *e.Settings.Gfx == config.D3DMetal
}
