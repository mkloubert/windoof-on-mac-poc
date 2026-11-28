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
	"os"
	"slices"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// DepInstaller installs one dependency verb into a prefix.
type DepInstaller interface {
	Install(ctx context.Context, verb string, st *State, w wine.Env) error
}

// ApplyStateful applies the parts of a fix that change the prefix. A fix
// that was applied in an older revision is not applied again: pending is
// true and the user decides. The caller saves the state.
func ApplyStateful(ctx context.Context, st *State, e fixes.Entry, w wine.Env, deps DepInstaller) (pending bool, err error) {
	old := st.AppliedFixes[e.ID]
	if old != 0 {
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
	content, err := RegFile(vals)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(w.Prefix, ".windoof-tmp-*.reg")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(content)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	return runStep("regedit", w.Command(ctx, "regedit", "/S", wine.ZPath(tmp.Name())))
}
