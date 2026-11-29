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
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// appDefaultsRoot is the Wine key for per-program settings.
const appDefaultsRoot = `HKEY_CURRENT_USER\Software\Wine\AppDefaults\`

// dllName is the form of a DLL name in an override (lower case, no .dll).
var dllName = regexp.MustCompile(`^[a-z0-9_+-][a-z0-9_.+-]*$`)

// checkExeBase checks that exe is a plain file name that ends in .exe.
func checkExeBase(exe string) error {
	stem, ok := cutSuffixFold(exe, ".exe")
	if !ok || stem == "" || !utf8.ValidString(exe) || utf8.RuneCountInString(exe) > 255 ||
		strings.ContainsAny(exe, `\/[]`) ||
		strings.ContainsFunc(exe, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return ui.ErrAppDefaultsExe(exe)
	}
	return nil
}

func cutSuffixFold(s, suffix string) (string, bool) {
	if len(s) < len(suffix) || !strings.EqualFold(s[len(s)-len(suffix):], suffix) {
		return s, false
	}
	return s[:len(s)-len(suffix)], true
}

// AppDefaults builds the registry values that give one program its own
// Windows version and DLL overrides (Wine's AppDefaults key). exeBase is
// the file name of the program, for example "game.exe". DLL names are
// written in lower case and without ".dll". An empty windowsVersion sets no
// version. Every value passes fixes.CheckRegValue.
func AppDefaults(exeBase string, overrides map[string]string, windowsVersion string) ([]fixes.RegValue, error) {
	if err := checkExeBase(exeBase); err != nil {
		return nil, err
	}
	key := appDefaultsRoot + exeBase
	var vals []fixes.RegValue
	if windowsVersion != "" {
		if !fixes.KnownWindowsVersion(windowsVersion) {
			return nil, ui.ErrAppDefaultsVersion(windowsVersion)
		}
		vals = append(vals, fixes.RegValue{Key: key, Name: "Version", Type: "REG_SZ", Value: windowsVersion})
	}
	modes := map[string]string{}
	for _, dll := range slices.Sorted(maps.Keys(overrides)) {
		mode := overrides[dll]
		name, _ := cutSuffixFold(strings.ToLower(dll), ".dll")
		if !dllName.MatchString(name) {
			return nil, ui.ErrAppDefaultsDLL(dll)
		}
		if !fixes.OverrideModeAllowed(mode) {
			return nil, ui.ErrAppDefaultsMode(dll, mode)
		}
		modes[name] = mode
	}
	for _, name := range slices.Sorted(maps.Keys(modes)) {
		vals = append(vals, fixes.RegValue{Key: key + `\DllOverrides`, Name: name, Type: "REG_SZ", Value: modes[name]})
	}
	for _, v := range vals {
		if err := fixes.CheckRegValue(v); err != nil {
			return nil, err
		}
	}
	return vals, nil
}

// GfxOverrides maps a fix's gfx value to per-program DLL overrides. ok is
// false for a backend that per-program overrides cannot select; such a
// program must be started with windoof.
//
// CHECK on a Mac: whether wined3d overrides really bypass DXMT per program.
func GfxOverrides(gfx config.Backend) (map[string]string, bool) {
	switch gfx {
	case config.WineD3D:
		return map[string]string{"d3d8": "builtin", "d3d9": "builtin", "d3d10core": "builtin", "d3d11": "builtin", "dxgi": "builtin"}, true
	case config.DXVK:
		return map[string]string{"d3d9": "native,builtin", "d3d8": "native,builtin"}, true
	case config.DXMT, config.Auto:
		return map[string]string{}, true
	}
	return nil, false
}
