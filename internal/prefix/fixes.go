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
	"slices"
	"strings"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// DepInstaller installs one dependency verb into a prefix.
type DepInstaller interface {
	Install(ctx context.Context, verb string, st *State, w wine.Env) error
}

// BoundedDepInstaller is a DepInstaller that can stop waiting for the Wine
// programs of an installer after a time. Steam sync uses it while Steam
// runs in the prefix, because `wineserver -w` would wait for Steam to end.
type BoundedDepInstaller interface {
	DepInstaller
	WithServerWait(d time.Duration) DepInstaller
}

// ApplyStateful applies the parts of a fix that change the prefix. A fix
// that was applied in an older revision is not applied again: pending is
// true and the user decides. The caller saves the state.
func ApplyStateful(ctx context.Context, st *State, e fixes.Entry, w wine.Env, deps DepInstaller) (pending bool, err error) {
	// "had" and not "old != 0": a fix without a revision (0) is applied
	// once too, not on every run.
	if old, had := st.AppliedFixes[e.ID]; had {
		return old < e.Revision, nil
	}
	if len(e.Settings.Deps) > 0 && deps == nil {
		return false, ui.ErrNoDepInstaller(e.ID)
	}
	if v := e.Settings.WindowsVersion; v != nil {
		if err := SetWindowsVersion(ctx, st, w, *v); err != nil {
			return false, err
		}
	}
	if len(e.Registry) > 0 {
		if err := importReg(ctx, w, e.Registry); err != nil {
			return false, err
		}
	}
	for _, verb := range e.Settings.Deps {
		if err := deps.Install(ctx, verb, st, w); err != nil {
			return false, err
		}
	}
	if st.AppliedFixes == nil {
		st.AppliedFixes = map[string]int{}
	}
	st.AppliedFixes[e.ID] = e.Revision
	return false, nil
}

// ApplyStatefulAuto applies the parts of a fix that change the prefix, for
// the shared Steam prefix. It differs from ApplyStateful in two ways:
//   - The Windows version, the DLL overrides and gfx become per-program
//     values (Wine AppDefaults) for exeBase. The whole prefix never changes.
//   - A newer revision is applied at once. Before that, it backs up the
//     prefix with m.Backup and records a SteamChange. The AppDefaults key
//     of exeBase is deleted first, so no value of the old revision stays.
//   - A revision that a rollback undid (State.SteamHeld) is not applied
//     again; a newer one is, and it clears the hold.
//
// appid is the Steam app the fix is applied for. The revision is recorded
// per app in State.SteamApplied, so one fix that matches several games is
// applied for each of them. appid 0 means the prefix itself (for the
// [steam] values); then State.AppliedFixes is used. The same or an older
// revision does nothing, also for a fix with revision 0 that was applied
// before. changed is true when
// something was applied. exeBase may be empty when the fix has no
// per-program settings. The caller holds the prefix lock and saves the state.
func ApplyStatefulAuto(ctx context.Context, m Manager, st *State, e fixes.Entry, appid int, exeBase string, w wine.Env, deps DepInstaller) (changed bool, err error) {
	old, had := st.applied(appid, e.ID)
	if had && old >= e.Revision {
		return false, nil
	}
	if st.SteamHeldBlocks(appid, e.ID, e.Revision) {
		return false, nil
	}
	if len(e.Settings.Deps) > 0 && deps == nil {
		return false, ui.ErrNoDepInstaller(e.ID)
	}
	vals, err := appDefaultsFor(e, exeBase)
	if err != nil {
		return false, err
	}
	// A newer revision replaces the per-program values of the old one: the
	// AppDefaults key of the exe is deleted first, so no stale override or
	// Windows version stays.
	var drop []string
	if had && exeBase != "" && checkExeBase(exeBase) == nil {
		drop = []string{appDefaultsRoot + exeBase}
	}
	if had {
		if _, err := m.Backup(*st, nil); err != nil {
			return false, err
		}
	}
	if len(vals) > 0 || len(drop) > 0 {
		if err := importRegDrop(ctx, w, drop, vals); err != nil {
			return false, err
		}
	}
	for _, verb := range e.Settings.Deps {
		if err := deps.Install(ctx, verb, st, w); err != nil {
			return false, err
		}
	}
	st.setApplied(appid, e.ID, e.Revision)
	var refs []string
	for _, c := range e.GameFiles.Components {
		refs = append(refs, c.String())
	}
	st.setGameComponents(appid, refs)
	st.clearSteamHeld(appid, e.ID)
	if had {
		st.addSteamChange(SteamChange{AppID: appid, FixID: e.ID, From: old, To: e.Revision, At: m.now()})
	}
	return true, nil
}

// appDefaultsFor returns the registry values of e followed by its
// per-program values for exeBase. The fix's own DLL overrides win over the
// ones that come from gfx. A gfx that per-program overrides cannot express
// adds nothing (the program must be started with windoof).
func appDefaultsFor(e fixes.Entry, exeBase string) ([]fixes.RegValue, error) {
	vals := slices.Clone(e.Registry)
	overrides := map[string]string{}
	if g := e.Settings.Gfx; g != nil {
		if o, ok := GfxOverrides(*g); ok {
			maps.Copy(overrides, o)
		}
	}
	for dll, mode := range e.Settings.DLLOverrides {
		// Use the same name form as AppDefaults, so "DXGI.dll" replaces "dxgi".
		name, _ := cutSuffixFold(strings.ToLower(dll), ".dll")
		overrides[name] = mode
	}
	version := ""
	if v := e.Settings.WindowsVersion; v != nil {
		version = *v
	}
	if len(overrides) == 0 && version == "" {
		return vals, nil
	}
	app, err := AppDefaults(exeBase, overrides, version)
	if err != nil {
		return nil, ui.ErrEntryWrap(e.ID, ui.ErrAppDefaults(exeBase, err))
	}
	return append(vals, app...), nil
}

// SetWindowsVersion runs winecfg -v and records the version in st. The
// caller saves the state.
func SetWindowsVersion(ctx context.Context, st *State, w wine.Env, v string) error {
	if err := runStep("winecfg", w.Command(ctx, "winecfg", "-v", v)); err != nil {
		return err
	}
	st.WindowsVersion = v
	return nil
}

// ApplyUserSettings applies the stateful parts of the user's own settings
// (windoof.toml and the defaults of config.toml): it sets the Windows version
// if it differs from the recorded one and installs missing deps. Both steps
// do nothing when they were done before. The caller saves the state.
func ApplyUserSettings(ctx context.Context, st *State, s config.Settings, w wine.Env, deps DepInstaller) error {
	if v := s.WindowsVersion; v != nil && *v != st.WindowsVersion {
		if err := SetWindowsVersion(ctx, st, w, *v); err != nil {
			return err
		}
	}
	for _, verb := range s.Deps {
		if slices.Contains(st.Deps, verb) {
			continue
		}
		if deps == nil {
			return ui.ErrNoDepInstallerSettings(verb)
		}
		if err := deps.Install(ctx, verb, st, w); err != nil {
			return err
		}
	}
	return nil
}

func importReg(ctx context.Context, w wine.Env, vals []fixes.RegValue) error {
	return importRegDrop(ctx, w, nil, vals)
}

// importRegDrop deletes the keys in drop (with their sub keys), then sets
// vals, in one regedit call.
func importRegDrop(ctx context.Context, w wine.Env, drop []string, vals []fixes.RegValue) error {
	content, err := regFileBytes(drop, vals)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(w.Prefix, ".windoof-tmp-*.reg")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(content)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	return runStep("regedit", w.Command(ctx, "regedit", "/S", wine.ZPath(tmp.Name())))
}
