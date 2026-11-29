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

package fixes_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
)

func entry(env, ov map[string]string) fixes.Entry {
	return fixes.Entry{ID: "t", Match: fixes.Match{Exe: "a.exe"}, Settings: config.Settings{Env: env, DLLOverrides: ov}}
}

func TestValidateRejectsDYLD(t *testing.T) {
	if fixes.Validate(entry(map[string]string{"DYLD_INSERT_LIBRARIES": "x"}, nil)) == nil {
		t.Error("want error")
	}
}
func TestValidateRejectsDenied(t *testing.T) {
	for _, k := range []string{"PATH", "WINEPREFIX", "LD_PRELOAD", "HOME"} {
		if fixes.Validate(entry(map[string]string{k: "x"}, nil)) == nil {
			t.Errorf("%s accepted", k)
		}
	}
}
func TestValidateRejectsUnknownEnv(t *testing.T) {
	if fixes.Validate(entry(map[string]string{"FOO": "1"}, nil)) == nil {
		t.Error("want error")
	}
}
func TestValidateAcceptsDXVKPrefix(t *testing.T) {
	if err := fixes.Validate(entry(map[string]string{"DXVK_HUD": "fps", "WINEESYNC": "1"}, nil)); err != nil {
		t.Error(err)
	}
}
func TestValidateRejectsOverridePath(t *testing.T) {
	if fixes.Validate(entry(nil, map[string]string{"d3d9": "/tmp/x.dll"})) == nil {
		t.Error("want error")
	}
	if err := fixes.Validate(entry(nil, map[string]string{"d3d9": "builtin,native"})); err != nil {
		t.Error(err)
	}
}
func TestValidateRejectsBadRegType(t *testing.T) {
	e := entry(nil, nil)
	e.Registry = []fixes.RegValue{{Key: "k", Name: "n", Type: "REG_BINARY", Value: "1"}}
	if fixes.Validate(e) == nil {
		t.Error("want error")
	}
}

func db(t *testing.T) *fixes.DB {
	d, _ := fixes.Load("testdata/index", "testdata/local")
	return d
}

func TestLookupCaseInsensitiveExe(t *testing.T) {
	d, _ := fixes.Load("testdata/index", t.TempDir())
	if e, ok := d.Lookup(fixes.Query{ExeName: "FALLOUT2.EXE", Product: "fallout 2"}); !ok || e.ID != "fallout2" {
		t.Errorf("got %+v %v", e, ok)
	}
}
func TestLookupProductMustMatch(t *testing.T) {
	d, _ := fixes.Load("testdata/index", t.TempDir())
	if _, ok := d.Lookup(fixes.Query{ExeName: "fallout2.exe", Product: "Other"}); ok {
		t.Error("found despite product mismatch")
	}
}
func TestLookupSHAWinsOverName(t *testing.T) {
	d, _ := fixes.Load("testdata/index", t.TempDir())
	e, ok := d.Lookup(fixes.Query{SHA256: "abcdef0123", ExeName: "fallout2.exe", Product: "Fallout 2"})
	if !ok || e.ID != "byhash-fix" {
		t.Errorf("got %+v %v", e, ok)
	}
}
func TestLocalOverridesIndex(t *testing.T) {
	e, ok := db(t).Lookup(fixes.Query{ExeName: "fallout2.exe", Product: "Fallout 2"})
	if !ok || e.Source != "local" {
		t.Errorf("got %+v %v", e, ok)
	}
	if e.Settings.Env["MY_OWN"] != "1" {
		t.Error("local env not preserved (must skip allowlist)")
	}
}
func TestLoadSkipsInvalid(t *testing.T) {
	d, errs := fixes.Load("testdata/index", "testdata/local")
	if len(errs) != 1 {
		t.Fatalf("errs = %v", errs)
	}
	if _, ok := d.Lookup(fixes.Query{ExeName: "evil.exe"}); ok {
		t.Error("invalid entry loaded")
	}
	if _, ok := d.Lookup(fixes.Query{SHA256: "ABCDEF0123"}); !ok {
		t.Error("valid entry missing")
	}
}
func TestStateless(t *testing.T) {
	x := config.DXVK
	e := fixes.Entry{Settings: config.Settings{Gfx: &x, Deps: []string{"d"}, WindowsVersion: new(string)}}
	s := e.Stateless()
	if s.Gfx == nil || s.Deps != nil || s.WindowsVersion != nil {
		t.Errorf("%+v", s)
	}
}

func TestValidateRejectsPersistenceKeys(t *testing.T) {
	keys := []string{
		`HKEY_LOCAL_MACHINE\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\RunOnce`,
		`HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\RunServices`,
		`HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\RunOnceEx`,
		`hkey_local_machine\software\microsoft\windows nt\currentversion\winlogon`,
		`HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\a.exe`,
		`HKEY_LOCAL_MACHINE\System\CurrentControlSet\Services\evil`,
		`HKEY_LOCAL_MACHINE\Software\Microsoft\Windows\\CurrentVersion\\Run`,
		`HKEY_LOCAL_MACHINE/Software/Microsoft/Windows/CurrentVersion/Run`,
	}
	for _, k := range keys {
		e := entry(nil, nil)
		e.Registry = []fixes.RegValue{{Key: k, Name: "x", Type: "REG_SZ", Value: "y"}}
		if fixes.Validate(e) == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	e := entry(nil, nil)
	e.Registry = []fixes.RegValue{{Key: `HKEY_CURRENT_USER\Software\Wine\Direct3D`, Name: "AppInit_DLLs", Type: "REG_SZ", Value: "x"}}
	if fixes.Validate(e) == nil {
		t.Error("AppInit_DLLs accepted")
	}
}

func TestValidateAcceptsNormalRegistry(t *testing.T) {
	e := entry(nil, nil)
	e.Registry = []fixes.RegValue{{Key: `HKEY_CURRENT_USER\Software\Wine\Direct3D`, Name: "csmt", Type: "REG_DWORD", Value: "1"}}
	if err := fixes.Validate(e); err != nil {
		t.Error(err)
	}
}

func TestValidateRejectsRegInjection(t *testing.T) {
	inj := "x\r\n[HKEY_LOCAL_MACHINE\\Software\\Microsoft\\Windows\\CurrentVersion\\Run]"
	bad := []fixes.RegValue{
		{Key: `HKEY_CURRENT_USER\T`, Name: inj, Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_SZ", Value: inj},
		{Key: "HKEY_CURRENT_USER\\T]", Name: "n", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "a[b", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_SZ", Value: "a\x7fb"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "abc"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "4294967296"},
		{Key: `HKEY_LOCAL_MACHINE\System\ControlSet001\Services\x`, Name: "n", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_LOCAL_MACHINE\System\ControlSet002\services`, Name: "n", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\Software\Policies\Explorer\Run`, Name: "n", Type: "REG_SZ", Value: "v"},
	}
	for _, r := range bad {
		e := entry(nil, nil)
		e.Registry = []fixes.RegValue{r}
		if fixes.Validate(e) == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	e := entry(nil, nil)
	e.Registry = []fixes.RegValue{{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "0x2a"}}
	if err := fixes.Validate(e); err != nil {
		t.Error(err)
	}
}

func TestLookupSteamAppIDFirst(t *testing.T) {
	d, errs := fixes.Load("testdata/steam-index", "testdata/steam-none")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	e, ok := d.Lookup(fixes.Query{SteamAppID: 32360, ExeName: "game.exe"})
	if !ok || e.ID != "by-appid" {
		t.Errorf("got %q %v, want by-appid", e.ID, ok)
	}
	e, ok = d.Lookup(fixes.Query{ExeName: "game.exe"})
	if !ok || e.ID != "by-exe" {
		t.Errorf("got %q %v, want by-exe", e.ID, ok)
	}
	if _, ok := d.Lookup(fixes.Query{SteamAppID: 99}); ok {
		t.Error("unknown app id matched")
	}
}

func TestLookupSteamLocalWins(t *testing.T) {
	d, _ := fixes.Load("testdata/steam-index", "testdata/steam-local")
	e, ok := d.Lookup(fixes.Query{SteamAppID: 32360})
	if !ok || e.ID != "local-appid" {
		t.Errorf("got %q %v, want local-appid", e.ID, ok)
	}
}

func TestValidateAnticheat(t *testing.T) {
	for v, want := range map[string]bool{"": true, "eac": true, "battleye": true, "vac": false, "EAC": false} {
		e := entry(nil, nil)
		e.Anticheat = v
		if got := fixes.Validate(e) == nil; got != want {
			t.Errorf("anticheat %q: valid=%v, want %v", v, got, want)
		}
	}
}

func TestValidateSteamAppID(t *testing.T) {
	e := fixes.Entry{ID: "t", Match: fixes.Match{SteamAppID: 32360}}
	if err := fixes.Validate(e); err != nil {
		t.Error(err)
	}
	e.Match.SteamAppID = -1
	if fixes.Validate(e) == nil {
		t.Error("negative app id accepted")
	}
	if fixes.Validate(fixes.Entry{ID: "t", Match: fixes.Match{Product: "x"}}) == nil {
		t.Error("match without sha256, exe or steam_appid accepted")
	}
}

func TestRequiresWindoofRun(t *testing.T) {
	g := func(b config.Backend) *config.Backend { return &b }
	tests := []struct {
		name string
		e    fixes.Entry
		want bool
	}{
		{"empty", fixes.Entry{}, false},
		{"flag", fixes.Entry{NeedsWindoofRun: true}, true},
		{"env", fixes.Entry{Settings: config.Settings{Env: map[string]string{"A": "1"}}}, true},
		{"args", fixes.Entry{Settings: config.Settings{Args: []string{"-x"}}}, true},
		{"gfx d3dmetal", fixes.Entry{Settings: config.Settings{Gfx: g(config.D3DMetal)}}, false},
		{"gfx dxvk", fixes.Entry{Settings: config.Settings{Gfx: g(config.DXVK)}}, false},
		{"gfx dxmt", fixes.Entry{Settings: config.Settings{Gfx: g(config.DXMT)}}, false},
		{"gfx wined3d", fixes.Entry{Settings: config.Settings{Gfx: g(config.WineD3D)}}, false},
		{"gfx auto", fixes.Entry{Settings: config.Settings{Gfx: g(config.Auto)}}, false},
		{"gfx vulkan", fixes.Entry{Settings: config.Settings{Gfx: g(config.Vulkan)}}, false},
	}
	for _, tc := range tests {
		if got := tc.e.RequiresWindoofRun(); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if !(fixes.Entry{Settings: config.Settings{Gfx: g(config.D3DMetal)}}).WantsD3DMetal() ||
		(fixes.Entry{Settings: config.Settings{Gfx: g(config.Vulkan)}}).WantsD3DMetal() || (fixes.Entry{}).WantsD3DMetal() {
		t.Error("WantsD3DMetal")
	}
}

func TestLookupLazy(t *testing.T) {
	d, errs := fixes.Load("testdata/steam-index", "testdata/steam-none")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	calls := 0
	exe := func() fixes.Query { calls++; return fixes.Query{ExeName: "game.exe"} }
	// The AppID matches: the exe is not read.
	if e, ok := d.LookupLazy(32360, exe); !ok || e.ID != "by-appid" || calls != 0 {
		t.Errorf("appid: %q %v calls %d", e.ID, ok, calls)
	}
	// No AppID match: the exe is read once.
	if e, ok := d.LookupLazy(99, exe); !ok || e.ID != "by-exe" || calls != 1 {
		t.Errorf("exe: %q %v calls %d", e.ID, ok, calls)
	}
	var nilDB *fixes.DB
	if _, ok := nilDB.LookupLazy(1, exe); ok {
		t.Error("nil db matched")
	}

	// A local entry by SHA-256 still wins over an index entry by AppID.
	local := t.TempDir()
	sha := strings.Repeat("ab", 32)
	if err := os.WriteFile(filepath.Join(local, "l.toml"), []byte("id = \"local-sha\"\n[match]\nsha256 = [\""+sha+"\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, errs = fixes.Load("testdata/steam-index", local)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	q := fixes.Query{SteamAppID: 32360, SHA256: sha, ExeName: "game.exe"}
	want, _ := d.Lookup(q)
	if e, ok := d.LookupLazy(32360, func() fixes.Query { return q }); !ok || e.ID != "local-sha" || e.ID != want.ID {
		t.Errorf("local sha: %q %v, Lookup %q", e.ID, ok, want.ID)
	}
}

func TestCheckRegValue(t *testing.T) {
	ok := fixes.RegValue{Key: `HKEY_CURRENT_USER\Software\Valve\Steam`, Name: "x", Type: "REG_DWORD", Value: "0"}
	if err := fixes.CheckRegValue(ok); err != nil {
		t.Fatal(err)
	}
	bad := []fixes.RegValue{
		{Key: `HKEY_LOCAL_MACHINE\Software\Microsoft\Windows\CurrentVersion\Run`, Name: "evil", Type: "REG_SZ", Value: "x"},
		{Key: `HKEY_CURRENT_USER\Software\x`, Name: "AppInit_DLLs", Type: "REG_SZ", Value: "x"},
		{Key: `HKEY_CURRENT_USER\Software\x]`, Name: "n", Type: "REG_SZ", Value: "x"},
		{Key: `HKEY_CURRENT_USER\Software\x`, Name: "n", Type: "REG_BINARY", Value: "00"},
		{Key: `HKEY_CURRENT_USER\Software\x`, Name: "n", Type: "REG_DWORD", Value: "abc"},
	}
	for _, r := range bad {
		if fixes.CheckRegValue(r) == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestKnownWindowsVersion(t *testing.T) {
	for _, v := range []string{"win11", "win10", "win7", "winxp"} {
		if !fixes.KnownWindowsVersion(v) {
			t.Errorf("%s not known", v)
		}
	}
	for _, v := range []string{"", "win12", "WIN11 ", "-v"} {
		if fixes.KnownWindowsVersion(v) {
			t.Errorf("%q known", v)
		}
	}
}

func TestValidateRejectsReservedID(t *testing.T) {
	for _, id := range []string{fixes.SteamFixID, "windoof-x", "Windoof-Steam"} {
		e := entry(nil, nil)
		e.ID = id
		if err := fixes.Validate(e); err == nil {
			t.Errorf("%s: no error", id)
		}
	}
	e := entry(nil, nil)
	e.ID = "windoofsteam"
	if err := fixes.Validate(e); err != nil {
		t.Errorf("windoofsteam: %v", err)
	}
}

// The ID can also come from the file name, and local files are checked too.
func TestLoadSkipsReservedID(t *testing.T) {
	idx, local := t.TempDir(), t.TempDir()
	body := []byte("[match]\nsteam_appid = 7\n")
	for _, p := range []string{filepath.Join(idx, "windoof-steam.toml"), filepath.Join(local, "windoof-steam.toml")} {
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(local, "x.toml"), []byte("id = \"windoof-own\"\n[match]\nexe = \"a.exe\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, errs := fixes.Load(idx, local)
	if len(errs) != 3 || db.Count() != 0 {
		t.Errorf("errs %v count %d", errs, db.Count())
	}
}
