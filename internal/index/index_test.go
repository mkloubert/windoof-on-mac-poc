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
	"slices"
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

const steamSHA = "7d3654531c32d941b8cae81c4137fc542172bfa9635f169cb392f245a0a12bcb"

func steamComponents() string {
	sha := strings.Repeat("a", 64)
	var b strings.Builder
	for _, n := range []string{"dxmt", "dxvk", "kosmickrisp"} {
		b.WriteString("[[component]]\nname = \"" + n + "\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" + sha + "\"\ndefault = true\n")
	}
	return b.String()
}

const goodSteam = `
[steam]
setup_url = "https://cdn.cloudflare.steamstatic.com/client/installer/SteamSetup.exe"
setup_sha256 = "` + steamSHA + `"
setup_args = ["/S"]
windows_version = "win11"
args = ["-cef-disable-gpu"]
revision = 1
registry = [
  { key = 'HKEY_CURRENT_USER\Software\Valve\Steam', name = "x", type = "REG_DWORD", value = "0" },
]
`

const goodProfile = `
[[profile]]
name = "steam"
components = ["dxmt", "dxvk", "kosmickrisp"]
dxvk = { prefix_dlls = ["d3d8.dll", "d3d9.dll"], overrides = ["d3d8", "d3d9"] }
`

func loadString(t *testing.T, data string) (*Index, []error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.toml"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(dir, "")
}

func TestLoadSteamAndProfile(t *testing.T) {
	idx, errs := loadString(t, "version = 10\n"+steamComponents()+goodSteam+goodProfile)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	s := idx.Steam
	if s == nil || s.SetupSHA256 != steamSHA || !slices.Equal(s.SetupArgs, []string{"/S"}) ||
		s.WindowsVersion != "win11" || !slices.Equal(s.Args, []string{"-cef-disable-gpu"}) ||
		s.Revision != 1 || len(s.Registry) != 1 || s.Registry[0].Type != "REG_DWORD" {
		t.Fatalf("steam %+v", s)
	}
	p, ok := idx.Profile("steam")
	if !ok || !slices.Equal(p.Components, []string{"dxmt", "dxvk", "kosmickrisp"}) {
		t.Fatalf("profile %+v", p)
	}
	f := p.Filters["dxvk"]
	if len(p.Filters) != 1 || !slices.Equal(f.PrefixDLLs, []string{"d3d8.dll", "d3d9.dll"}) || !slices.Equal(f.Overrides, []string{"d3d8", "d3d9"}) {
		t.Fatalf("filters %+v", p.Filters)
	}
	if _, ok := idx.Profile("nope"); ok {
		t.Fatal("unknown profile found")
	}

	// A bad entry is skipped with an error; the rest of the index stays.
	bad := map[string]string{
		"bad sha":           strings.Replace(goodSteam, steamSHA, "ABC", 1),
		"bad version":       strings.Replace(goodSteam, `"win11"`, `"win12"`, 1),
		"no url":            strings.Replace(goodSteam, `setup_url = "https://cdn.cloudflare.steamstatic.com/client/installer/SteamSetup.exe"`, "", 1),
		"http url":          strings.Replace(goodSteam, `"https://cdn.`, `"http://cdn.`, 1),
		"negative revision": strings.Replace(goodSteam, `revision = 1`, `revision = -1`, 1),
		"autostart key":     strings.Replace(goodSteam, `Software\Valve\Steam`, `Software\Microsoft\Windows\CurrentVersion\Run`, 1),
		"bracket in key":    strings.Replace(goodSteam, `Software\Valve\Steam`, `Software\[x]`, 1),
		"bad registry type": strings.Replace(goodSteam, `"REG_DWORD"`, `"REG_BINARY"`, 1),
	}
	for name, steam := range bad {
		idx, errs := loadString(t, "version = 10\n"+steamComponents()+steam+goodProfile)
		if idx.Steam != nil || len(errs) != 1 {
			t.Errorf("%s: steam %+v errs %v", name, idx.Steam, errs)
		}
		if _, ok := idx.Profile("steam"); !ok {
			t.Errorf("%s: profile lost", name)
		}
	}

	badProfiles := map[string]string{
		"unknown component":  strings.Replace(goodProfile, `"kosmickrisp"]`, `"kosmickrisp", "nope"]`, 1),
		"unsafe name":        strings.Replace(goodProfile, `name = "steam"`, `name = "../steam"`, 1),
		"no components":      strings.Replace(goodProfile, `components = ["dxmt", "dxvk", "kosmickrisp"]`, `components = []`, 1),
		"filter not listed":  strings.Replace(goodProfile, `components = ["dxmt", "dxvk", "kosmickrisp"]`, `components = ["dxmt", "kosmickrisp"]`, 1),
		"unknown filter key": strings.Replace(goodProfile, `overrides = ["d3d8", "d3d9"]`, `overrides = ["d3d8"], env = ["x"]`, 1),
		"filter not a table": strings.Replace(goodProfile, `dxvk = {`, `dxvk = "x"
x = {`, 1),
		"bad list":       strings.Replace(goodProfile, `overrides = ["d3d8", "d3d9"]`, `overrides = [1]`, 1),
		"path in filter": strings.Replace(goodProfile, `"d3d8.dll"`, `"../d3d8.dll"`, 1),
		"duplicate name": goodProfile + goodProfile,
		"no default": strings.Replace(goodProfile, `components = ["dxmt", "dxvk", "kosmickrisp"]`, `components = ["dxmt", "dxvk", "kosmickrisp", "nodefault"]`, 1) +
			"[[component]]\nname = \"nodefault\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" + strings.Repeat("a", 64) + "\"\ndefault = false\n",
	}
	for name, prof := range badProfiles {
		idx, errs := loadString(t, "version = 10\n"+steamComponents()+goodSteam+prof)
		if len(errs) == 0 {
			t.Errorf("%s: no error", name)
		}
		if name == "no default" && !strings.Contains(errors.Join(errs...).Error(), ui.ErrIndexProfileNoDefault(ui.IndexWhatProfile("steam"), "nodefault").Error()) {
			t.Errorf("%s: errs %v", name, errs)
		}
		if name == "duplicate name" {
			if len(idx.Profiles) != 1 {
				t.Errorf("%s: profiles %+v", name, idx.Profiles)
			}
			continue
		}
		if _, ok := idx.Profile("steam"); ok {
			t.Errorf("%s: bad profile kept", name)
		}
		if idx.Steam == nil {
			t.Errorf("%s: steam lost", name)
		}
	}
}

func TestLoadWithoutSteam(t *testing.T) {
	idx, errs := loadString(t, "version = 9\n"+steamComponents())
	if len(errs) != 0 || idx.Steam != nil || len(idx.Profiles) != 0 {
		t.Fatalf("idx %+v errs %v", idx, errs)
	}
}

func TestLoadPrefixFromRuntime(t *testing.T) {
	sha := strings.Repeat("a", 64)
	comp := func(name, extra string) string {
		return "[[component]]\nname = \"" + name + "\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" + sha + "\"\n" + extra + "\n"
	}
	data := "version = 11\n" +
		comp("good", `prefix_dlls = { x86_64 = ["x64/winmm.dll"] }
prefix_from_runtime = [ { from = "lib/wine/x86_64-windows/winmm.dll", to = "x86_64/winmm_orig.dll" }, { from = "lib/wine/i386-windows/winmm.dll", to = "i386/winmm_orig.dll" } ]`) +
		comp("dotdot", `prefix_from_runtime = [ { from = "../x/winmm.dll", to = "x86_64/winmm_orig.dll" } ]`) +
		comp("abs", `prefix_from_runtime = [ { from = "/lib/winmm.dll", to = "x86_64/winmm_orig.dll" } ]`) +
		comp("backslash", `prefix_from_runtime = [ { from = 'lib\wine\winmm.dll', to = "x86_64/winmm_orig.dll" } ]`) +
		comp("emptyfrom", `prefix_from_runtime = [ { from = "", to = "x86_64/winmm_orig.dll" } ]`) +
		comp("badarch", `prefix_from_runtime = [ { from = "lib/winmm.dll", to = "arm64/winmm_orig.dll" } ]`) +
		comp("todotdot", `prefix_from_runtime = [ { from = "lib/winmm.dll", to = "x86_64/../winmm_orig.dll" } ]`) +
		comp("tobackslash", `prefix_from_runtime = [ { from = "lib/winmm.dll", to = 'x86_64\winmm_orig.dll' } ]`) +
		comp("notdll", `prefix_from_runtime = [ { from = "lib/winmm.dll", to = "x86_64/winmm_orig.exe" } ]`) +
		comp("badname", `prefix_from_runtime = [ { from = "lib/winmm.dll", to = "x86_64/.dll" } ]`) +
		comp("clash", `prefix_dlls = { x86_64 = ["x64/WinMM_orig.dll"] }
prefix_from_runtime = [ { from = "lib/winmm.dll", to = "x86_64/winmm_orig.dll" } ]`) +
		// The same base name for the other arch is fine.
		comp("otherarch", `prefix_dlls = { i386 = ["x32/winmm_orig.dll"] }
prefix_from_runtime = [ { from = "lib/winmm.dll", to = "x86_64/winmm_orig.dll" } ]`)
	idx, errs := loadString(t, data)
	if len(errs) != 10 {
		t.Errorf("got %d errors, want 10: %v", len(errs), errs)
	}
	var names []string
	for _, c := range idx.Components {
		names = append(names, c.Name)
	}
	if !slices.Equal(names, []string{"good", "otherarch"}) {
		t.Fatalf("components %v", names)
	}
	want := []FileMap{
		{From: "lib/wine/x86_64-windows/winmm.dll", To: "x86_64/winmm_orig.dll"},
		{From: "lib/wine/i386-windows/winmm.dll", To: "i386/winmm_orig.dll"},
	}
	if !slices.Equal(idx.Components[0].PrefixFromRuntime, want) {
		t.Errorf("prefix_from_runtime %+v", idx.Components[0].PrefixFromRuntime)
	}
}

func TestComponentGameFilesValid(t *testing.T) {
	sha := strings.Repeat("a", 64)
	data := "version = 12\n[[component]]\nname = \"cnc\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" + sha + "\"\ndefault = false\n" +
		"game_files = [{from=\"ddraw.dll\", to=\"ddraw.dll\"}, {from=\"ddraw.ini\", to=\"sub/ddraw.ini\"}]\n"
	idx, errs := loadString(t, data)
	if len(errs) != 0 || len(idx.Components) != 1 {
		t.Fatalf("errs %v, components %d", errs, len(idx.Components))
	}
	c := idx.Components[0]
	if len(c.GameFiles) != 2 || !c.HasGameFiles() {
		t.Errorf("game_files %+v", c.GameFiles)
	}
}

func TestComponentGameFilesRejected(t *testing.T) {
	sha := strings.Repeat("a", 64)
	cases := map[string]string{
		"abs":       `default = false` + "\n" + `game_files = [{from="a", to="/abs"}]`,
		"dotdot":    `default = false` + "\n" + `game_files = [{from="a", to="../x"}]`,
		"emptyfrom": `default = false` + "\n" + `game_files = [{from="", to="a"}]`,
		"emptyto":   `default = false` + "\n" + `game_files = [{from="a", to=""}]`,
		"backslash": `default = false` + "\n" + `game_files = [{from="a", to='a\b'}]`,
		"dup":       `default = false` + "\n" + `game_files = [{from="a", to="x/y"}, {from="b", to="x/./y"}]`,
		"dupcase":   `default = false` + "\n" + `game_files = [{from="a", to="DDraw.dll"}, {from="b", to="ddraw.DLL"}]`,
		"dupcase2":  `default = false` + "\n" + `game_files = [{from="a", to="Sub/a.ini"}, {from="b", to="sub/./A.ini"}]`,
		"default":   `default = true` + "\n" + `game_files = [{from="a", to="a"}]`,
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			data := "version = 12\n[[component]]\nname = \"c\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" + sha + "\"\n" + extra + "\n"
			idx, errs := loadString(t, data)
			if len(errs) != 1 || len(idx.Components) != 0 {
				t.Errorf("errs %v, components %d", errs, len(idx.Components))
			}
		})
	}
}

func loadWithFix(t *testing.T, comp, fix string) (*Index, []error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.toml"), []byte("version = 12\n"+comp), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "fixes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixes", "gf.toml"), []byte(fix), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(dir, "")
}

const gfFix = "id = \"gf-fix\"\n[match]\nsteam_appid = 77\n[game_files]\ncomponents = [{name=\"cnc\", version=\"1\"}]\n"

func gfComponent(extra string) string {
	return "[[component]]\nname = \"cnc\"\nversion = \"1\"\nsource = \"url\"\nurl = \"u\"\nsha256 = \"" +
		strings.Repeat("a", 64) + "\"\ndefault = false\n" + extra + "\n"
}

func TestFixGameFilesOK(t *testing.T) {
	idx, errs := loadWithFix(t, gfComponent(`game_files = [{from="a", to="a"}]`), gfFix)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); !ok {
		t.Error("fix missing")
	}
}

func TestFixGameFilesUnknownComponent(t *testing.T) {
	idx, errs := loadWithFix(t, gfComponent(`game_files = [{from="a", to="a"}]`), strings.Replace(gfFix, "cnc", "nope", 1))
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); ok {
		t.Error("fix must be dropped")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "gf-fix") {
		t.Errorf("errs %v", errs)
	}
}

func TestFixGameFilesComponentWithoutGameFiles(t *testing.T) {
	idx, errs := loadWithFix(t, gfComponent(""), gfFix)
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); ok {
		t.Error("fix must be dropped")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "gf-fix") {
		t.Errorf("errs %v", errs)
	}
}

func TestFixGameFilesDupTargetAcrossComponents(t *testing.T) {
	comps := gfComponent(`game_files = [{from="a", to="Sub/DDraw.dll"}]`) +
		strings.Replace(gfComponent(`game_files = [{from="b", to="sub/ddraw.dll"}]`), `name = "cnc"`, `name = "other"`, 1)
	fix := strings.Replace(gfFix, `components = [{name="cnc", version="1"}]`,
		`components = [{name="cnc", version="1"}, {name="other", version="1"}]`, 1)
	idx, errs := loadWithFix(t, comps, fix)
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); ok {
		t.Error("fix must be dropped")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "gf-fix") || !strings.Contains(errs[0].Error(), "ddraw.dll") {
		t.Errorf("errs %v", errs)
	}
}

func TestFixGameFilesDupComponentRef(t *testing.T) {
	fix := strings.Replace(gfFix, `components = [{name="cnc", version="1"}]`,
		`components = [{name="cnc", version="1"}, {name="cnc", version="1"}]`, 1)
	idx, errs := loadWithFix(t, gfComponent(`game_files = [{from="a", to="a"}]`), fix)
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); ok {
		t.Error("fix must be dropped")
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "gf-fix") || !strings.Contains(errs[0].Error(), "twice") {
		t.Errorf("errs %v", errs)
	}
}

func TestFixGameFilesTwoComponentsOK(t *testing.T) {
	comps := gfComponent(`game_files = [{from="a", to="a.dll"}]`) +
		strings.Replace(gfComponent(`game_files = [{from="b", to="b.dll"}]`), `name = "cnc"`, `name = "other"`, 1)
	fix := strings.Replace(gfFix, `components = [{name="cnc", version="1"}]`,
		`components = [{name="cnc", version="1"}, {name="other", version="1"}]`, 1)
	idx, errs := loadWithFix(t, comps, fix)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if _, ok := idx.Fixes.Lookup(fixes.Query{SteamAppID: 77}); !ok {
		t.Error("fix missing")
	}
}

func TestEnsureNoticeForTooNewFixes(t *testing.T) {
	old := fixes.ClientVersion
	t.Cleanup(func() { fixes.ClientVersion = old })
	fixes.ClientVersion = "0.6.0"
	pub, priv := keys(t)
	e := newEnv(t, priv, pub)
	ctx := context.Background()
	if _, _, err := e.u.Ensure(ctx, false); err != nil {
		t.Fatal(err)
	}
	gated := filepath.Join(e.u.Layout.IndexDir(), "fixes", "gated")
	if err := os.MkdirAll(gated, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "id = \"newer\"\nmin_windoof = \"0.7.0\"\n[match]\nexe = \"n.exe\"\n"
	if err := os.WriteFile(filepath.Join(gated, "newer.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	_, warn, err := e.u.Ensure(ctx, false)
	if err != nil || !strings.Contains(warn, "need a newer windoof: newer") || strings.Contains(warn, "entries skipped") {
		t.Fatal(warn, err)
	}
}
