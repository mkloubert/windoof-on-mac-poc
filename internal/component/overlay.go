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

package component

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const completeMarker = ".complete"

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._@+-]`)

// overlayID is the runtime ID plus the components that change the runtime.
func overlayID(rtID string, comps []Installed) string {
	id := rtID
	for _, c := range comps {
		id += "+" + c.Manifest.Name + "@" + c.Manifest.Version
	}
	return id
}

// overlayDirName turns an ID into a safe directory name. IDs of path
// runtimes contain slashes, so a hash keeps such names unique.
func overlayDirName(id string) string {
	name := unsafeName.ReplaceAllString(id, "_")
	if name != id {
		sum := sha256.Sum256([]byte(id))
		name += "-" + hex.EncodeToString(sum[:4])
	}
	return name
}

// Overlay returns a runtime that contains the RuntimeFiles of comps. The
// original runtime directory is never changed: the overlay is a clone of it.
// Without any RuntimeFiles, rt is returned unchanged.
func Overlay(l paths.Layout, rt wdruntime.Runtime, comps []Installed) (wdruntime.Runtime, error) {
	var with []Installed
	for _, c := range comps {
		if len(c.Manifest.RuntimeFiles) > 0 {
			with = append(with, c)
		}
	}
	if len(with) == 0 {
		return rt, nil
	}
	slices.SortFunc(with, func(a, b Installed) int { return strings.Compare(a.Manifest.Name, b.Manifest.Name) })
	for _, c := range with {
		for _, fm := range c.Manifest.RuntimeFiles {
			if err := safeRel(fm.From); err != nil {
				return rt, err
			}
			if err := safeRel(fm.To); err != nil {
				return rt, err
			}
		}
	}
	id := overlayID(rt.ID, with)
	target := filepath.Join(l.Overlays(), overlayDirName(id))
	out := rt
	out.ID, out.Dir = id, target
	for _, p := range []*string{&out.WineBin, &out.WineserverBin} {
		// Binaries inside the original runtime must point into the overlay.
		if rel, err := filepath.Rel(rt.Dir, *p); filepath.IsAbs(*p) && err == nil && !strings.HasPrefix(rel, "..") {
			*p = rel
		}
	}

	if _, err := os.Stat(filepath.Join(target, completeMarker)); err == nil {
		return out, nil
	}
	unlock, err := l.LockShared()
	if err != nil {
		return rt, err
	}
	defer unlock()
	// Another process may have built it while we waited for the lock.
	if _, err := os.Stat(filepath.Join(target, completeMarker)); err == nil {
		return out, nil
	}
	// A directory without the marker is a leftover of an interrupted build.
	if err := os.RemoveAll(target); err != nil {
		return rt, err
	}
	if err := os.MkdirAll(l.Overlays(), 0o755); err != nil {
		return rt, err
	}
	var rnd [6]byte
	rand.Read(rnd[:])
	tmp := filepath.Join(l.Overlays(), ".tmp-"+hex.EncodeToString(rnd[:]))
	defer os.RemoveAll(tmp)
	if err := buildOverlay(rt.Dir, tmp, with); err != nil {
		return rt, err
	}
	if err := os.Rename(tmp, target); err != nil {
		// Another process may have finished the same overlay first.
		if _, serr := os.Stat(filepath.Join(target, completeMarker)); serr == nil {
			return out, nil
		}
		return rt, err
	}
	return out, nil
}

func buildOverlay(src, tmp string, comps []Installed) error {
	if err := cloneTree(src, tmp); err != nil {
		return err
	}
	for _, c := range comps {
		for _, fm := range c.Manifest.RuntimeFiles {
			dst := filepath.Join(tmp, filepath.FromSlash(fm.To))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			// Remove first: a clone shares data with the original file.
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
			if err := copyFile(filepath.Join(c.Dir, filepath.FromSlash(fm.From)), dst); err != nil {
				return err
			}
		}
	}
	return os.WriteFile(filepath.Join(tmp, completeMarker), nil, 0o644)
}

// copyFile copies a regular file and keeps its mode.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyTree copies a directory recursively. Symlinks stay symlinks.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case d.Type().IsRegular():
			return copyFile(p, target)
		}
		return ui.ErrUnsupportedFileType(p)
	})
}

// InstallPrefixDLLs copies the prefix DLLs of c into the prefix: x86_64 files
// go to system32 and i386 files to syswow64. A file is written only if its
// content differs. only, when not nil, limits the files to these base names
// (for example "d3d9.dll", case does not matter); nil means all files. Then
// it copies the prefix_from_runtime files of c from runtimeDir (the base
// runtime, not the overlay); only does not apply to them. It returns all
// target paths.
func InstallPrefixDLLs(prefixDir, runtimeDir string, c Installed, only []string) ([]string, error) {
	targets := map[string]string{
		"x86_64": filepath.Join(prefixDir, "drive_c", "windows", "system32"),
		"i386":   filepath.Join(prefixDir, "drive_c", "windows", "syswow64"),
	}
	var out []string
	for _, arch := range []string{"x86_64", "i386"} {
		for _, rel := range c.Manifest.PrefixDLLs[arch] {
			if err := safeRel(rel); err != nil {
				return out, err
			}
			if only != nil && !slices.ContainsFunc(only, func(n string) bool { return strings.EqualFold(n, filepath.Base(rel)) }) {
				continue
			}
			dst := filepath.Join(targets[arch], filepath.Base(rel))
			if err := os.MkdirAll(targets[arch], 0o755); err != nil {
				return out, err
			}
			if err := syncFile(filepath.Join(c.Dir, filepath.FromSlash(rel)), dst); err != nil {
				return out, err
			}
			out = append(out, dst)
		}
	}
	for _, fm := range c.Manifest.PrefixFromRuntime {
		src, dst, err := fromRuntimePaths(prefixDir, runtimeDir, fm)
		if err != nil {
			return out, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return out, err
		}
		if err := syncFile(src, dst); err != nil {
			return out, err
		}
		out = append(out, dst)
	}
	return out, nil
}

// fromRuntimePaths checks one prefix_from_runtime entry and returns the
// runtime file and its target in the prefix. To is "<arch>/<name>".
func fromRuntimePaths(prefixDir, runtimeDir string, fm index.FileMap) (string, string, error) {
	if err := safeRel(fm.From); err != nil || strings.Contains(fm.From, `\`) {
		return "", "", ui.ErrComponentPath(fm.From)
	}
	arch, name, ok := strings.Cut(fm.To, "/")
	dirs, known := prefixArchDirs[arch]
	if !ok || !known || name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", "", ui.ErrComponentPath(fm.To)
	}
	return filepath.Join(runtimeDir, filepath.FromSlash(fm.From)), filepath.Join(prefixDir, dirs.prefix, name), nil
}

// prefixArchDirs maps a PE arch to its prefix folder and to the runtime
// folder with Wine's own (builtin) DLLs for it.
var prefixArchDirs = map[string]struct{ prefix, builtin string }{
	"x86_64": {filepath.Join("drive_c", "windows", "system32"), filepath.Join("lib", "wine", "x86_64-windows")},
	"i386":   {filepath.Join("drive_c", "windows", "syswow64"), filepath.Join("lib", "wine", "i386-windows")},
}

// RestorePrefixDLLs undoes InstallPrefixDLLs of c for a run that does not
// use c: every prefix DLL that is still byte-for-byte c's file is replaced
// by the runtime's builtin DLL of the same name (from runtimeDir), or removed
// when the runtime has none, so that Wine uses its builtin again. Files that
// differ from c's file (for example ones the user put there) are left alone.
// Each prefix_from_runtime file of c is removed if it is still byte-for-byte
// the file of runtimeDir; other files are never removed.
// It returns the paths it changed.
func RestorePrefixDLLs(prefixDir, runtimeDir string, c Installed) ([]string, error) {
	return RestorePrefixDLLsOnly(prefixDir, runtimeDir, c, nil)
}

// RestorePrefixDLLsOnly is RestorePrefixDLLs for some files only: only, when
// not nil, limits them to these base names (case does not matter), like in
// InstallPrefixDLLs. nil means all files. The prefix_from_runtime files are
// only undone when only is nil, because profile filters do not apply to them.
func RestorePrefixDLLsOnly(prefixDir, runtimeDir string, c Installed, only []string) ([]string, error) {
	var out []string
	for _, arch := range []string{"x86_64", "i386"} {
		dirs := prefixArchDirs[arch]
		for _, rel := range c.Manifest.PrefixDLLs[arch] {
			if err := safeRel(rel); err != nil {
				return out, err
			}
			name := filepath.Base(rel)
			if only != nil && !slices.ContainsFunc(only, func(n string) bool { return strings.EqualFold(n, name) }) {
				continue
			}
			dst := filepath.Join(prefixDir, dirs.prefix, name)
			have, err := fileHash(dst)
			if err != nil {
				continue // not there (or not readable): nothing of c to undo
			}
			ours, err := fileHash(filepath.Join(c.Dir, filepath.FromSlash(rel)))
			if err != nil || have != ours {
				continue
			}
			builtin := filepath.Join(runtimeDir, dirs.builtin, name)
			if _, err := os.Stat(builtin); err == nil {
				if err := syncFile(builtin, dst); err != nil {
					return out, err
				}
			} else if err := os.Remove(dst); err != nil {
				return out, err
			}
			out = append(out, dst)
		}
	}
	if only != nil {
		// Profile filters do not apply to prefix_from_runtime.
		return out, nil
	}
	for _, fm := range c.Manifest.PrefixFromRuntime {
		src, dst, err := fromRuntimePaths(prefixDir, runtimeDir, fm)
		if err != nil {
			return out, err
		}
		have, err := fileHash(dst)
		if err != nil {
			continue // not there (or not readable): nothing to undo
		}
		ours, err := fileHash(src)
		if err != nil || have != ours {
			continue // not our copy: leave it alone
		}
		if err := os.Remove(dst); err != nil {
			return out, err
		}
		out = append(out, dst)
	}
	return out, nil
}

func fileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// syncFile makes dst a copy of src, but only writes it if the SHA-256 differs.
func syncFile(src, dst string) error {
	want, err := fileHash(src)
	if err != nil {
		return err
	}
	if got, err := fileHash(dst); err == nil && got == want {
		return nil
	}
	tmp := dst + ".windoof-tmp"
	os.Remove(tmp)
	if err := copyFile(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
