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

package download

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ulikunitz/xz"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Extract unpacks the subtree root of archive (.tar.gz, .tar.xz or .zip, detected
// by magic bytes) directly into dest. It extracts to a temporary sibling directory
// and renames it, so dest either does not exist or is complete. An existing dest
// is an error.
func Extract(archive, dest, root string) (err error) {
	if _, serr := os.Lstat(dest); serr == nil {
		return ui.ErrExtractExists(dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	var rnd [6]byte
	rand.Read(rnd[:])
	tmp := dest + ".tmp-" + hex.EncodeToString(rnd[:])
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(tmp)
		}
	}()
	x := &extractor{tmp: tmp, root: normalize(root)}
	if err = x.run(archive); err != nil {
		return ui.ErrExtract(archive, err)
	}
	if root != "" && !x.found {
		return ui.ErrExtract(archive, ui.ErrExtractRootEmpty(root))
	}
	if err = verifySymlinks(tmp); err != nil {
		return ui.ErrExtract(archive, err)
	}
	return os.Rename(tmp, dest)
}

func inside(base, p string) bool {
	return p == base || strings.HasPrefix(p, base+string(filepath.Separator))
}

// verifySymlinks resolves every symlink under root component by component, the
// way the OS does (".." applies to the physically resolved path), and rejects
// any that leaves root. Dangling links are fine while they stay inside.
func verifySymlinks(root string) error {
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink == 0 {
			return err
		}
		target, err := os.Readlink(p)
		if err != nil {
			return err
		}
		bad := ui.ErrExtractUnsafeLink(p, target)
		if filepath.IsAbs(target) {
			return bad
		}
		cur := filepath.Dir(p)
		rest := strings.Split(filepath.ToSlash(target), "/")
		hops := 0
		for len(rest) > 0 {
			c := rest[0]
			rest = rest[1:]
			switch c {
			case "", ".":
				continue
			case "..":
				cur = filepath.Dir(cur)
			default:
				next := filepath.Join(cur, c)
				fi, lerr := os.Lstat(next)
				if lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
					if hops++; hops > 255 {
						return bad
					}
					t, rerr := os.Readlink(next)
					if rerr != nil || filepath.IsAbs(t) {
						return bad
					}
					rest = append(strings.Split(filepath.ToSlash(t), "/"), rest...)
					continue
				}
				cur = next
			}
			if !inside(base, cur) {
				return bad
			}
		}
		return nil
	})
}

// normalize strips "./" and trailing slashes; "" and "." both mean the archive root.
func normalize(name string) string {
	n := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if n == "." {
		return ""
	}
	return n
}

type extractor struct {
	tmp   string
	root  string
	found bool
}

func (x *extractor) run(archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [6]byte
	n, _ := io.ReadFull(f, magic[:])
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	m := magic[:n]
	switch {
	case len(m) >= 2 && m[0] == 0x1f && m[1] == 0x8b:
		zr, err := gzip.NewReader(bufio.NewReader(f))
		if err != nil {
			return err
		}
		return x.tar(zr)
	case len(m) >= 6 && string(m) == "\xfd7zXZ\x00":
		xr, err := xz.NewReader(bufio.NewReader(f))
		if err != nil {
			return err
		}
		return x.tar(xr)
	case len(m) >= 4 && string(m[:2]) == "PK":
		st, err := f.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			return err
		}
		return x.zip(zr)
	}
	return ui.ErrExtractFormat(archive)
}

// rel maps an archive entry name to a path relative to dest. ok is false when the
// entry lies outside root. Unsafe names are an error even outside root.
func (x *extractor) rel(name string) (string, bool, error) {
	raw := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(raw, "/") {
		return "", false, ui.ErrExtractUnsafePath(name)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", false, ui.ErrExtractUnsafePath(name)
		}
	}
	n := normalize(raw)
	if x.root == "" {
		return n, true, nil
	}
	if n == x.root {
		return "", true, nil
	}
	if strings.HasPrefix(n, x.root+"/") {
		return n[len(x.root)+1:], true, nil
	}
	return "", false, nil
}

// target returns the on-disk path for rel, after verifying that no symlink in
// the parent chain leads out of tmp.
func (x *extractor) target(rel string) (string, error) {
	p := filepath.Join(x.tmp, filepath.FromSlash(rel))
	parent := filepath.Dir(p)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	base, err := filepath.EvalSymlinks(x.tmp)
	if err != nil {
		return "", err
	}
	if real != base && !strings.HasPrefix(real, base+string(filepath.Separator)) {
		return "", ui.ErrExtractUnsafePath(rel)
	}
	return p, nil
}

func (x *extractor) mkdir(rel string, mode os.FileMode) error {
	x.found = true
	if rel == "" {
		return nil
	}
	p, err := x.target(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return err
	}
	return os.Chmod(p, mode.Perm()|0o700)
}

func (x *extractor) file(rel string, mode os.FileMode, r io.Reader) error {
	x.found = true
	if rel == "" {
		return nil
	}
	p, err := x.target(rel)
	if err != nil {
		return err
	}
	os.Remove(p)
	out, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(p, mode.Perm()|0o600)
}

func (x *extractor) symlink(name, rel, linkname string) error {
	x.found = true
	if rel == "" {
		return nil
	}
	l := strings.ReplaceAll(linkname, "\\", "/")
	if strings.HasPrefix(l, "/") {
		return ui.ErrExtractUnsafeLink(name, linkname)
	}
	resolved := path.Join(path.Dir(rel), l)
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return ui.ErrExtractUnsafeLink(name, linkname)
	}
	p, err := x.target(rel)
	if err != nil {
		return err
	}
	// Resolve against the real parent: earlier symlinks in the chain may make
	// the lexical check above wrong.
	realParent, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return err
	}
	base, err := filepath.EvalSymlinks(x.tmp)
	if err != nil {
		return err
	}
	real := filepath.Join(realParent, filepath.FromSlash(l))
	if real != base && !strings.HasPrefix(real, base+string(filepath.Separator)) {
		return ui.ErrExtractUnsafeLink(name, linkname)
	}
	os.Remove(p)
	return os.Symlink(linkname, p)
}

func (x *extractor) hardlink(name, rel, linkname string) error {
	x.found = true
	if rel == "" {
		return nil
	}
	lrel, ok, err := x.rel(linkname)
	if err != nil || !ok || lrel == "" {
		return ui.ErrExtractUnsafeLink(name, linkname)
	}
	src, err := x.target(lrel)
	if err != nil {
		return err
	}
	p, err := x.target(rel)
	if err != nil {
		return err
	}
	os.Remove(p)
	return os.Link(src, p)
}

func (x *extractor) tar(r io.Reader) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, ok, err := x.rel(h.Name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		mode := os.FileMode(h.Mode)
		switch h.Typeflag {
		case tar.TypeDir:
			err = x.mkdir(rel, mode)
		case tar.TypeReg:
			err = x.file(rel, mode, tr)
		case tar.TypeSymlink:
			err = x.symlink(h.Name, rel, h.Linkname)
		case tar.TypeLink:
			err = x.hardlink(h.Name, rel, h.Linkname)
		}
		if err != nil {
			return err
		}
	}
}

func (x *extractor) zip(zr *zip.Reader) error {
	for _, zf := range zr.File {
		rel, ok, err := x.rel(zf.Name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		mode := zf.Mode()
		switch {
		case mode.IsDir() || strings.HasSuffix(zf.Name, "/"):
			err = x.mkdir(rel, mode)
		case mode&os.ModeSymlink != 0:
			var rc io.ReadCloser
			if rc, err = zf.Open(); err == nil {
				var b []byte
				b, err = io.ReadAll(rc)
				rc.Close()
				if err == nil {
					err = x.symlink(zf.Name, rel, string(b))
				}
			}
		case mode.IsRegular():
			var rc io.ReadCloser
			if rc, err = zf.Open(); err == nil {
				err = x.file(rel, mode, rc)
				rc.Close()
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}
