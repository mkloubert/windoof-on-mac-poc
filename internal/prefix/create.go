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
	"context"
	"maps"
	"os"
	"os/exec"

	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// defaultWindowsVersion is the Windows version of a new prefix.
const defaultWindowsVersion = "win10"

func runStep(step string, c *exec.Cmd) error {
	if err := c.Run(); err != nil {
		return ui.ErrPrefixStep(step, err)
	}
	return nil
}

// Create makes a new prefix. The caller holds the lock. A folder without
// prefix.json is a leftover of an interrupted run and is deleted first.
// prefix.json is written last.
func (m Manager) Create(ctx context.Context, name, kind string, rt runtime.Runtime, pinned map[string]string) (State, error) {
	if err := ValidName(name); err != nil {
		return State{}, err
	}
	dir := m.Layout.Prefix(name)
	if !m.Exists(name) {
		if err := os.RemoveAll(dir); err != nil {
			return State{}, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return State{}, err
	}
	env := wine.Env{Runtime: rt, Prefix: dir, Log: m.Log}
	if rt.Caps.WoW64New {
		env.Arch = "wow64"
	}
	if err := runStep("wineboot", env.Command(ctx, "wineboot", "--init")); err != nil {
		return State{}, err
	}
	if err := runStep("wineserver", env.Server(ctx, "-w")); err != nil {
		return State{}, err
	}
	if err := runStep("winecfg", env.Command(ctx, "winecfg", "-v", defaultWindowsVersion)); err != nil {
		return State{}, err
	}
	now := m.now()
	st := State{
		Name: name, Kind: kind, RuntimeID: rt.ID, WoW64New: rt.Caps.WoW64New,
		Components: map[string]string{}, AppliedFixes: map[string]int{}, Deps: []string{},
		Created: now, LastUsed: now, WindoofVersion: m.Version, WindowsVersion: defaultWindowsVersion,
	}
	maps.Copy(st.Components, pinned)
	if err := m.Save(st); err != nil {
		return State{}, err
	}
	return st, nil
}
