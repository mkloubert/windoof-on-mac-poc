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

package gamefiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// tempPrefix starts the names of temp files. No game file starts with it.
const tempPrefix = ".windoof-tmp-"

// checkRel checks that to is a clean relative "/" path: no empty, "." or
// ".." parts, no backslash and no control characters.
func checkRel(to string) error {
	if to == "" || strings.HasPrefix(to, "/") || strings.ContainsRune(to, '\\') {
		return ui.ErrGameFilePath(to)
	}
	for _, r := range to {
		if r < 0x20 || r == 0x7f {
			return ui.ErrGameFilePath(to)
		}
	}
	for _, part := range strings.Split(to, "/") {
		if part == "" || part == "." || part == ".." {
			return ui.ErrGameFilePath(to)
		}
	}
	if filepath.IsAbs(filepath.FromSlash(to)) {
		return ui.ErrGameFilePath(to)
	}
	return nil
}

// inside reports whether p is root or lies below it. Both must be clean
// absolute paths with symlinks resolved.
func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolveRoot makes dir absolute and resolves its symlinks.
func resolveRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// target finds the path of to below the resolved root. It resolves the
// parent folder and checks that it stays inside root. With create, missing
// parent folders are made (after the check of the nearest existing one).
// The target itself is never followed: a symlink or any other non-regular
// file there is an error. exists tells whether a regular file is there.
func target(root, to string, create bool) (p string, exists bool, err error) {
	if err := checkRel(to); err != nil {
		return "", false, err
	}
	parent := filepath.Join(root, filepath.FromSlash(path.Dir(to)))
	base := path.Base(to)
	rp, err := filepath.EvalSymlinks(parent)
	if errors.Is(err, fs.ErrNotExist) {
		// The nearest existing folder above must be inside root, too.
		if err := ancestorInside(root, parent, to); err != nil {
			return "", false, err
		}
		if !create {
			// The file is missing. A later write checks again.
			return filepath.Join(parent, base), false, nil
		}
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return "", false, err
		}
		rp, err = filepath.EvalSymlinks(parent)
	}
	if err != nil {
		return "", false, err
	}
	if !inside(root, rp) {
		return "", false, ui.ErrGameFileOutside(to)
	}
	p = filepath.Join(rp, base)
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return p, false, nil
	}
	if err != nil {
		return "", false, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		return "", false, ui.ErrGameFileSymlink(p)
	}
	if !fi.Mode().IsRegular() {
		return "", false, ui.ErrGameFileNotRegular(p)
	}
	return p, true, nil
}

// ancestorInside checks that the nearest existing folder above the
// missing folder parent lies inside root.
func ancestorInside(root, parent, to string) error {
	anc := parent
	for {
		next := filepath.Dir(anc)
		if next == anc {
			return ui.ErrGameFileOutside(to)
		}
		anc = next
		ra, err := filepath.EvalSymlinks(anc)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !inside(root, ra) {
			return ui.ErrGameFileOutside(to)
		}
		return nil
	}
}

// hashFile returns the SHA-256 of a file as hex.
func hashFile(p string) (string, error) {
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

// copyAtomic copies src to dst through a temp file in the folder of dst
// and a rename. It returns the SHA-256 of the copied data.
func copyAtomic(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	h := sha256.New()
	if err := writeTemp(dst, func(w io.Writer) error {
		_, err := io.Copy(io.MultiWriter(w, h), in)
		return err
	}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// writeAtomic writes data to dst through a temp file and a rename.
func writeAtomic(dst string, data []byte) error {
	return writeTemp(dst, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func writeTemp(dst string, fill func(io.Writer) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(dst), tempPrefix+"*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = fill(tmp); err != nil {
		return err
	}
	if err = tmp.Chmod(0o644); err != nil {
		return err
	}
	// Flush the data to disk before the rename, so that a ledger or a
	// backup survives a power loss.
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// appIDName reports whether name is a plain decimal AppID ("10", not
// "010", "+10" or "-1").
func appIDName(name string) bool {
	n, err := strconv.Atoi(name)
	return err == nil && n > 0 && strconv.Itoa(n) == name
}
