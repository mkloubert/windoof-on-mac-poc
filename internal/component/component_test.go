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

package component_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gw.Close()
	return buf.Bytes()
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newStore(t *testing.T, idx *index.Index) component.Store {
	t.Helper()
	l := paths.Layout{Root: t.TempDir()}
	return component.Store{
		Layout: l, Index: idx,
		Fetcher:      download.Fetcher{Client: http.DefaultClient, CacheDir: l.Cache()},
		PlistVersion: func(string) (string, error) { return "3.0", nil },
	}
}

func TestEnsureURLComponent(t *testing.T) {
	archive := tarGz(t, map[string]string{"dxvk-2.5/x64/d3d9.dll": "dll", "other/f": "x"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	sum := sha256.Sum256(archive)
	idx := &index.Index{Components: []index.ComponentManifest{{
		Name: "dxvk", Version: "2.5", URL: srv.URL + "/dxvk.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		Root: "dxvk-2.5", Source: "url", Default: true,
	}}}
	s := newStore(t, idx)
	if s.Available("dxvk", "") != true {
		t.Fatal("dxvk should be available")
	}
	c, err := s.Ensure(context.Background(), "dxvk", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "x64", "d3d9.dll")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "component.json")); err != nil {
		t.Fatal(err)
	}
	if c.Manifest.Version != "2.5" || c.Dir != s.Layout.Component("dxvk", "2.5") {
		t.Fatalf("unexpected %+v", c)
	}
	// Second call reuses the installation.
	if _, err := s.Ensure(context.Background(), "dxvk", "2.5"); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureReplacesPartialDir(t *testing.T) {
	archive := tarGz(t, map[string]string{"r/a.dll": "dll"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	sum := sha256.Sum256(archive)
	idx := &index.Index{Components: []index.ComponentManifest{{
		Name: "dxvk", Version: "1", URL: srv.URL, SHA256: hex.EncodeToString(sum[:]), Root: "r", Source: "url", Default: true,
	}}}
	s := newStore(t, idx)
	write(t, filepath.Join(s.Layout.Component("dxvk", "1"), "junk"), "x") // no component.json
	c, err := s.Ensure(context.Background(), "dxvk", "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "junk")); err == nil {
		t.Fatal("partial leftover should be gone")
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "a.dll")); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureUnknown(t *testing.T) {
	s := newStore(t, &index.Index{})
	if _, err := s.Ensure(context.Background(), "nope", ""); err == nil {
		t.Fatal("expected error")
	}
	if s.Available("nope", "") {
		t.Fatal("should not be available")
	}
}

func gptkIndex() *index.Index {
	return &index.Index{Components: []index.ComponentManifest{{
		Name: "d3dmetal", Version: "", Source: "user-gptk", Default: true,
		Root: "redist/lib/external/D3DMetal.framework",
	}}}
}

func TestEnsureGPTKMissing(t *testing.T) {
	s := newStore(t, gptkIndex())
	_, err := s.Ensure(context.Background(), "d3dmetal", "")
	if !errors.Is(err, ui.ErrD3DMetalMissing) {
		t.Fatalf("got %v", err)
	}
	if s.Available("d3dmetal", "") {
		t.Fatal("should not be available")
	}
}

func TestImportGPTK(t *testing.T) {
	s := newStore(t, gptkIndex())
	src := t.TempDir()
	fw := filepath.Join(src, "redist", "lib", "external", "D3DMetal.framework")
	write(t, filepath.Join(fw, "Versions", "A", "D3DMetal"), "bin")
	write(t, filepath.Join(src, "redist", "lib", "external", "libd3dshared.dylib"), "other")
	c, err := s.ImportGPTK(src)
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir != s.Layout.Component("d3dmetal", "3.0") {
		t.Fatalf("dir %s", c.Dir)
	}
	if b, err := os.ReadFile(filepath.Join(c.Dir, "Versions", "A", "D3DMetal")); err != nil || string(b) != "bin" {
		t.Fatalf("copy missing: %v", err)
	}
	if !s.Available("d3dmetal", "3.0") || !s.Available("d3dmetal", "") {
		t.Fatal("should be available after import")
	}
	got, err := s.Ensure(context.Background(), "d3dmetal", "")
	if err != nil || got.Dir != c.Dir {
		t.Fatalf("ensure: %v %+v", err, got)
	}
	// Importing again replaces the old copy.
	if _, err := s.ImportGPTK(src); err != nil {
		t.Fatal(err)
	}
}

func TestImportGPTKNoFramework(t *testing.T) {
	s := newStore(t, gptkIndex())
	if _, err := s.ImportGPTK(t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func fakeRT(t *testing.T) (paths.Layout, wdruntime.Runtime) {
	t.Helper()
	l := paths.Layout{Root: t.TempDir()}
	rt := testutil.FakeRuntime(t, filepath.Join(l.Root, "runtimes", "wine-1"))
	rt.ID = "wine-1"
	return l, rt
}

func dxmt(t *testing.T) component.Installed {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x86_64-unix", "winemetal.so"), "so")
	return component.Installed{Dir: dir, Manifest: index.ComponentManifest{
		Name: "dxmt", Version: "0.7",
		RuntimeFiles: []index.FileMap{{From: "x86_64-unix/winemetal.so", To: "lib/wine/x86_64-unix/winemetal.so"}},
	}}
}

func TestOverlayCopiesRuntimeFiles(t *testing.T) {
	l, rt := fakeRT(t)
	c := dxmt(t)
	out, err := component.Overlay(l, rt, []component.Installed{c})
	if err != nil {
		t.Fatal(err)
	}
	if out.Dir == rt.Dir || out.ID != rt.ID+"+dxmt@0.7" {
		t.Fatalf("got %+v", out)
	}
	if filepath.Dir(out.Dir) != l.Overlays() {
		t.Fatalf("dir %s", out.Dir)
	}
	if _, err := os.Stat(out.Wine()); err != nil {
		t.Fatal(err)
	}
	so := filepath.Join(out.Dir, "lib", "wine", "x86_64-unix", "winemetal.so")
	if _, err := os.Stat(so); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(rt.Dir, "lib", "wine", "x86_64-unix", "winemetal.so")); err == nil {
		t.Fatal("original runtime must stay untouched")
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(so, old, old)
	out2, err := component.Overlay(l, rt, []component.Installed{c})
	if err != nil || out2.Dir != out.Dir {
		t.Fatalf("second: %v", err)
	}
	st, _ := os.Stat(so)
	if !st.ModTime().Equal(old.Truncate(time.Nanosecond)) && st.ModTime().Sub(old).Abs() > time.Second {
		t.Fatal("overlay was rebuilt")
	}
}

func TestOverlayRebuildsIncomplete(t *testing.T) {
	l, rt := fakeRT(t)
	c := dxmt(t)
	out, err := component.Overlay(l, rt, []component.Installed{c})
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(out.Dir, ".complete"))
	write(t, filepath.Join(out.Dir, "junk"), "x")
	out, err = component.Overlay(l, rt, []component.Installed{c})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out.Dir, "junk")); err == nil {
		t.Fatal("junk should be gone")
	}
	if _, err := os.Stat(filepath.Join(out.Dir, ".complete")); err != nil {
		t.Fatal(err)
	}
}

func TestOverlayRejectsBadPaths(t *testing.T) {
	l, rt := fakeRT(t)
	for _, fm := range []index.FileMap{
		{From: "../x", To: "a"}, {From: "/etc/passwd", To: "a"},
		{From: "a", To: "../../x"}, {From: "a", To: "/abs"},
	} {
		c := dxmt(t)
		c.Manifest.RuntimeFiles = []index.FileMap{fm}
		if _, err := component.Overlay(l, rt, []component.Installed{c}); err == nil {
			t.Fatalf("expected error for %+v", fm)
		}
	}
}

func TestOverlayNoRuntimeFiles(t *testing.T) {
	l, rt := fakeRT(t)
	c := component.Installed{Dir: t.TempDir(), Manifest: index.ComponentManifest{Name: "dxvk", Version: "2"}}
	out, err := component.Overlay(l, rt, []component.Installed{c})
	if err != nil || out.Dir != rt.Dir || out.ID != rt.ID {
		t.Fatalf("got %+v %v", out, err)
	}
}

func dxvk(t *testing.T, a, b string) component.Installed {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x64", "d3d9.dll"), a)
	write(t, filepath.Join(dir, "x32", "d3d9.dll"), b)
	return component.Installed{Dir: dir, Manifest: index.ComponentManifest{
		Name: "dxvk", Version: "2",
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll"}, "i386": {"x32/d3d9.dll"}},
	}}
}

func TestInstallPrefixDLLsIdempotent(t *testing.T) {
	prefix := t.TempDir()
	c := dxvk(t, "64", "32")
	got, err := component.InstallPrefixDLLs(prefix, "", c, nil)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	sys32 := filepath.Join(prefix, "drive_c", "windows", "system32", "d3d9.dll")
	wow := filepath.Join(prefix, "drive_c", "windows", "syswow64", "d3d9.dll")
	for p, want := range map[string]string{sys32: "64", wow: "32"} {
		if b, err := os.ReadFile(p); err != nil || string(b) != want {
			t.Fatalf("%s: %q %v", p, b, err)
		}
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(sys32, old, old)
	if _, err := component.InstallPrefixDLLs(prefix, "", c, nil); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(sys32); st.ModTime().Sub(old).Abs() > time.Second {
		t.Fatal("unchanged file was rewritten")
	}
	c2 := dxvk(t, "64-new", "32")
	if _, err := component.InstallPrefixDLLs(prefix, "", c2, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(sys32); string(b) != "64-new" {
		t.Fatalf("not overwritten: %q", b)
	}
}

func TestInstallPrefixDLLsRejectsBadPath(t *testing.T) {
	c := dxvk(t, "a", "b")
	c.Manifest.PrefixDLLs = map[string][]string{"x86_64": {"../evil.dll"}}
	if _, err := component.InstallPrefixDLLs(t.TempDir(), "", c, nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestExpandEnv(t *testing.T) {
	c := component.Installed{Dir: "/c/dir", Manifest: index.ComponentManifest{
		Env: map[string]string{"A": "{dir}/lib", "B": "plain"},
	}}
	got := component.ExpandEnv(c)
	if got["A"] != "/c/dir/lib" || got["B"] != "plain" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestImportGPTKRejectsBadVersion(t *testing.T) {
	for _, v := range []string{".", "..", "./", "a/b", `a\b`, "1..2", "", "x/.."} {
		s := newStore(t, gptkIndex())
		s.PlistVersion = func(string) (string, error) { return v, nil }
		src := t.TempDir()
		write(t, filepath.Join(src, "redist", "lib", "external", "D3DMetal.framework", "f"), "x")
		if _, err := s.ImportGPTK(src); err == nil {
			t.Errorf("version %q accepted", v)
		}
	}
}

func TestFindNewestGPTKNumeric(t *testing.T) {
	s := newStore(t, gptkIndex())
	src := t.TempDir()
	write(t, filepath.Join(src, "redist", "lib", "external", "D3DMetal.framework", "f"), "x")
	for _, v := range []string{"3.9", "3.10", "3.2"} {
		s.PlistVersion = func(string) (string, error) { return v, nil }
		if _, err := s.ImportGPTK(src); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.Ensure(context.Background(), "d3dmetal", "")
	if err != nil || c.Dir != s.Layout.Component("d3dmetal", "3.10") {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestEnsureInstalledVersionNotInIndex(t *testing.T) {
	archive := tarGz(t, map[string]string{"r/x64/d3d9.dll": "old"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	sum := sha256.Sum256(archive)
	idx := &index.Index{Components: []index.ComponentManifest{{
		Name: "dxvk", Version: "2.5", URL: srv.URL, SHA256: hex.EncodeToString(sum[:]), Root: "r", Source: "url", Default: true,
	}}}
	s := newStore(t, idx)
	if _, err := s.Ensure(context.Background(), "dxvk", "2.5"); err != nil {
		t.Fatal(err)
	}
	// An index update drops 2.5; the installed copy must still be used.
	idx.Components = []index.ComponentManifest{{Name: "dxvk", Version: "2.6", URL: srv.URL, SHA256: hex.EncodeToString(sum[:]), Root: "r", Source: "url", Default: true}}
	c, err := s.Ensure(context.Background(), "dxvk", "2.5")
	if err != nil {
		t.Fatal(err)
	}
	if c.Manifest.Version != "2.5" || c.Dir != s.Layout.Component("dxvk", "2.5") {
		t.Errorf("got %+v", c)
	}
	if !s.Available("dxvk", "2.5") {
		t.Error("installed version not available")
	}
	if _, err := s.Ensure(context.Background(), "dxvk", "2.4"); err == nil || err.Error() != ui.ErrComponentUnknown("dxvk", "2.4").Error() {
		t.Errorf("missing everywhere: %v", err)
	}
	if _, err := s.Ensure(context.Background(), "dxvk", "../dxvk/2.5"); err == nil {
		t.Error("unsafe version accepted")
	}
}

func TestEnsureConcurrentInstallsOnce(t *testing.T) {
	archive := tarGz(t, map[string]string{"r/a.dll": "dll"})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(50 * time.Millisecond) // let the other goroutine catch up
		w.Write(archive)
	}))
	defer srv.Close()
	sum := sha256.Sum256(archive)
	idx := &index.Index{Components: []index.ComponentManifest{{
		Name: "dxvk", Version: "1", URL: srv.URL, SHA256: hex.EncodeToString(sum[:]), Root: "r", Source: "url", Default: true,
	}}}
	s := newStore(t, idx)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Ensure(context.Background(), "dxvk", "1")
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d downloads, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(s.Layout.Component("dxvk", "1"), "a.dll")); err != nil {
		t.Error(err)
	}
}

func TestInstallPrefixDLLsOnly(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"x64/d3d8.dll", "x64/d3d9.dll", "x64/d3d11.dll", "x32/d3d9.dll", "x32/d3d11.dll"} {
		write(t, filepath.Join(dir, n), n)
	}
	c := component.Installed{Dir: dir, Manifest: index.ComponentManifest{
		Name: "dxvk", Version: "3",
		PrefixDLLs: map[string][]string{
			"x86_64": {"x64/d3d8.dll", "x64/d3d9.dll", "x64/d3d11.dll"},
			"i386":   {"x32/d3d9.dll", "x32/d3d11.dll"},
		},
	}}
	prefix := t.TempDir()
	got, err := component.InstallPrefixDLLs(prefix, "", c, []string{"D3D9.dll"})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	sys32 := filepath.Join(prefix, "drive_c", "windows", "system32")
	wow := filepath.Join(prefix, "drive_c", "windows", "syswow64")
	for _, p := range []string{filepath.Join(sys32, "d3d9.dll"), filepath.Join(wow, "d3d9.dll")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	for _, p := range []string{filepath.Join(sys32, "d3d8.dll"), filepath.Join(sys32, "d3d11.dll"), filepath.Join(wow, "d3d11.dll")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("not filtered: %s", p)
		}
	}
	// An empty, non-nil list installs nothing.
	if got, err := component.InstallPrefixDLLs(t.TempDir(), "", c, []string{}); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	// nil installs all.
	if got, err := component.InstallPrefixDLLs(t.TempDir(), "", c, nil); err != nil || len(got) != 5 {
		t.Fatalf("nil: %v %v", got, err)
	}
}

// A profile combines components: only the ones with runtime files change the
// overlay, so DXVK (prefix DLLs) and KosmicKrisp (env) give the DXMT overlay.
func TestOverlaySeveralComponents(t *testing.T) {
	l, rt := fakeRT(t)
	kk := component.Installed{Dir: t.TempDir(), Manifest: index.ComponentManifest{
		Name: "kosmickrisp", Version: "1", Env: map[string]string{"VK_DRIVER_FILES": "{dir}/icd.json"},
	}}
	out, err := component.Overlay(l, rt, []component.Installed{kk, dxvk(t, "a", "b"), dxmt(t)})
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != rt.ID+"+dxmt@0.7" {
		t.Fatalf("id %s", out.ID)
	}
	if _, err := os.Stat(filepath.Join(out.Dir, "lib", "wine", "x86_64-unix", "winemetal.so")); err != nil {
		t.Fatal(err)
	}
}

func TestRestorePrefixDLLsOnly(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"x64/d3d9.dll", "x64/d3d11.dll"} {
		write(t, filepath.Join(dir, n), n)
	}
	c := component.Installed{Dir: dir, Manifest: index.ComponentManifest{
		Name: "dxvk", Version: "3",
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll", "x64/d3d11.dll"}},
	}}
	prefix := t.TempDir()
	if _, err := component.InstallPrefixDLLs(prefix, "", c, nil); err != nil {
		t.Fatal(err)
	}
	rt := t.TempDir()
	write(t, filepath.Join(rt, "lib", "wine", "x86_64-windows", "d3d11.dll"), "builtin")
	got, err := component.RestorePrefixDLLsOnly(prefix, rt, c, []string{"D3D11.dll"})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v %v", got, err)
	}
	sys32 := filepath.Join(prefix, "drive_c", "windows", "system32")
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d11.dll")); string(b) != "builtin" {
		t.Errorf("d3d11.dll %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "x64/d3d9.dll" {
		t.Errorf("d3d9.dll %q", b)
	}
	// An empty, non-nil list restores nothing.
	if got, err := component.RestorePrefixDLLsOnly(prefix, rt, c, []string{}); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
}

// winmmComp is a component with one prefix DLL and one file that comes from
// the runtime, like the steam-webhelper proxy.
func winmmComp(t *testing.T) component.Installed {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "x86_64-windows", "winmm.dll"), "proxy")
	return component.Installed{Dir: dir, Manifest: index.ComponentManifest{
		Name: "steam-webhelper", Version: "whfix-1",
		PrefixDLLs: map[string][]string{"x86_64": {"x86_64-windows/winmm.dll"}},
		PrefixFromRuntime: []index.FileMap{
			{From: "lib/wine/x86_64-windows/winmm.dll", To: "x86_64/winmm_orig.dll"},
			{From: "lib/wine/i386-windows/winmm.dll", To: "i386/winmm_orig.dll"},
		},
	}}
}

func TestInstallPrefixFromRuntime(t *testing.T) {
	rt := t.TempDir()
	rt64 := filepath.Join(rt, "lib", "wine", "x86_64-windows", "winmm.dll")
	write(t, rt64, "builtin-1")
	write(t, filepath.Join(rt, "lib", "wine", "i386-windows", "winmm.dll"), "builtin-32")
	c := winmmComp(t)
	prefix := t.TempDir()
	sys32 := filepath.Join(prefix, "drive_c", "windows", "system32")
	wow := filepath.Join(prefix, "drive_c", "windows", "syswow64")
	// A profile filter does not apply to prefix_from_runtime.
	got, err := component.InstallPrefixDLLs(prefix, rt, c, []string{})
	if err != nil || !slices.Equal(got, []string{filepath.Join(sys32, "winmm_orig.dll"), filepath.Join(wow, "winmm_orig.dll")}) {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(sys32, "winmm.dll")); err == nil {
		t.Error("filtered prefix DLL was installed")
	}
	got, err = component.InstallPrefixDLLs(prefix, rt, c, nil)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %v %v", got, err)
	}
	for p, want := range map[string]string{
		filepath.Join(sys32, "winmm.dll"):      "proxy",
		filepath.Join(sys32, "winmm_orig.dll"): "builtin-1",
		filepath.Join(wow, "winmm_orig.dll"):   "builtin-32",
	} {
		if b, err := os.ReadFile(p); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", p, b, err)
		}
	}
	// A new runtime file is copied again on the next run.
	write(t, rt64, "builtin-2")
	if _, err := component.InstallPrefixDLLs(prefix, rt, c, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(sys32, "winmm_orig.dll")); string(b) != "builtin-2" {
		t.Errorf("not updated: %q", b)
	}
	if _, err := os.Stat(filepath.Join(sys32, "winmm_orig.dll.windoof-tmp")); err == nil {
		t.Error("temp file left behind")
	}
	// A missing runtime file is an error.
	os.Remove(rt64)
	if _, err := component.InstallPrefixDLLs(t.TempDir(), rt, c, nil); err == nil {
		t.Error("expected error for missing runtime file")
	}
}

func TestInstallPrefixFromRuntimeRejectsBadPath(t *testing.T) {
	rt := t.TempDir()
	write(t, filepath.Join(rt, "winmm.dll"), "x")
	for _, fm := range []index.FileMap{
		{From: "../winmm.dll", To: "x86_64/winmm_orig.dll"},
		{From: "winmm.dll", To: "x86_64/../../evil.dll"},
		{From: "winmm.dll", To: "arm64/winmm_orig.dll"},
		{From: "winmm.dll", To: "winmm_orig.dll"},
	} {
		c := winmmComp(t)
		c.Manifest.PrefixFromRuntime = []index.FileMap{fm}
		if _, err := component.InstallPrefixDLLs(t.TempDir(), rt, c, nil); err == nil {
			t.Errorf("expected error for %+v", fm)
		}
	}
}

func TestRestorePrefixFromRuntime(t *testing.T) {
	rt := t.TempDir()
	write(t, filepath.Join(rt, "lib", "wine", "x86_64-windows", "winmm.dll"), "builtin-64")
	write(t, filepath.Join(rt, "lib", "wine", "i386-windows", "winmm.dll"), "builtin-32")
	c := winmmComp(t)
	prefix := t.TempDir()
	if _, err := component.InstallPrefixDLLs(prefix, rt, c, nil); err != nil {
		t.Fatal(err)
	}
	sys32 := filepath.Join(prefix, "drive_c", "windows", "system32")
	wow := filepath.Join(prefix, "drive_c", "windows", "syswow64")
	// The user changed the 32-bit copy: it must stay.
	write(t, filepath.Join(wow, "winmm_orig.dll"), "user")
	// A filtered restore (upgrade) does not touch prefix_from_runtime.
	if _, err := component.RestorePrefixDLLsOnly(prefix, rt, c, []string{"winmm.dll"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sys32, "winmm_orig.dll")); err != nil {
		t.Fatal("filtered restore removed winmm_orig.dll")
	}
	if b, _ := os.ReadFile(filepath.Join(sys32, "winmm.dll")); string(b) != "builtin-64" {
		t.Errorf("winmm.dll %q", b)
	}
	got, err := component.RestorePrefixDLLs(prefix, rt, c)
	if err != nil || !slices.Contains(got, filepath.Join(sys32, "winmm_orig.dll")) {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(sys32, "winmm_orig.dll")); err == nil {
		t.Error("identical winmm_orig.dll was kept")
	}
	if b, _ := os.ReadFile(filepath.Join(wow, "winmm_orig.dll")); string(b) != "user" {
		t.Errorf("changed file was touched: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(sys32, "winmm.dll")); string(b) != "builtin-64" {
		t.Errorf("winmm.dll %q", b)
	}
	// Nothing left to do: no error, no change.
	if got, err := component.RestorePrefixDLLs(prefix, rt, c); err != nil || len(got) != 0 {
		t.Fatalf("second: %v %v", got, err)
	}
}
