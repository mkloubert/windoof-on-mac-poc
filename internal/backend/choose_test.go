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
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func allCaps() index.Capabilities {
	return index.Capabilities{Backends: []config.Backend{config.D3DMetal, config.DXMT, config.DXVK, config.Vulkan}}
}

func availAll(string) bool { return true }

func TestComponents(t *testing.T) {
	cases := map[config.Backend][]string{
		config.DXMT:     {"dxmt"},
		config.DXVK:     {"dxvk", "kosmickrisp"},
		config.D3DMetal: {"d3dmetal"},
		config.Vulkan:   {"kosmickrisp"},
		config.WineD3D:  nil,
	}
	for b, want := range cases {
		got := Components(b)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: got %v, want %v", b, got, want)
		}
	}
}

func TestChooseAutoDetect(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "g.exe")
	stubRead(t, map[string][]string{"g.exe": {"d3d11.dll"}})
	c, err := Choose(config.Auto, exe, allCaps(), availAll)
	if err != nil || c.Backend != config.DXMT || c.FellBackFrom != "" || c.Reason == "" {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestChooseFallbackDXMTtoDXVK(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "g.exe")
	stubRead(t, map[string][]string{"g.exe": {"d3d11.dll"}})
	caps := index.Capabilities{Backends: []config.Backend{config.DXVK}}
	c, err := Choose(config.Auto, exe, caps, availAll)
	if err != nil || c.Backend != config.DXVK || c.FellBackFrom != config.DXMT {
		t.Fatalf("got %+v, %v", c, err)
	}
	if !strings.Contains(c.Reason, ui.ReasonImports("d3d11.dll")) {
		t.Errorf("reason lacks original reason: %q", c.Reason)
	}
}

func TestChooseFallbackToWined3d(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "g.exe")
	stubRead(t, map[string][]string{"g.exe": {"d3d11.dll"}})
	avail := func(c string) bool { return c == "dxmt" }
	caps := index.Capabilities{Backends: []config.Backend{config.DXMT, config.DXVK}}
	// dxmt is usable here.
	if c, _ := Choose(config.Auto, exe, caps, avail); c.Backend != config.DXMT {
		t.Fatalf("got %+v", c)
	}
	// Nothing is available: dxmt -> dxvk -> wined3d.
	c, err := Choose(config.Auto, exe, caps, func(string) bool { return false })
	if err != nil || c.Backend != config.WineD3D || c.FellBackFrom != config.DXMT {
		t.Fatalf("got %+v, %v", c, err)
	}
	// vulkan -> wined3d.
	c, err = Choose(config.Vulkan, exe, index.Capabilities{}, availAll)
	if err != nil || c.Backend != config.WineD3D || c.FellBackFrom != config.Vulkan {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestChooseD3DMetalMissing(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "g.exe")
	stubRead(t, map[string][]string{"g.exe": {"d3d12.dll"}})
	avail := func(c string) bool { return c != "d3dmetal" }
	_, err := Choose(config.Auto, exe, allCaps(), avail)
	if !errors.Is(err, ui.ErrD3DMetalMissing) {
		t.Fatalf("got %v", err)
	}
}

func TestChooseD3DMetalUnsupported(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "g.exe")
	caps := index.Capabilities{Backends: []config.Backend{config.DXMT}}
	_, err := Choose(config.D3DMetal, exe, caps, availAll)
	if !errors.Is(err, ui.ErrBackendUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestChooseExplicitWined3d(t *testing.T) {
	// The file does not exist and readPE is not stubbed: no detection must happen.
	old := readPE
	t.Cleanup(func() { readPE = old })
	readPE = func(string) (peinfo.Info, error) { t.Error("detection ran"); return peinfo.Info{}, nil }
	c, err := Choose(config.WineD3D, "x.exe", index.Capabilities{}, func(string) bool { return false })
	if err != nil || c.Backend != config.WineD3D || c.FellBackFrom != "" {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestChooseExplicitFallback(t *testing.T) {
	c, err := Choose(config.DXMT, "x.exe", index.Capabilities{Backends: []config.Backend{config.DXVK}}, availAll)
	if err != nil || c.Backend != config.DXVK || c.FellBackFrom != config.DXMT {
		t.Fatalf("got %+v, %v", c, err)
	}
}
