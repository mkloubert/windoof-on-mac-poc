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

package prefix_test

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
)

const appDefaultsKey = `HKEY_CURRENT_USER\Software\Wine\AppDefaults\`

func TestAppDefaultsShape(t *testing.T) {
	exe := "The Secret of Monkey Island™ Special Edition.exe"
	vals, err := prefix.AppDefaults(exe, map[string]string{"d3d9": "native,builtin", "DXGI.dll": "builtin"}, "win7")
	if err != nil {
		t.Fatal(err)
	}
	want := []fixes.RegValue{
		{Key: appDefaultsKey + exe, Name: "Version", Type: "REG_SZ", Value: "win7"},
		{Key: appDefaultsKey + exe + `\DllOverrides`, Name: "d3d9", Type: "REG_SZ", Value: "native,builtin"},
		{Key: appDefaultsKey + exe + `\DllOverrides`, Name: "dxgi", Type: "REG_SZ", Value: "builtin"},
	}
	if len(vals) != len(want) {
		t.Fatalf("got %+v", vals)
	}
	for i := range want {
		if vals[i] != want[i] {
			t.Errorf("value %d: got %+v, want %+v", i, vals[i], want[i])
		}
	}
	for _, v := range vals {
		if err := fixes.CheckRegValue(v); err != nil {
			t.Errorf("%+v: %v", v, err)
		}
	}
	if vals, err := prefix.AppDefaults("GAME.EXE", nil, ""); err != nil || len(vals) != 0 {
		t.Errorf("empty: %v %v", vals, err)
	}

	badExe := []string{`a\b.exe`, "a/b.exe", "[x].exe", "x].exe", "game.bat", "game", "", ".exe",
		"a\x00b.exe", "a\nb.exe", strings.Repeat("a", 252) + ".exe"}
	for _, e := range badExe {
		if _, err := prefix.AppDefaults(e, map[string]string{"d3d9": "builtin"}, ""); err == nil {
			t.Errorf("exe %q accepted", e)
		}
	}
	if _, err := prefix.AppDefaults(strings.Repeat("a", 251)+".exe", nil, "win10"); err != nil {
		t.Errorf("255 chars rejected: %v", err)
	}
	if _, err := prefix.AppDefaults("g.exe", map[string]string{"d3d9": "native;/tmp/x.dll"}, ""); err == nil {
		t.Error("bad mode accepted")
	}
	for _, dll := range []string{"", "a]b", "a\r\nb", `..\x`} {
		if _, err := prefix.AppDefaults("g.exe", map[string]string{dll: "builtin"}, ""); err == nil {
			t.Errorf("dll %q accepted", dll)
		}
	}
	if _, err := prefix.AppDefaults("g.exe", nil, "win99"); err == nil {
		t.Error("bad windows version accepted")
	}
}

func TestGfxOverrides(t *testing.T) {
	wined3d := map[string]string{"d3d8": "builtin", "d3d9": "builtin", "d3d10core": "builtin", "d3d11": "builtin", "dxgi": "builtin"}
	dxvk := map[string]string{"d3d9": "native,builtin", "d3d8": "native,builtin"}
	cases := []struct {
		gfx  config.Backend
		want map[string]string
		ok   bool
	}{
		{config.WineD3D, wined3d, true},
		{config.DXVK, dxvk, true},
		{config.DXMT, map[string]string{}, true},
		{config.Auto, map[string]string{}, true},
		{config.D3DMetal, nil, false},
		{config.Vulkan, nil, false},
		{"nope", nil, false},
	}
	for _, c := range cases {
		got, ok := prefix.GfxOverrides(c.gfx)
		if ok != c.ok || len(got) != len(c.want) {
			t.Errorf("%s: got %v %v", c.gfx, got, ok)
			continue
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", c.gfx, k, got[k], v)
			}
		}
	}
}

func TestRegFileBytesUnicode(t *testing.T) {
	ascii := []fixes.RegValue{{Key: `HKEY_CURRENT_USER\Software\T`, Name: "n", Type: "REG_SZ", Value: "v"}}
	b, err := prefix.RegFileBytes(ascii)
	if err != nil || !strings.HasPrefix(string(b), "REGEDIT4\r\n") {
		t.Fatalf("ascii: %q %v", b, err)
	}
	exe := "Game Ä™.exe"
	vals, err := prefix.AppDefaults(exe, nil, "win10")
	if err != nil {
		t.Fatal(err)
	}
	b, err = prefix.RegFileBytes(vals)
	if err != nil {
		t.Fatal(err)
	}
	got := decodeReg(t, b)
	want := "Windows Registry Editor Version 5.00\r\n\r\n[" + appDefaultsKey + exe + "]\r\n\"Version\"=\"win10\"\r\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// decodeReg returns the text of a .reg file: UTF-16LE with a BOM, or plain bytes.
func decodeReg(t *testing.T, b []byte) string {
	t.Helper()
	if len(b) < 2 || b[0] != 0xff || b[1] != 0xfe {
		return string(b)
	}
	b = b[2:]
	if len(b)%2 != 0 {
		t.Fatalf("odd UTF-16 length %d", len(b))
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}
