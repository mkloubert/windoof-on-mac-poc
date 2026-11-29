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
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ulikunitz/xz"
)

type entry struct {
	name string
	body string
	mode int64
	link string // symlink target if non-empty
}

func buildTar(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: e.mode, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.link != "" {
			h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, e.link, 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.link == "" {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	return buf.Bytes()
}

func gz(t *testing.T, b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func xzb(t *testing.T, b []byte) []byte {
	var buf bytes.Buffer
	w, err := xz.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(b)
	w.Close()
	return buf.Bytes()
}

func writeTemp(t *testing.T, b []byte) string {
	p := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestFetchVerifiesSHA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hello")) }))
	defer srv.Close()
	cache := t.TempDir()
	f := Fetcher{Client: srv.Client(), CacheDir: cache}
	_, err := f.Fetch(context.Background(), srv.URL+"/x", strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("want error naming URL, got %v", err)
	}
	ents, _ := os.ReadDir(cache)
	if len(ents) != 0 {
		t.Fatalf("cache not empty: %v", ents)
	}
}

func TestFetchUsesCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Write([]byte("hello"))
	}))
	defer srv.Close()
	var prog bytes.Buffer
	f := Fetcher{Client: srv.Client(), CacheDir: filepath.Join(t.TempDir(), "sub"), Progress: &prog}
	want := sum([]byte("hello"))
	for i := 0; i < 2; i++ {
		p, err := f.Fetch(context.Background(), srv.URL, want)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(p) != want {
			t.Fatalf("path %s", p)
		}
	}
	if hits != 1 {
		t.Fatalf("hits=%d", hits)
	}
	if prog.Len() == 0 {
		t.Fatal("no progress written")
	}
}

func TestFetchHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	f := Fetcher{Client: srv.Client(), CacheDir: t.TempDir()}
	if _, err := f.Fetch(context.Background(), srv.URL, sum(nil)); err == nil {
		t.Fatal("want error")
	}
}

func TestExtractRootSubtree(t *testing.T) {
	a := writeTemp(t, gz(t, buildTar(t, []entry{
		{name: "./Wine.app/Contents/Resources/wine/bin/wine", body: "x", mode: 0o755},
		{name: "Wine.app/Contents/Resources/wine/share/f", body: "y", mode: 0o644},
		{name: "Wine.app/Contents/Other/z", body: "z", mode: 0o644},
	})))
	dest := filepath.Join(t.TempDir(), "p", "rt")
	if err := Extract(a, dest, "Wine.app/Contents/Resources/wine"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dest, "bin/wine"))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("bin/wine: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "share/f")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Contents")); err == nil {
		t.Fatal("outside root extracted")
	}
	if err := Extract(a, dest, ""); err == nil {
		t.Fatal("existing dest must error")
	}
}

func TestExtractTarXZ(t *testing.T) {
	a := writeTemp(t, xzb(t, buildTar(t, []entry{{name: "r/f.txt", body: "hi", mode: 0o644}})))
	dest := filepath.Join(t.TempDir(), "d")
	if err := Extract(a, dest, "r"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dest, "f.txt"))
	if string(b) != "hi" {
		t.Fatalf("got %q", b)
	}
}

func TestExtractZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: "r/bin/x", Method: zip.Deflate}
	h.SetMode(0o755)
	w, _ := zw.CreateHeader(h)
	w.Write([]byte("exe"))
	zw.Create("r/dir/")
	zw.Close()
	a := writeTemp(t, buf.Bytes())
	dest := filepath.Join(t.TempDir(), "d")
	if err := Extract(a, dest, "r"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dest, "bin/x"))
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("%v %v", fi, err)
	}
}

func TestExtractRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../evil", "a/../../evil", "/abs/evil"} {
		a := writeTemp(t, gz(t, buildTar(t, []entry{{name: name, body: "x", mode: 0o644}})))
		dest := filepath.Join(t.TempDir(), "d")
		if err := Extract(a, dest, ""); err == nil {
			t.Fatalf("%s: want error", name)
		}
		if _, err := os.Stat(dest); err == nil {
			t.Fatalf("%s: dest exists", name)
		}
	}
}

func TestExtractSymlinks(t *testing.T) {
	ok := writeTemp(t, gz(t, buildTar(t, []entry{
		{name: "d/real", body: "x", mode: 0o644},
		{name: "d/Frameworks/lib", link: "../real"},
	})))
	dest := filepath.Join(t.TempDir(), "d")
	if err := Extract(ok, dest, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "d/Frameworks/lib")); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"../../../etc", "/etc/passwd"} {
		bad := writeTemp(t, gz(t, buildTar(t, []entry{{name: "d/l", link: link}})))
		dest := filepath.Join(t.TempDir(), "d")
		if err := Extract(bad, dest, ""); err == nil {
			t.Fatalf("%s: want error", link)
		}
		if _, err := os.Stat(dest); err == nil {
			t.Fatal("dest exists")
		}
	}
}

func TestExtractAtomicOnFailure(t *testing.T) {
	full := gz(t, buildTar(t, []entry{{name: "f", body: strings.Repeat("abcdefgh", 4096), mode: 0o644}}))
	parent := t.TempDir()
	a := writeTemp(t, full[:len(full)/2])
	dest := filepath.Join(parent, "d")
	if err := Extract(a, dest, ""); err == nil {
		t.Fatal("want error")
	}
	ents, _ := os.ReadDir(parent)
	if len(ents) != 0 {
		t.Fatalf("leftovers: %v", ents)
	}
}

func TestExtractUnknownFormat(t *testing.T) {
	a := writeTemp(t, []byte("not an archive at all"))
	dest := filepath.Join(t.TempDir(), "d")
	if err := Extract(a, dest, ""); err == nil {
		t.Fatal("want error")
	}
}

func TestExtractRejectsChainedSymlinkEscape(t *testing.T) {
	a := writeTemp(t, gz(t, buildTar(t, []entry{
		{name: "x", link: "."},
		{name: "x/l", link: "../z"},
	})))
	parent := t.TempDir()
	dest := filepath.Join(parent, "d")
	if err := Extract(a, dest, ""); err == nil {
		t.Fatal("want error")
	}
	ents, _ := os.ReadDir(parent)
	if len(ents) != 0 {
		t.Fatalf("leftovers: %v", ents)
	}
}

func TestExtractRejectsDotDotThroughSymlink(t *testing.T) {
	a := writeTemp(t, gz(t, buildTar(t, []entry{
		{name: "y", link: "."},
		{name: "z", link: "y/.."},
	})))
	parent := t.TempDir()
	dest := filepath.Join(parent, "d")
	if err := Extract(a, dest, ""); err == nil {
		t.Fatal("want error")
	}
	ents, _ := os.ReadDir(parent)
	if len(ents) != 0 {
		t.Fatalf("leftovers: %v", ents)
	}
}

func TestExtractFrameworkStyleSymlinks(t *testing.T) {
	a := writeTemp(t, gz(t, buildTar(t, []entry{
		{name: "F/Versions/A/lib", body: "x", mode: 0o644},
		{name: "F/Versions/Current", link: "A"},
		{name: "F/lib", link: "Versions/Current/lib"},
		{name: "F/dangling", link: "nothing/here"},
	})))
	dest := filepath.Join(t.TempDir(), "d")
	if err := Extract(a, dest, ""); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "F/lib")); err != nil || string(b) != "x" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestVerifySymlinksRejectsEscape(t *testing.T) {
	cases := map[string]string{
		"relative dot-dot": "../x",
		"absolute target":  "/etc/passwd",
	}
	for name, target := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
				t.Fatal(err)
			}
			if err := VerifySymlinks(root); err == nil {
				t.Fatalf("link to %q was accepted", target)
			}
		})
	}
}
