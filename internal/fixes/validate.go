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
	"slices"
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

// OverrideModeAllowed reports whether mode is an allowed DLL override mode.
func OverrideModeAllowed(mode string) bool { return allowedOverrides[mode] }

// ReservedIDPrefix starts the IDs that windoof uses for its own records in
// prefix.State. Fix files cannot use them.
const ReservedIDPrefix = "windoof-"

// SteamFixID records the revision of the [steam] values of the index in
// the state of the Steam prefix.
const SteamFixID = ReservedIDPrefix + "steam"

// ReservedID reports whether id is reserved for windoof (any case).
func ReservedID(id string) bool {
	return len(id) >= len(ReservedIDPrefix) && strings.EqualFold(id[:len(ReservedIDPrefix)], ReservedIDPrefix)
}

// Validate checks that an index entry cannot inject code.
func Validate(e Entry) error {
	if e.ID == "" {
		return errors.New(ui.ErrEntryNoID)
	}
	if ReservedID(e.ID) {
		return ui.ErrEntryReservedID(e.ID, ReservedIDPrefix)
	}
	if err := CheckMinWindoof(e.ID, e.MinWindoof); err != nil {
		return err
	}
	m := e.Match
	if len(m.SHA256) == 0 && m.Exe == "" && m.SteamAppID == 0 {
		return ui.ErrEntryNoMatch(e.ID)
	}
	if m.SteamAppID < 0 {
		return ui.ErrEntryBadAppID(e.ID)
	}
	if e.Anticheat != "" && e.Anticheat != "eac" && e.Anticheat != "battleye" {
		return ui.ErrEntryAnticheat(e.ID, e.Anticheat)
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
		if err := CheckRegValue(r); err != nil {
			return ui.ErrEntryWrap(e.ID, err)
		}
	}
	return CheckGameFiles(e)
}

var refPartRe = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

func safeRefPart(s string) bool { return refPartRe.MatchString(s) && s != "." && s != ".." }

// CheckGameFiles checks the shape of game_files: safe names and versions,
// and a Steam app ID. Local entries use it too.
func CheckGameFiles(e Entry) error {
	if len(e.GameFiles.Components) == 0 {
		return nil
	}
	if e.Match.SteamAppID == 0 {
		return ui.ErrEntryGameFilesNeedsAppID(e.ID)
	}
	for _, r := range e.GameFiles.Components {
		if !safeRefPart(r.Name) || !safeRefPart(r.Version) {
			return ui.ErrEntryGameFilesComponent(e.ID, r.String())
		}
	}
	return nil
}

// CheckRegValue checks a registry value from index data: the shape, the
// autostart and persistence denylist, and the type. Validate uses it for fix
// entries, and the index uses it for [steam].registry.
func CheckRegValue(r RegValue) error {
	if err := CheckRegShape(r); err != nil {
		return err
	}
	if regKeyDenied(r) {
		return ui.ErrRegKeyDenied(r.Key, r.Name)
	}
	if r.Type != "REG_SZ" && r.Type != "REG_DWORD" {
		return ui.ErrRegType(r.Type)
	}
	return nil
}

// windowsVersions are the values `winecfg -v` accepts.
var windowsVersions = []string{
	"win11", "win10", "win81", "win8", "win2008r2", "win7", "win2008", "vista",
	"win2003", "winxp64", "winxp", "win2k", "winme", "win98", "win95", "nt40",
	"nt351", "win31", "win30", "win20",
}

// KnownWindowsVersion reports whether v is a Windows version that
// `winecfg -v` accepts.
func KnownWindowsVersion(v string) bool {
	return slices.Contains(windowsVersions, v)
}
