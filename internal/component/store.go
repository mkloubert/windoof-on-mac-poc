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

// Package component installs graphics components (DXVK, DXMT, D3DMetal) and
// builds runtime overlays for them.
package component

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	manifestFile = "component.json"
	sourceGPTK   = "user-gptk"
	gptkName     = "d3dmetal"
	defaultRoot  = "redist/lib/external/D3DMetal.framework"
)

// Installed is a component that is present in the data directory.
type Installed struct {
	Manifest index.ComponentManifest
	Dir      string
}

// Store installs and finds components.
type Store struct {
	Layout  paths.Layout
	Index   *index.Index
	Fetcher download.Fetcher
	// PlistVersion reads the version of a D3DMetal framework. If nil,
	// the macOS plutil tool is used.
	PlistVersion func(frameworkDir string) (string, error)
}

// manifest finds the index entry for name and ver ("" means default). A
// user-gptk entry matches any version, because its version is only known
// after the import.
func (s Store) manifest(name, ver string) (index.ComponentManifest, bool) {
	if s.Index == nil {
		return index.ComponentManifest{}, false
	}
	if m, ok := s.Index.Component(name, ver); ok {
		return m, true
	}
	for _, m := range s.Index.Components {
		if m.Name == name && m.Source == sourceGPTK {
			return m, true
		}
	}
	return index.ComponentManifest{}, false
}

// load reads component.json of an installed component. A directory without
// it counts as not installed.
func load(dir string) (Installed, error) {
	file := filepath.Join(dir, manifestFile)
	data, err := os.ReadFile(file)
	if err != nil {
		return Installed{}, err
	}
	var m index.ComponentManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Installed{}, ui.ErrComponentFile(file, err)
	}
	return Installed{Manifest: m, Dir: dir}, nil
}

// findGPTK returns the installed D3DMetal with the given version, or the
// newest installed one if ver is empty.
func (s Store) findGPTK(name, ver string) (Installed, bool) {
	if ver != "" {
		c, err := load(s.Layout.Component(name, ver))
		return c, err == nil
	}
	entries, err := os.ReadDir(filepath.Dir(s.Layout.Component(name, "x")))
	if err != nil {
		return Installed{}, false
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && !strings.Contains(e.Name(), ".tmp-") {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, compareVersions)
	for i := len(names) - 1; i >= 0; i-- {
		if c, err := load(s.Layout.Component(name, names[i])); err == nil {
			return c, true
		}
	}
	return Installed{}, false
}

// compareVersions compares dot-separated versions segment by segment.
// Numeric segments compare as numbers (3.10 > 3.9), others as strings.
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, errX := strconv.ParseUint(as[i], 10, 64)
		y, errY := strconv.ParseUint(bs[i], 10, 64)
		var c int
		if errX == nil && errY == nil {
			c = cmp.Compare(x, y)
		} else {
			c = strings.Compare(as[i], bs[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}

// Available reports whether Ensure can provide the component without the
// user's help: url components must be in the index, user-gptk ones installed.
func (s Store) Available(name, version string) bool {
	if _, ok := s.installed(name, version); ok {
		return true
	}
	m, ok := s.manifest(name, version)
	if !ok {
		return false
	}
	if m.Source == sourceGPTK {
		_, found := s.findGPTK(name, version)
		return found
	}
	return true
}

// installed returns the local install of an exact version, using its stored
// manifest. It needs no index entry.
func (s Store) installed(name, version string) (Installed, bool) {
	if version == "" || strings.ContainsAny(name+version, "/\\") || name == ".." || version == ".." || name == "." || version == "." {
		return Installed{}, false
	}
	c, err := load(s.Layout.Component(name, version))
	if err != nil || c.Manifest.Name != name || c.Manifest.Version != version {
		return Installed{}, false
	}
	return c, true
}

// Pinned returns the local install of an exact version, if it is there. It
// never downloads and needs no index entry.
func (s Store) Pinned(name, version string) (Installed, bool) { return s.installed(name, version) }

// InstalledVersions returns every locally installed version of name, sorted
// by version string. It never downloads.
func (s Store) InstalledVersions(name string) []Installed {
	entries, err := os.ReadDir(filepath.Dir(s.Layout.Component(name, "x")))
	if err != nil {
		return nil
	}
	var out []Installed
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if c, ok := s.installed(name, e.Name()); ok {
			out = append(out, c)
		}
	}
	return out
}

// Ensure returns the component, downloading it first if needed. User-gptk
// components are never downloaded.
func (s Store) Ensure(ctx context.Context, name, version string) (Installed, error) {
	// A pinned version that is installed is used as it is, even if the index
	// no longer lists it: prefixes are frozen.
	if c, ok := s.installed(name, version); ok {
		return c, nil
	}
	m, ok := s.manifest(name, version)
	if !ok {
		return Installed{}, ui.ErrComponentUnknown(name, version)
	}
	if m.Source == sourceGPTK {
		if c, found := s.findGPTK(name, version); found {
			return c, nil
		}
		return Installed{}, ui.ErrD3DMetalMissing
	}
	dir := s.Layout.Component(m.Name, m.Version)
	if c, err := load(dir); err == nil {
		return c, nil
	}
	unlock, err := s.Layout.LockShared()
	if err != nil {
		return Installed{}, err
	}
	defer unlock()
	// Another process may have installed it while we waited for the lock.
	if c, err := load(dir); err == nil {
		return c, nil
	}
	archive, err := s.Fetcher.Fetch(ctx, m.URL, m.SHA256)
	if err != nil {
		return Installed{}, err
	}
	// A directory without component.json is a leftover of a failed install.
	if err := os.RemoveAll(dir); err != nil {
		return Installed{}, err
	}
	if err := download.Extract(archive, dir, m.Root); err != nil {
		return Installed{}, err
	}
	if err := writeManifest(dir, m); err != nil {
		os.RemoveAll(dir)
		return Installed{}, err
	}
	return Installed{Manifest: m, Dir: dir}, nil
}

func writeManifest(dir string, m index.ComponentManifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, manifestFile), data, 0o644)
}

// safeRel checks that p is a relative path without ".." segments.
func safeRel(p string) error {
	clean := filepath.ToSlash(p)
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(clean, "/") || slices.Contains(strings.Split(clean, "/"), "..") {
		return ui.ErrComponentPath(p)
	}
	return nil
}

// ImportGPTK copies D3DMetal out of a Game Porting Toolkit tree. srcRoot
// contains redist/lib/external/D3DMetal.framework (or lib/external/... for
// the toolkit app).
func (s Store) ImportGPTK(srcRoot string) (Installed, error) {
	m, ok := s.manifest(gptkName, "")
	if !ok || m.Source != sourceGPTK {
		return Installed{}, ui.ErrComponentUnknown(gptkName, "")
	}
	root := m.Root
	if root == "" {
		root = defaultRoot
	}
	if err := safeRel(root); err != nil {
		return Installed{}, err
	}
	var fw string
	for _, rel := range []string{root, strings.TrimPrefix(root, "redist/")} {
		cand := filepath.Join(srcRoot, filepath.FromSlash(rel))
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			fw = cand
			break
		}
	}
	if fw == "" {
		return Installed{}, ui.ErrGPTKNoFramework(srcRoot)
	}
	plist := s.PlistVersion
	if plist == nil {
		plist = PlutilVersion
	}
	ver, err := plist(fw)
	if err != nil {
		return Installed{}, ui.ErrGPTKVersion(err)
	}
	ver = strings.TrimSpace(ver)
	if err := safeRel(ver); err != nil || strings.ContainsAny(ver, "/\\") || strings.Contains(ver, "..") || filepath.Clean(ver) == "." {
		return Installed{}, ui.ErrGPTKVersion(ui.ErrComponentPath(ver))
	}
	m.Version = ver
	dir := s.Layout.Component(m.Name, ver)
	unlock, err := s.Layout.LockShared()
	if err != nil {
		return Installed{}, err
	}
	defer unlock()
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return Installed{}, err
	}
	// findGPTK skips names with ".tmp-", so a half copied tree is never used.
	tmp, err := os.MkdirTemp(filepath.Dir(dir), filepath.Base(dir)+".tmp-*")
	if err != nil {
		return Installed{}, err
	}
	if err := copyTree(fw, tmp); err != nil {
		os.RemoveAll(tmp)
		return Installed{}, err
	}
	if err := writeManifest(tmp, m); err != nil {
		os.RemoveAll(tmp)
		return Installed{}, err
	}
	if err := os.RemoveAll(dir); err != nil {
		os.RemoveAll(tmp)
		return Installed{}, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		return Installed{}, err
	}
	return Installed{Manifest: m, Dir: dir}, nil
}

// ExpandEnv returns the environment of c with {dir} replaced by c.Dir.
func ExpandEnv(c Installed) map[string]string {
	out := make(map[string]string, len(c.Manifest.Env))
	for k, v := range c.Manifest.Env {
		out[k] = strings.ReplaceAll(v, "{dir}", c.Dir)
	}
	return out
}
