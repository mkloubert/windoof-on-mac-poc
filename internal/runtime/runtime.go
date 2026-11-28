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

// Package runtime finds, installs and removes Wine runtimes. It must not be
// confused with the standard library package of the same name.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	manifestFile = "runtime.json"
	pathPrefix   = "path:"
	pathCapsFile = "windoof-runtime.toml"
)

// Runtime is an installed (or user-provided) Wine runtime.
type Runtime struct {
	ID            string
	Dir           string
	WineBin       string // relative to Dir, or absolute
	WineserverBin string
	Arch          string
	Caps          index.Capabilities
	FromPath      bool
}

func (r Runtime) abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	d, err := filepath.Abs(r.Dir)
	if err != nil {
		d = r.Dir
	}
	return filepath.Join(d, p)
}

// Wine returns the absolute path of the wine binary.
func (r Runtime) Wine() string { return r.abs(r.WineBin) }

// Wineserver returns the absolute path of the wineserver binary.
func (r Runtime) Wineserver() string { return r.abs(r.WineserverBin) }

// Source resolves a runtime spec. The bool says whether the source is
// responsible for the spec.
type Source interface {
	Resolve(ctx context.Context, spec string) (Runtime, bool, error)
}

func fromManifest(layout paths.Layout, m index.RuntimeManifest) Runtime {
	return Runtime{
		ID: m.ID, Dir: layout.Runtime(m.ID),
		WineBin: m.WineBin, WineserverBin: m.WineserverBin,
		Arch: m.Arch, Caps: m.Caps,
	}
}

// load reads runtime.json of an installed runtime. A directory without
// runtime.json counts as not installed.
func load(layout paths.Layout, id string) (Runtime, error) {
	if id == "" || strings.ContainsAny(id, "/\\") || strings.HasPrefix(id, ".") {
		return Runtime{}, ui.ErrRuntimeUnknown(id)
	}
	file := filepath.Join(layout.Runtime(id), manifestFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return Runtime{}, ui.ErrRuntimeNotInstalled(id)
	}
	if err != nil {
		return Runtime{}, ui.ErrRuntimeFile(file, err)
	}
	var m index.RuntimeManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Runtime{}, ui.ErrRuntimeFile(file, err)
	}
	return fromManifest(layout, m), nil
}

// IndexSource installs runtimes listed in the index.
type IndexSource struct {
	Index   *index.Index
	Layout  paths.Layout
	Fetcher download.Fetcher
}

// Resolve returns the runtime with id spec, installing it if it is missing.
func (s IndexSource) Resolve(ctx context.Context, spec string) (Runtime, bool, error) {
	if strings.HasPrefix(spec, pathPrefix) {
		return Runtime{}, false, nil
	}
	if rt, err := load(s.Layout, spec); err == nil {
		return rt, true, nil
	}
	if s.Index == nil {
		return Runtime{}, false, nil
	}
	m, ok := s.Index.Runtime(spec)
	if !ok {
		return Runtime{}, false, nil
	}
	rt, err := s.install(ctx, m)
	return rt, true, err
}

func (s IndexSource) install(ctx context.Context, m index.RuntimeManifest) (Runtime, error) {
	unlock, err := s.Layout.LockShared()
	if err != nil {
		return Runtime{}, err
	}
	defer unlock()
	// Another process may have installed it while we waited for the lock.
	if rt, err := load(s.Layout, m.ID); err == nil {
		return rt, nil
	}
	archive, err := s.Fetcher.Fetch(ctx, m.URL, m.SHA256)
	if err != nil {
		return Runtime{}, err
	}
	dir := s.Layout.Runtime(m.ID)
	// A directory without runtime.json is a leftover of a failed install.
	if err := os.RemoveAll(dir); err != nil {
		return Runtime{}, err
	}
	if err := download.Extract(archive, dir, m.Root); err != nil {
		return Runtime{}, err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, manifestFile), data, 0o644)
	}
	if err != nil {
		os.RemoveAll(dir)
		return Runtime{}, err
	}
	return fromManifest(s.Layout, m), nil
}

// PathSource handles "path:/abs" specs for runtimes the user provides.
type PathSource struct{}

// Resolve checks the directory and reads its optional capabilities file.
func (PathSource) Resolve(_ context.Context, spec string) (Runtime, bool, error) {
	dir, ok := strings.CutPrefix(spec, pathPrefix)
	if !ok {
		return Runtime{}, false, nil
	}
	if !filepath.IsAbs(dir) {
		return Runtime{}, true, ui.ErrRuntimePathNotAbs(spec)
	}
	dir = filepath.Clean(dir)
	st, err := os.Stat(filepath.Join(dir, "bin", "wine"))
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return Runtime{}, true, ui.ErrRuntimeNoWine(dir)
	}
	rt := Runtime{
		ID: pathPrefix + dir, Dir: dir,
		WineBin: "bin/wine", WineserverBin: "bin/wineserver",
		Caps:     index.Capabilities{Backends: []config.Backend{config.WineD3D, config.DXVK, config.Vulkan}},
		FromPath: true,
	}
	file := filepath.Join(dir, pathCapsFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return rt, true, nil
	}
	if err == nil {
		err = toml.Unmarshal(data, &rt.Caps)
	}
	if err != nil {
		return Runtime{}, true, ui.ErrRuntimeFile(file, err)
	}
	return rt, true, nil
}
