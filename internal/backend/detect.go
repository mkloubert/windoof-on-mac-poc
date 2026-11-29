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

// Package backend chooses the graphics backend for a Windows program.
package backend

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// readPE is a test seam.
var readPE = peinfo.Read

type rule struct {
	dll     string
	backend config.Backend
}

// rules is ordered by precedence: the first rule whose DLL is imported wins.
var rules = []rule{
	{"d3d12.dll", config.D3DMetal},
	{"d3d11.dll", config.DXMT},
	{"d3d10.dll", config.DXMT},
	{"d3d10_1.dll", config.DXMT},
	{"d3d10core.dll", config.DXMT},
	{"dxgi.dll", config.DXMT},
	{"d3d9.dll", config.DXVK},
	{"d3d8.dll", config.DXVK},
	{"ddraw.dll", config.WineD3D},
	{"vulkan-1.dll", config.Vulkan},
}

// DetectFromImports maps imported DLL names (lowercase) to a backend by the
// precedence table. The second result is a German reason; with no graphics
// import it is WineD3D with a generic reason.
func DetectFromImports(imports []string) (config.Backend, string) {
	b, reason, _ := match(imports)
	return b, reason
}

func match(imports []string) (config.Backend, string, bool) {
	set := make(map[string]bool, len(imports))
	for _, i := range imports {
		set[i] = true
	}
	for _, r := range rules {
		if set[r.dll] {
			return r.backend, ui.ReasonImports(r.dll), true
		}
	}
	return config.WineD3D, ui.ReasonNoGraphicsImport, false
}

// Detect inspects the exe (and, if it has no graphics import, a Unity or
// Unreal sibling) and picks a backend. It never fails: problems yield
// WineD3D with a reason.
func Detect(exePath string) (config.Backend, string) {
	info, err := readPE(exePath)
	if errors.Is(err, peinfo.ErrImports) {
		return config.WineD3D, ui.ReasonImportTableBad
	}
	if err != nil {
		return config.WineD3D, ui.ReasonNotPE(filepath.Base(exePath))
	}
	if b, reason, ok := match(info.Imports); ok {
		return b, reason
	}

	dir := filepath.Dir(exePath)
	candidates := []string{filepath.Join(dir, "UnityPlayer.dll")}
	if m, _ := filepath.Glob(filepath.Join(dir, "*", "Binaries", "Win64", "*.exe")); len(m) > 0 {
		candidates = append(candidates, m[0])
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err != nil {
			continue
		}
		ci, err := readPE(c)
		if err != nil {
			continue
		}
		if b, reason, ok := match(ci.Imports); ok {
			return b, ui.ReasonSibling(filepath.Base(c), reason)
		}
	}
	// Unity loads Direct3D at run time, so its DLL may import nothing useful.
	// Unity games on Windows use Direct3D 11 by default.
	if _, err := os.Stat(candidates[0]); err == nil {
		return config.DXMT, ui.ReasonUnity
	}
	return config.WineD3D, ui.ReasonNoGraphicsImport
}
