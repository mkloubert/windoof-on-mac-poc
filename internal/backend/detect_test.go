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

package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func TestDetectFromImports(t *testing.T) {
	cases := []struct {
		imports []string
		want    config.Backend
		reason  string
	}{
		{[]string{"dxgi.dll", "d3d12.dll"}, config.D3DMetal, "d3d12.dll"},
		{[]string{"kernel32.dll", "d3d11.dll"}, config.DXMT, ui.ReasonImports("d3d11.dll")},
		{[]string{"d3d10.dll"}, config.DXMT, "d3d10.dll"},
		{[]string{"d3d10_1.dll"}, config.DXMT, "d3d10_1.dll"},
		{[]string{"d3d10core.dll"}, config.DXMT, "d3d10core.dll"},
		{[]string{"dxgi.dll"}, config.DXMT, "dxgi.dll"},
		{[]string{"d3d9.dll"}, config.DXVK, "d3d9.dll"},
		{[]string{"d3d8.dll"}, config.DXVK, "d3d8.dll"},
		{[]string{"d3d9.dll", "d3d11.dll"}, config.DXMT, "d3d11.dll"},
		{[]string{"ddraw.dll"}, config.WineD3D, "ddraw.dll"},
		{[]string{"vulkan-1.dll"}, config.Vulkan, "vulkan-1.dll"},
		{[]string{"kernel32.dll"}, config.WineD3D, ""},
		{nil, config.WineD3D, ""},
	}
	for _, c := range cases {
		got, reason := DetectFromImports(c.imports)
		if got != c.want || !strings.Contains(reason, c.reason) || reason == "" {
			t.Errorf("%v: got (%s, %q), want %s containing %q", c.imports, got, reason, c.want, c.reason)
		}
	}
}

func TestDetectNonPE(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.exe")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, reason := Detect(p)
	if got != config.WineD3D || reason != ui.ReasonNotPE("x.exe") {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func TestDetectMissingFile(t *testing.T) {
	got, reason := Detect(filepath.Join(t.TempDir(), "nope.exe"))
	if got != config.WineD3D || reason == "" {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func stubRead(t *testing.T, m map[string][]string) {
	t.Helper()
	old := readPE
	t.Cleanup(func() { readPE = old })
	readPE = func(p string) (peinfo.Info, error) {
		imp, ok := m[filepath.Base(p)]
		if !ok {
			return peinfo.Info{}, os.ErrNotExist
		}
		return peinfo.Info{Imports: imp}, nil
	}
}

func touch(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectExeItself(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "g.exe")
	touch(t, exe)
	touch(t, filepath.Join(dir, "UnityPlayer.dll"))
	stubRead(t, map[string][]string{"g.exe": {"d3d12.dll"}, "UnityPlayer.dll": {"d3d9.dll"}})
	got, reason := Detect(exe)
	if got != config.D3DMetal || !strings.Contains(reason, "d3d12.dll") {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func TestDetectDdrawExeSkipsSiblings(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "g.exe")
	touch(t, exe)
	touch(t, filepath.Join(dir, "UnityPlayer.dll"))
	stubRead(t, map[string][]string{"g.exe": {"ddraw.dll"}, "UnityPlayer.dll": {"d3d11.dll"}})
	got, _ := Detect(exe)
	if got != config.WineD3D {
		t.Errorf("got %s", got)
	}
}

func TestDetectUnitySibling(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "g.exe")
	touch(t, exe)
	touch(t, filepath.Join(dir, "UnityPlayer.dll"))
	stubRead(t, map[string][]string{"g.exe": {"kernel32.dll"}, "UnityPlayer.dll": {"d3d11.dll"}})
	got, reason := Detect(exe)
	if got != config.DXMT || !strings.Contains(reason, "UnityPlayer.dll") {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

// Unity loads Direct3D at run time, so UnityPlayer.dll often has no d3d11
// import at all. A Unity game on Windows uses Direct3D 11 by default.
func TestDetectUnityWithoutImports(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "DOOM II.exe")
	touch(t, exe)
	touch(t, filepath.Join(dir, "UnityPlayer.dll"))
	stubRead(t, map[string][]string{"DOOM II.exe": {"kernel32.dll"}, "UnityPlayer.dll": {"kernel32.dll", "user32.dll"}})
	got, reason := Detect(exe)
	if got != config.DXMT || reason != ui.ReasonUnity {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func TestDetectUnrealSibling(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Game.exe")
	touch(t, exe)
	touch(t, filepath.Join(dir, "Game", "Binaries", "Win64", "Game-Win64-Shipping.exe"))
	stubRead(t, map[string][]string{"Game.exe": {"kernel32.dll"}, "Game-Win64-Shipping.exe": {"d3d12.dll"}})
	got, reason := Detect(exe)
	if got != config.D3DMetal || !strings.Contains(reason, "Game-Win64-Shipping.exe") {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func TestDetectNoGraphics(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "g.exe")
	touch(t, exe)
	stubRead(t, map[string][]string{"g.exe": {"kernel32.dll"}})
	got, reason := Detect(exe)
	if got != config.WineD3D || reason == "" {
		t.Errorf("got (%s, %q)", got, reason)
	}
}

func TestDetectImportTableUnreadable(t *testing.T) {
	old := readPE
	t.Cleanup(func() { readPE = old })
	readPE = func(string) (peinfo.Info, error) { return peinfo.Info{}, fmt.Errorf("x: %w", peinfo.ErrImports) }
	got, reason := Detect("whatever.exe")
	if got != config.WineD3D || reason != ui.ReasonImportTableBad {
		t.Errorf("got (%s, %q)", got, reason)
	}
	if strings.Contains(reason, ui.ReasonNotPE("")) {
		t.Error("reason must differ from non-PE reason")
	}
}
