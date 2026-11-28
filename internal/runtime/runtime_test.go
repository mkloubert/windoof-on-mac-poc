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

package runtime_test

import (
	"archive/tar"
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

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gw.Close()
	return buf.Bytes()
}

func newStore(t *testing.T, srvURL string, archive []byte) (wdruntime.Store, paths.Layout) {
	t.Helper()
	sum := sha256.Sum256(archive)
	layout := paths.Layout{Root: t.TempDir()}
	idx := &index.Index{Runtimes: []index.RuntimeManifest{{
		ID: "wine-1", URL: srvURL + "/wine.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		Root: "wine", WineBin: "bin/wine", WineserverBin: "bin/wineserver",
		Default: true, Caps: index.Capabilities{WoW64New: true},
	}}}
	fetcher := download.Fetcher{Client: http.DefaultClient, CacheDir: layout.Cache()}
	return wdruntime.Store{
		Sources: []wdruntime.Source{wdruntime.IndexSource{Index: idx, Layout: layout, Fetcher: fetcher}, wdruntime.PathSource{}},
		Layout:  layout, Index: idx,
	}, layout
}

func TestEnsureInstallsFromIndex(t *testing.T) {
	archive := tarGz(t, map[string]string{"wine/bin/wine": "x", "wine/bin/wineserver": "y", "other/file": "z"})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(archive)
	}))
	defer srv.Close()
	store, layout := newStore(t, srv.URL, archive)

	rt, err := store.Ensure(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rt.ID != "wine-1" || rt.Dir != layout.Runtime("wine-1") || !rt.Caps.WoW64New {
		t.Fatalf("unexpected runtime %+v", rt)
	}
	for _, f := range []string{rt.Wine(), rt.Wineserver(), filepath.Join(rt.Dir, "runtime.json")} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(rt.Dir, "other")); err == nil {
		t.Fatal("files outside Root were extracted")
	}
	before := hits.Load()
	if _, err := store.Ensure(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != before {
		t.Fatal("second Ensure used the network")
	}
	loaded, err := store.Load("wine-1")
	if err != nil || loaded.Wine() != rt.Wine() || !loaded.Caps.WoW64New {
		t.Fatalf("Load: %+v, %v", loaded, err)
	}
	ids, _ := store.Installed()
	if len(ids) != 1 || ids[0] != "wine-1" {
		t.Fatalf("Installed = %v", ids)
	}
}

func TestEnsureUsesGlobalDefault(t *testing.T) {
	store, _ := newStore(t, "http://127.0.0.1:1", []byte("x"))
	store.Global = config.Global{DefaultRuntime: "nope"}
	if _, err := store.Ensure(context.Background(), ""); err == nil {
		t.Fatal("want error for unknown global default")
	}
}

func TestEnsurePathSource(t *testing.T) {
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	store, _ := newStore(t, "http://127.0.0.1:1", []byte("x"))
	rt, err := store.Ensure(context.Background(), "path:"+dir)
	if err != nil {
		t.Fatal(err)
	}
	if !rt.FromPath || !rt.Caps.Supports(config.DXVK) || rt.Caps.WoW64New {
		t.Fatalf("unexpected runtime %+v", rt)
	}
	if rt.Wine() != filepath.Join(dir, "bin", "wine") {
		t.Fatalf("Wine() = %s", rt.Wine())
	}
}

func TestPathSourceReadsCapsFile(t *testing.T) {
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	os.WriteFile(filepath.Join(dir, "windoof-runtime.toml"), []byte("wow64_new = true\nbackends = [\"dxmt\"]\n"), 0o644)
	rt, _, err := wdruntime.PathSource{}.Resolve(context.Background(), "path:"+dir)
	if err != nil {
		t.Fatal(err)
	}
	if !rt.Caps.WoW64New || !rt.Caps.Supports(config.DXMT) || rt.Caps.Supports(config.DXVK) {
		t.Fatalf("caps = %+v", rt.Caps)
	}
}

func TestEnsurePathMissingWine(t *testing.T) {
	store, _ := newStore(t, "http://127.0.0.1:1", []byte("x"))
	_, err := store.Ensure(context.Background(), "path:"+t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "bin/wine") {
		t.Fatalf("want error mentioning bin/wine, got %v", err)
	}
}

func TestEnsureUnknownID(t *testing.T) {
	store, _ := newStore(t, "http://127.0.0.1:1", []byte("x"))
	if _, err := store.Ensure(context.Background(), "nope"); err == nil {
		t.Fatal("want error")
	}
}

func TestRemoveRefusesInUse(t *testing.T) {
	archive := tarGz(t, map[string]string{"wine/bin/wine": "x"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(archive) }))
	defer srv.Close()
	store, layout := newStore(t, srv.URL, archive)
	if _, err := store.Ensure(context.Background(), "wine-1"); err != nil {
		t.Fatal(err)
	}
	err := store.Remove("wine-1", []string{"game-ab12cd"}, false)
	if err == nil || !strings.Contains(err.Error(), "game-ab12cd") {
		t.Fatalf("want error naming prefix, got %v", err)
	}
	if _, err := os.Stat(layout.Runtime("wine-1")); err != nil {
		t.Fatal("runtime was removed")
	}
	if err := store.Remove("wine-1", []string{"game-ab12cd"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(layout.Runtime("wine-1")); err == nil {
		t.Fatal("runtime still exists")
	}
	if ids, _ := store.Installed(); len(ids) != 0 {
		t.Fatalf("Installed = %v", ids)
	}
}

func TestDirWithoutManifestIsNotInstalled(t *testing.T) {
	store, layout := newStore(t, "http://127.0.0.1:1", []byte("x"))
	os.MkdirAll(layout.Runtime("half"), 0o755)
	if ids, _ := store.Installed(); len(ids) != 0 {
		t.Fatalf("Installed = %v", ids)
	}
	if _, err := store.Load("half"); err == nil {
		t.Fatal("want error")
	}
}
