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

package index

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func TestLoadTestdata(t *testing.T) {
	idx, errs := Load("testdata/index", "")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if r, ok := idx.DefaultRuntime(); !ok || r.ID != "gcenx-wine-crossover-test" || !r.Caps.WoW64New {
		t.Fatalf("runtime %+v", r)
	}
	if c, ok := idx.Component("dxmt", ""); !ok || c.Version != "0.80" || len(c.RuntimeFiles) != 1 {
		t.Fatalf("dxmt %+v", c)
	}
	if c, ok := idx.Component("d3dmetal", ""); !ok || c.Source != "user-gptk" {
		t.Fatalf("d3dmetal %+v", c)
	}
	if _, ok := idx.Component("dxmt", "9"); ok {
		t.Fatal("unexpected")
	}
	if len(idx.Deps("vcrun2022")) != 2 || idx.Deps("vcrun2022")[0].URL != "https://example.invalid/vc_x64.exe" {
		t.Fatal("deps")
	}
	if _, ok := idx.Runtime("nope"); ok {
		t.Fatal("unexpected")
	}
	if _, ok := idx.Fixes.Lookup(fixes.Query{ExeName: "fallout2.exe", Product: "Fallout 2"}); !ok {
		t.Fatal("fix lookup")
	}
}

func TestLoadRejectsBadSHA(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.toml"), []byte(`version = 1
[[runtime]]
id = "bad"
url = "u"
sha256 = "ABC"
[[component]]
name = "x"
version = "1"
source = "url"
url = "u"
sha256 = "`+strings.Repeat("A", 64)+`"
[[component]]
name = "g"
version = "1"
source = "user-gptk"
[[dep]]
verb = "v"
url = "u"
sha256 = "short"
`), 0o644)
	idx, errs := Load(dir, "")
	if len(errs) != 3 {
		t.Fatalf("errs %v", errs)
	}
	if len(idx.Runtimes) != 0 || len(idx.Deps("v")) != 0 {
		t.Fatal("bad entries kept")
	}
	if len(idx.Components) != 1 || idx.Components[0].Name != "g" {
		t.Fatalf("components %+v", idx.Components)
	}
}

func TestSupports(t *testing.T) {
	c := Capabilities{Backends: []config.Backend{config.DXVK}}
	if !c.Supports(config.DXVK) || c.Supports(config.D3DMetal) {
		t.Fatal("dxvk caps")
	}
	e := Capabilities{}
	if !e.Supports(config.WineD3D) || e.Supports(config.DXVK) {
		t.Fatal("empty caps")
	}
}

func makeTarGz(t *testing.T) []byte {
	t.Helper()
	idxToml, err := os.ReadFile("testdata/index/index.toml")
	if err != nil {
		t.Fatal(err)
	}
	fix, _ := os.ReadFile("testdata/index/fixes/fallout2.toml")
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(name string, data []byte) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg})
		tw.Write(data)
	}
	add("index.toml", idxToml)
	tw.WriteHeader(&tar.Header{Name: "fixes/", Mode: 0o755, Typeflag: tar.TypeDir})
	add("fixes/fallout2.toml", fix)
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

type env struct {
	u     Updater
	calls int
	fail  bool
	now   time.Time
}

func newEnv(t *testing.T, signer ed25519.PrivateKey, pub ed25519.PublicKey) *env {
	e := &env{now: time.Unix(1_700_000_000, 0)}
	body := makeTarGz(t)
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(signer, body)))
	e.u = Updater{
		URL:       "https://example.invalid/index.tar.gz",
		PublicKey: pub,
		Layout:    paths.Layout{Root: t.TempDir()},
		Now:       func() time.Time { return e.now },
		Get: func(ctx context.Context, url string) ([]byte, error) {
			e.calls++
			if e.fail {
				return nil, errors.New("offline")
			}
			if strings.HasSuffix(url, ".sig") {
				return sig, nil
			}
			return body, nil
		},
	}
	return e
}

func keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestEnsureVerifiesSignature(t *testing.T) {
	_, priv := keys(t)
	otherPub, _ := keys(t)
	e := newEnv(t, priv, otherPub)
	_, _, err := e.u.Ensure(context.Background(), true)
	if !errors.Is(err, ui.ErrNoIndex) {
		t.Fatalf("err %v", err)
	}
	if _, serr := os.Stat(e.u.Layout.IndexDir()); serr == nil {
		t.Fatal("index installed despite bad signature")
	}
}

func TestEnsureNoKey(t *testing.T) {
	_, priv := keys(t)
	e := newEnv(t, priv, nil)
	if _, _, err := e.u.Ensure(context.Background(), true); !errors.Is(err, ui.ErrNoIndexKey) {
		t.Fatalf("err %v", err)
	}
}

func TestEnsureOfflineUsesCache(t *testing.T) {
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	idx, warn, err := e.u.Ensure(context.Background(), true)
	if err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	if _, ok := idx.Fixes.Lookup(fixes.Query{ExeName: "fallout2.exe", Product: "Fallout 2"}); !ok {
		t.Fatal("fixes missing")
	}
	e.fail = true
	idx, warn, err = e.u.Ensure(context.Background(), true)
	if err != nil || idx == nil || warn != ui.MsgIndexOffline(errors.New("offline")) {
		t.Fatal(idx, warn, err)
	}
	// a second successful update replaces the cache
	e.fail = false
	if _, warn, err = e.u.Ensure(context.Background(), true); err != nil || warn != "" {
		t.Fatal(err, warn)
	}
	for _, s := range []string{".new", ".old"} {
		if _, serr := os.Stat(e.u.Layout.IndexDir() + s); serr == nil {
			t.Fatal("leftover " + s)
		}
	}
}

func TestEnsureDailyThrottle(t *testing.T) {
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	ctx := context.Background()
	if _, _, err := e.u.Ensure(ctx, false); err != nil {
		t.Fatal(err)
	}
	n := e.calls
	e.now = e.now.Add(time.Hour)
	if _, _, err := e.u.Ensure(ctx, false); err != nil || e.calls != n {
		t.Fatal("fetched within 24h", err)
	}
	e.now = e.now.Add(24 * time.Hour)
	if _, _, err := e.u.Ensure(ctx, false); err != nil || e.calls == n {
		t.Fatal("did not fetch after 25h", err)
	}
}

func TestEnsureCorruptCacheRefreshes(t *testing.T) {
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	ctx := context.Background()
	if _, _, err := e.u.Ensure(ctx, false); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(e.u.Layout.IndexDir(), "index.toml"), []byte("not [valid"), 0o644)
	n := e.calls
	e.now = e.now.Add(time.Hour)
	if _, _, err := e.u.Ensure(ctx, false); err != nil || e.calls == n {
		t.Fatal("corrupt cache was not refreshed", err, e.calls)
	}
	// corrupt cache and refresh failing -> ErrNoIndex
	os.WriteFile(filepath.Join(e.u.Layout.IndexDir(), "index.toml"), []byte("not [valid"), 0o644)
	e.fail = true
	if _, _, err := e.u.Ensure(ctx, false); !errors.Is(err, ui.ErrNoIndex) {
		t.Fatal(err)
	}
}

func TestEnsureWarnsAboutSkippedEntries(t *testing.T) {
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	ctx := context.Background()
	if _, _, err := e.u.Ensure(ctx, false); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(e.u.Layout.IndexDir(), "index.toml")
	data, _ := os.ReadFile(f)
	os.WriteFile(f, append(data, []byte("\n[[dep]]\nverb = \"x\"\nsha256 = \"bad\"\n")...), 0o644)
	e.now = e.now.Add(time.Hour)
	_, warn, err := e.u.Ensure(ctx, false)
	if err != nil || !strings.Contains(warn, "1 entries skipped") {
		t.Fatal(warn, err)
	}
}

func TestLoadRejectsUnsafeNamesAndPaths(t *testing.T) {
	sha := strings.Repeat("a", 64)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.toml"), []byte(`version = 1
[[runtime]]
id = ".."
url = "u"
sha256 = "`+sha+`"
[[runtime]]
id = "a/b"
url = "u"
sha256 = "`+sha+`"
[[runtime]]
id = "absbin"
url = "u"
sha256 = "`+sha+`"
wine_bin = "/bin/sh"
[[runtime]]
id = "upserver"
url = "u"
sha256 = "`+sha+`"
wineserver_bin = "../../x"
[[runtime]]
id = "uproot"
url = "u"
sha256 = "`+sha+`"
root = "a/../.."
[[runtime]]
id = "good-1.0+x"
url = "u"
sha256 = "`+sha+`"
root = "Wine.app/Contents"
wine_bin = "bin/wine"
[[component]]
name = "."
version = "1"
source = "url"
url = "u"
sha256 = "`+sha+`"
[[component]]
name = "x"
version = "../../etc"
source = "url"
url = "u"
sha256 = "`+sha+`"
[[component]]
name = "rf"
version = "1"
source = "url"
url = "u"
sha256 = "`+sha+`"
runtime_files = [{ from = "a", to = "/etc/passwd" }]
[[component]]
name = "pd"
version = "1"
source = "url"
url = "u"
sha256 = "`+sha+`"
prefix_dlls = { x86_64 = ["../d3d11.dll"] }
[[component]]
name = "g"
version = "../x"
source = "user-gptk"
[[component]]
name = "ok"
version = "2.5"
source = "url"
url = "u"
sha256 = "`+sha+`"
prefix_dlls = { x86_64 = ["x64/d3d11.dll"] }
runtime_files = [{ from = "lib/a.so", to = "lib/wine/a.so" }]
[[component]]
name = "d3dmetal"
source = "user-gptk"
[[dep]]
verb = "../v"
url = "u"
sha256 = "`+sha+`"
[[dep]]
verb = "vcrun2022"
url = "u"
sha256 = "`+sha+`"
`), 0o644)
	idx, errs := Load(dir, "")
	if len(errs) != 11 {
		t.Errorf("got %d errors, want 11: %v", len(errs), errs)
	}
	if len(idx.Runtimes) != 1 || idx.Runtimes[0].ID != "good-1.0+x" {
		t.Errorf("runtimes %+v", idx.Runtimes)
	}
	var names []string
	for _, c := range idx.Components {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "ok,d3dmetal" {
		t.Errorf("components %v", names)
	}
	if len(idx.DepList) != 1 || idx.DepList[0].Verb != "vcrun2022" {
		t.Errorf("deps %+v", idx.DepList)
	}
}

func TestEnsureBadSignatureWithCacheWarnsDistinctly(t *testing.T) {
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	if _, _, err := e.u.Ensure(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	other, _ := keys(t)
	e.u.PublicKey = other
	idx, warn, err := e.u.Ensure(context.Background(), true)
	if err != nil || idx == nil || warn != ui.MsgIndexBadSignature(ui.ErrIndexSignature) {
		t.Fatalf("warn %q, err %v", warn, err)
	}
}

func TestLoadChecksDepUnpackArgs(t *testing.T) {
	sha := strings.Repeat("a", 64)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.toml"), []byte(`version = 1
[[dep]]
verb = "good"
url = "u"
sha256 = "`+sha+`"
kind = "exe"
unpack_args = ["/Q", "/T:{dir}"]
run = "DXSETUP.exe"
[[dep]]
verb = "nodir"
url = "u"
sha256 = "`+sha+`"
kind = "exe"
unpack_args = ["/Q"]
run = "DXSETUP.exe"
[[dep]]
verb = "norun"
url = "u"
sha256 = "`+sha+`"
kind = "exe"
unpack_args = ["/T:{dir}"]
[[dep]]
verb = "escape"
url = "u"
sha256 = "`+sha+`"
kind = "exe"
unpack_args = ["/T:{dir}"]
run = "../x.exe"
[[dep]]
verb = "msi"
url = "u"
sha256 = "`+sha+`"
kind = "msi"
unpack_args = ["/T:{dir}"]
run = "a.exe"
`), 0o644)
	idx, errs := Load(dir, "")
	if len(errs) != 4 {
		t.Errorf("got %d errors, want 4: %v", len(errs), errs)
	}
	if len(idx.DepList) != 1 || idx.DepList[0].Verb != "good" || len(idx.DepList[0].UnpackArgs) != 2 {
		t.Errorf("deps %+v", idx.DepList)
	}
}
