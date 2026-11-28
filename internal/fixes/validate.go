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

package fixes

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

var (
	allowedEnv         = map[string]bool{"WINEESYNC": true, "WINEMSYNC": true, "WINEDEBUG": true, "WINE_LARGE_ADDRESS_AWARE": true, "ROSETTA_ADVERTISE_AVX": true}
	allowedEnvPrefixes = []string{"DXVK_", "DXMT_", "D3DM_", "MTL_", "MVK_", "SDL_"}
	deniedEnv          = map[string]bool{"WINEDLLPATH": true, "WINEPREFIX": true, "WINELOADER": true, "WINESERVER": true, "PATH": true, "HOME": true}
	deniedEnvPrefixes  = []string{"DYLD_", "LD_"}
	allowedOverrides   = map[string]bool{"native": true, "builtin": true, "native,builtin": true, "builtin,native": true, "disabled": true}
)

func envAllowed(name string) bool {
	if deniedEnv[name] {
		return false
	}
	for _, p := range deniedEnvPrefixes {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	if allowedEnv[name] {
		return true
	}
	for _, p := range allowedEnvPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

var deniedRegKeyParts = []string{
	`\currentversion\run`, // Run, RunOnce, RunServices, RunOnceEx
	`\winlogon`,
	`\image file execution options`,
	`\currentcontrolset\services`,
	`\policies\explorer\run`,
}

var controlSetServices = regexp.MustCompile(`\\controlset[0-9]*\\services`)

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// CheckRegShape rejects registry values that could break out of a .reg file:
// control characters, brackets in key or name, and a bad REG_DWORD number.
func CheckRegShape(r RegValue) error {
	if hasControl(r.Key) || hasControl(r.Name) || hasControl(r.Value) ||
		strings.ContainsAny(r.Key, "[]") || strings.ContainsAny(r.Name, "[]") {
		return ui.ErrRegBadChars(r.Key, r.Name)
	}
	if r.Type == "REG_DWORD" {
		if _, err := strconv.ParseUint(r.Value, 0, 32); err != nil {
			return ui.ErrRegBadDword(r.Key, r.Name, r.Value)
		}
	}
	return nil
}

// regKeyDenied reports registry values that could start code outside the fix.
func regKeyDenied(r RegValue) bool {
	if strings.EqualFold(r.Name, "AppInit_DLLs") {
		return true
	}
	k := strings.ToLower(strings.ReplaceAll(r.Key, "/", `\`))
	for strings.Contains(k, `\\`) {
		k = strings.ReplaceAll(k, `\\`, `\`)
	}
	k = `\` + strings.TrimLeft(k, `\`)
	if controlSetServices.MatchString(k) {
		return true
	}
	for _, p := range deniedRegKeyParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

// Validate checks that an index entry cannot inject code.
func Validate(e Entry) error {
	if e.ID == "" {
		return errors.New(ui.ErrEntryNoID)
	}
	m := e.Match
	if len(m.SHA256) == 0 && m.Exe == "" && m.SteamAppID == 0 {
		return ui.ErrEntryNoMatch(e.ID)
	}
	if e.Settings.Gfx != nil {
		if _, err := config.ParseBackend(string(*e.Settings.Gfx)); err != nil {
			return ui.ErrEntryWrap(e.ID, err)
		}
	}
	for k := range e.Settings.Env {
		if !envAllowed(k) {
			return ui.ErrEntryEnvNotAllowed(e.ID, k)
		}
	}
	for dll, v := range e.Settings.DLLOverrides {
		if !allowedOverrides[v] {
			return ui.ErrEntryOverrideNotAllowed(e.ID, dll, v)
		}
	}
	for _, r := range e.Registry {
		if err := CheckRegShape(r); err != nil {
			return ui.ErrEntryWrap(e.ID, err)
		}
		if regKeyDenied(r) {
			return ui.ErrEntryRegKey(e.ID, r.Key, r.Name)
		}
		if r.Type != "REG_SZ" && r.Type != "REG_DWORD" {
			return ui.ErrEntryRegType(e.ID, r.Type)
		}
	}
	return nil
}
