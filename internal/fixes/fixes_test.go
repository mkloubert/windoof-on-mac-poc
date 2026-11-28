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
