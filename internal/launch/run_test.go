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

package launch_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/deps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

const runtimeCaps = `wow64_new = true
backends = ["wined3d", "dxvk", "dxmt", "vulkan"]
`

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

func mustWrite(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRuntime creates a fake path: runtime with all backends and returns its spec.
func newRuntime(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	mustWrite(t, filepath.Join(dir, "windoof-runtime.toml"), runtimeCaps)
	return "path:" + dir
}

type fixture struct {
	t    *testing.T
	d    launch.Deps
	spec string
	log  string
	out  *bytes.Buffer
	now  time.Time
	game string // absolute path of a loose exe
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, out: &bytes.Buffer{}, now: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	serve := func(name string, content map[string]string) (string, string) {
		data := tarGz(t, content)
		files["/"+name] = data
		sum := sha256.Sum256(data)
		return srv.URL + "/" + name, hex.EncodeToString(sum[:])
	}
	idx := &index.Index{}
	url, sha := serve("dxvk.tar.gz", map[string]string{"dxvk/x64/d3d9.dll": "dxvk-d3d9", "dxvk/x64/d3d11.dll": "dxvk-d3d11"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "dxvk", Version: "2.5", URL: url, SHA256: sha, Root: "dxvk", Source: "url", Default: true,
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll", "x64/d3d11.dll"}},
		Overrides:  []string{"d3d9", "d3d11"},
	})
	url, sha = serve("kk.tar.gz", map[string]string{"kk/icd.json": "{}"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "kosmickrisp", Version: "1.0", URL: url, SHA256: sha, Root: "kk", Source: "url", Default: true,
		Env: map[string]string{
			"CX_LIBVULKAN":               "{dir}/lib/libvulkan.1.dylib",
			"CX_ACTIVE_GRAPHICS_BACKEND": "wined3d",
			"VK_DRIVER_FILES":            "{dir}/share/vulkan/icd.d/kosmickrisp_icd.json",
		},
	})
	url, sha = serve("dxmt.tar.gz", map[string]string{"dxmt/x64/d3d11.dll": "dxmt-d3d11", "dxmt/lib/winemetal.so": "so"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "dxmt", Version: "0.6", URL: url, SHA256: sha, Root: "dxmt", Source: "url", Default: true,
		PrefixDLLs:   map[string][]string{"x86_64": {"x64/d3d11.dll"}},
		RuntimeFiles: []index.FileMap{{From: "lib/winemetal.so", To: "lib/wine/winemetal.so"}},
		Overrides:    []string{"d3d11", "dxgi"},
	})

	layout := paths.Layout{Root: filepath.Join(t.TempDir(), "Application Support")}
	f.spec = newRuntime(t)
	f.log = filepath.Join(t.TempDir(), "wine.log")
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	g := config.Global{DefaultRuntime: f.spec}
	fetcher := download.Fetcher{Client: srv.Client(), CacheDir: layout.Cache()}
	f.d = launch.Deps{
		Layout: layout, Global: g, Index: idx,
		Runtimes: wdruntime.Store{
			Sources: []wdruntime.Source{wdruntime.IndexSource{Index: idx, Layout: layout, Fetcher: fetcher}, wdruntime.PathSource{}},
			Layout:  layout, Global: g, Index: idx,
		},
		Components:   component.Store{Layout: layout, Index: idx, Fetcher: fetcher},
		Prefixes:     prefix.Manager{Layout: layout, Version: "test"},
		DepInstaller: deps.Installer{Index: idx, Fetcher: fetcher},
		Apps:         apps.Registry{Path: layout.Apps()},
		Out:          f.out,
		Now: func() time.Time {
			f.now = f.now.Add(time.Second)
			return f.now
		},
	}
	f.game = filepath.Join(t.TempDir(), "Game", "game.exe")
	mustWrite(t, f.game, "MZ not a real PE")
	return f
}

func (f *fixture) run(r launch.Request) (int, error) {
	if r.Stdout == nil {
		r.Stdout = io.Discard
	}
	if r.Stderr == nil {
		r.Stderr = io.Discard
	}
	return launch.Run(context.Background(), f.d, r)
}

func (f *fixture) mustRun(r launch.Request) {
	f.t.Helper()
	code, err := f.run(r)
	if err != nil || code != 0 {
		f.t.Fatalf("run: code %d, err %v", code, err)
	}
}

func (f *fixture) calls() []testutil.WineCall { return testutil.ReadWineLog(f.t, f.log) }

func (f *fixture) last() testutil.WineCall {
	c := f.calls()
	return c[len(c)-1]
}

func (f *fixture) prefixName() string { return prefix.AutoName(filepath.Dir(f.game)) }

func TestRunLooseExeCreatesPrefix(t *testing.T) {
	f := newFixture(t)
	f.mustRun(launch.Request{Target: f.game})
	calls := f.calls()
	if calls[0].Argv[0] != "wineboot" {
		t.Errorf("first call: %v", calls[0].Argv)
	}
	if got := f.last().Argv; !slices.Equal(got, []string{f.game}) {
		t.Errorf("last call: %v", got)
	}
	st, err := f.d.Prefixes.Load(f.prefixName())
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "auto" || st.LastExe != f.game || st.LastUsed.IsZero() || !st.WoW64New {
		t.Errorf("state %+v", st)
	}
	if st.Components["dxvk"] != "2.5" || st.Components["dxmt"] != "0.6" || st.Components["kosmickrisp"] != "1.0" {
		t.Errorf("pinned %v", st.Components)
	}
	out := f.out.String()
	for _, want := range []string{f.prefixName(), "wined3d", f.spec, ui.MsgRunFixes(0)} {
		if !strings.Contains(out, want) {
			t.Errorf("status output lacks %q:\n%s", want, out)
		}
	}
}

func TestRunPassesExitCode(t *testing.T) {
	f := newFixture(t)
	f.mustRun(launch.Request{Target: f.game})
	t.Setenv("FAKEWINE_EXIT", "3")
	code, err := f.run(launch.Request{Target: f.game})
	if err != nil || code != 3 {
		t.Fatalf("code %d, err %v", code, err)
	}
}

func TestRunPathWithSpaces(t *testing.T) {
	f := newFixture(t)
	exe := filepath.Join(t.TempDir(), "Spiele", "Mein Spiel", "Spiel.exe")
	mustWrite(t, exe, "MZ")
	f.mustRun(launch.Request{Target: exe, Args: []string{"-a b"}})
	c := f.last()
	if !slices.Equal(c.Argv, []string{exe, "-a b"}) {
		t.Errorf("argv %q", c.Argv)
	}
	got, _ := filepath.EvalSymlinks(c.Cwd)
	want, _ := filepath.EvalSymlinks(filepath.Dir(exe))
	if got != want {
		t.Errorf("cwd %q, want %q", c.Cwd, filepath.Dir(exe))
	}
	if err := prefix.ValidName(prefix.AutoName(filepath.Dir(exe))); err != nil {
		t.Error(err)
	}
}

func TestRunAppliesFixAndOverride(t *testing.T) {
	f := newFixture(t)
	fixDir := filepath.Join(t.TempDir(), "fixes")
	mustWrite(t, filepath.Join(fixDir, "game.toml"), "revision = 1\n[match]\nexe = \"game.exe\"\n[settings]\ngfx = \"dxvk\"\n")
	db, errs := fixes.Load(fixDir, filepath.Join(t.TempDir(), "local"))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.d.Index.Fixes = db

	// The fix alone picks dxvk.
	f.mustRun(launch.Request{Target: f.game})
	if o := f.last().Env["WINEDLLOVERRIDES"]; !strings.Contains(o, "d3d9=n,b") {
		t.Errorf("fix only: WINEDLLOVERRIDES=%q", o)
	}
	if !strings.Contains(f.out.String(), ui.MsgRunFixes(1)) {
		t.Errorf("status output: %s", f.out.String())
	}

	// windoof.toml beats the fix.
	mustWrite(t, filepath.Join(filepath.Dir(f.game), "windoof.toml"), "gfx = \"wined3d\"\n")
	f.mustRun(launch.Request{Target: f.game})
	if o := f.last().Env["WINEDLLOVERRIDES"]; strings.Contains(o, "d3d9") {
		t.Errorf("override: WINEDLLOVERRIDES=%q", o)
	}

	// The CLI beats windoof.toml.
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	c := f.last()
	if o := c.Env["WINEDLLOVERRIDES"]; !strings.Contains(o, "d3d9=n,b") {
		t.Errorf("cli: WINEDLLOVERRIDES=%q", o)
	}
	kk := f.d.Layout.Component("kosmickrisp", "1.0")
	if v := c.Env["VK_DRIVER_FILES"]; v != filepath.Join(kk, "share/vulkan/icd.d/kosmickrisp_icd.json") {
		t.Errorf("VK_DRIVER_FILES=%q", v)
	}
	st, _ := f.d.Prefixes.Load(f.prefixName())
	if st.AppliedFixes["game"] != 1 {
		t.Errorf("applied fixes %v", st.AppliedFixes)
	}
}

func TestRunFixUpdatePending(t *testing.T) {
	f := newFixture(t)
	fixDir := filepath.Join(t.TempDir(), "fixes")
	write := func(rev string) {
		mustWrite(t, filepath.Join(fixDir, "game.toml"), "revision = "+rev+"\n[match]\nexe = \"game.exe\"\n[settings]\nwindows_version = \"win7\"\n")
		db, errs := fixes.Load(fixDir, filepath.Join(t.TempDir(), "local"))
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		f.d.Index.Fixes = db
	}
	write("1")
	f.mustRun(launch.Request{Target: f.game})
	var sawWin7 bool
	for _, c := range f.calls() {
		if slices.Equal(c.Argv, []string{"winecfg", "-v", "win7"}) {
			sawWin7 = true
		}
	}
	if !sawWin7 {
		t.Errorf("windows version not applied: %v", f.calls())
	}
	if strings.Contains(f.out.String(), ui.MsgFixUpdateAvailable(f.prefixName())) {
		t.Error("update reported too early")
	}
	write("2")
	f.mustRun(launch.Request{Target: f.game})
	if !strings.Contains(f.out.String(), ui.MsgFixUpdateAvailable(f.prefixName())) {
		t.Errorf("no update note:\n%s", f.out.String())
	}
}

func TestRunFrozenRuntime(t *testing.T) {
	f := newFixture(t)
	f.mustRun(launch.Request{Target: f.game, RuntimeSpec: f.spec})
	_, err := f.run(launch.Request{Target: f.game, RuntimeSpec: newRuntime(t)})
	if !errors.Is(err, ui.ErrRuntimeFrozen) {
		t.Fatalf("err %v", err)
	}
	// The same runtime is fine.
	f.mustRun(launch.Request{Target: f.game, RuntimeSpec: f.spec})
}

func TestRunSwitchBackendRecopiesDLLs(t *testing.T) {
	f := newFixture(t)
	dll := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "system32", "d3d11.dll")
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXMT})
	if b, _ := os.ReadFile(dll); string(b) != "dxmt-d3d11" {
		t.Fatalf("after dxmt: %q", b)
	}
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	if b, _ := os.ReadFile(dll); string(b) != "dxvk-d3d11" {
		t.Fatalf("after dxvk: %q", b)
	}
}

func TestRunByAppName(t *testing.T) {
	f := newFixture(t)
	rt, err := f.d.Runtimes.Ensure(context.Background(), f.spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Prefixes.Create(context.Background(), "w3", "app", rt, nil); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(f.d.Layout.Prefix("w3"), "drive_c", "Games", "W3", "w3.exe")
	mustWrite(t, exe, "MZ")
	if err := f.d.Apps.Put(apps.App{Name: "w3", Prefix: "w3", WinPath: `C:\Games\W3\w3.exe`}); err != nil {
		t.Fatal(err)
	}
	// An override in the prefix folder applies to apps.
	mustWrite(t, filepath.Join(f.d.Layout.Prefix("w3"), "windoof.toml"), "gfx = \"dxvk\"\n")
	f.mustRun(launch.Request{Target: "w3"})
	c := f.last()
	if len(c.Argv) != 1 || !strings.HasSuffix(c.Argv[0], "drive_c/Games/W3/w3.exe") {
		t.Errorf("argv %v", c.Argv)
	}
	if !strings.Contains(c.Env["WINEDLLOVERRIDES"], "d3d9=n,b") {
		t.Errorf("override not applied: %v", c.Env)
	}
}

func TestRunMSIAndBatch(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Dir(f.game)
	msi := filepath.Join(dir, "Setup.MSI")
	bat := filepath.Join(dir, "start.bat")
	mustWrite(t, msi, "x")
	mustWrite(t, bat, "x")
	f.mustRun(launch.Request{Target: msi})
	if got, want := f.last().Argv, []string{"msiexec", "/i", wine.ZPath(msi)}; !slices.Equal(got, want) {
		t.Errorf("msi argv %v, want %v", got, want)
	}
	f.mustRun(launch.Request{Target: bat, Args: []string{"x"}})
	if got, want := f.last().Argv, []string{"cmd", "/c", wine.ZPath(bat), "x"}; !slices.Equal(got, want) {
		t.Errorf("bat argv %v, want %v", got, want)
	}
}

func TestRunTargetNotFound(t *testing.T) {
	f := newFixture(t)
	for _, target := range []string{"nope", filepath.Join(t.TempDir(), "missing.exe")} {
		if _, err := f.run(launch.Request{Target: target}); !errors.Is(err, ui.ErrTargetNotFound) {
			t.Errorf("%q: err %v", target, err)
		}
	}
	if _, err := os.Stat(f.log); err == nil {
		t.Error("wine was called")
	}
}

func TestRunCustomPrefix(t *testing.T) {
	f := newFixture(t)
	f.mustRun(launch.Request{Target: f.game, PrefixName: "mine"})
	if st, err := f.d.Prefixes.Load("mine"); err != nil || st.Kind != "auto" {
		t.Errorf("state %+v %v", st, err)
	}
	if _, err := f.run(launch.Request{Target: f.game, PrefixName: "Not Valid"}); err == nil {
		t.Error("invalid prefix name accepted")
	}
}

func TestRunKeepsTenLogs(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 12; i++ {
		f.mustRun(launch.Request{Target: f.game})
	}
	logs, err := filepath.Glob(filepath.Join(f.d.Layout.Logs(f.prefixName()), "*.log"))
	if err != nil || len(logs) != 10 {
		t.Fatalf("logs %v %v", logs, err)
	}
}

func TestPrepareHoldsLock(t *testing.T) {
	f := newFixture(t)
	st, rt, release, err := launch.Prepare(context.Background(), f.d, "p", "", "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "app" || rt.ID != st.RuntimeID {
		t.Errorf("state %+v runtime %+v", st, rt)
	}
	locked := make(chan struct{})
	go func() {
		unlock, err := f.d.Prefixes.Lock("p")
		if err == nil {
			unlock()
		}
		close(locked)
	}()
	select {
	case <-locked:
		t.Fatal("lock not held")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	<-locked
}

func TestRunKeepsPinnedVersionAfterIndexUpdate(t *testing.T) {
	f := newFixture(t)
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	// The index now offers only dxvk 2.6, with other DLLs.
	var comps []index.ComponentManifest
	for _, c := range f.d.Index.Components {
		if c.Name == "dxvk" {
			c.Version, c.URL, c.SHA256 = "2.6", c.URL+"-gone", strings.Repeat("0", 64)
		}
		comps = append(comps, c)
	}
	f.d.Index.Components = comps
	dll := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "system32", "d3d9.dll")
	os.Remove(dll)
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	if b, _ := os.ReadFile(dll); string(b) != "dxvk-d3d9" {
		t.Errorf("d3d9.dll = %q", b)
	}
	st, _ := f.d.Prefixes.Load(f.prefixName())
	if st.Components["dxvk"] != "2.5" {
		t.Errorf("pinned %v", st.Components)
	}
}

// recordDeps is a DepInstaller that only records the verbs.
type recordDeps struct{ verbs []string }

func (r *recordDeps) Install(_ context.Context, verb string, st *prefix.State, _ wine.Env) error {
	if slices.Contains(st.Deps, verb) {
		return nil
	}
	r.verbs = append(r.verbs, verb)
	st.Deps = append(st.Deps, verb)
	return nil
}

func TestRunAppliesUserDepsAndWindowsVersion(t *testing.T) {
	f := newFixture(t)
	rec := &recordDeps{}
	f.d.DepInstaller = rec
	f.d.Global.Defaults.Deps = []string{"d3dx9"}
	mustWrite(t, filepath.Join(filepath.Dir(f.game), "windoof.toml"), "windows_version = \"win7\"\ndeps = [\"vcrun2022\"]\n")
	winecfg := func() (out []string) {
		for _, c := range f.calls() {
			if len(c.Argv) == 3 && c.Argv[0] == "winecfg" {
				out = append(out, c.Argv[2])
			}
		}
		return out
	}
	f.mustRun(launch.Request{Target: f.game})
	if got := winecfg(); !slices.Equal(got, []string{"win10", "win7"}) {
		t.Errorf("winecfg calls %v", got)
	}
	if !slices.Equal(rec.verbs, []string{"d3dx9", "vcrun2022"}) {
		t.Errorf("installed %v", rec.verbs)
	}
	st, _ := f.d.Prefixes.Load(f.prefixName())
	if st.WindowsVersion != "win7" || !slices.Equal(st.Deps, []string{"d3dx9", "vcrun2022"}) {
		t.Errorf("state %+v", st)
	}
	// Nothing happens again on the next run.
	f.mustRun(launch.Request{Target: f.game})
	if got := winecfg(); len(got) != 2 || len(rec.verbs) != 2 {
		t.Errorf("second run: winecfg %v, deps %v", got, rec.verbs)
	}
}

func TestRunRejectsUnknownGfxInWindoofToml(t *testing.T) {
	f := newFixture(t)
	mustWrite(t, filepath.Join(filepath.Dir(f.game), "windoof.toml"), "gfx = \"metal\"\n")
	if _, err := f.run(launch.Request{Target: f.game}); err == nil || !strings.Contains(err.Error(), "metal") {
		t.Fatalf("err %v", err)
	}
}

// serveRuntime serves a fake runtime archive (with executable bin/wine) and
// returns its index entry.
func serveRuntime(t *testing.T, id string) index.RuntimeManifest {
	t.Helper()
	src := t.TempDir()
	testutil.FakeRuntime(t, src)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, name := range []string{"bin/wine", "bin/wineserver"} {
		body, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write(body)
	}
	tw.Close()
	gw.Close()
	data := buf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	return index.RuntimeManifest{
		ID: id, URL: srv.URL + "/rt.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		WineBin: "bin/wine", WineserverBin: "bin/wineserver", Arch: "x86_64",
	}
}

func TestRunReinstallsMissingRuntime(t *testing.T) {
	f := newFixture(t)
	f.d.Index.Runtimes = append(f.d.Index.Runtimes, serveRuntime(t, "idx-rt"))
	f.mustRun(launch.Request{Target: f.game, RuntimeSpec: "idx-rt"})
	if err := os.RemoveAll(f.d.Layout.Runtime("idx-rt")); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game})
	if _, err := f.d.Runtimes.Load("idx-rt"); err != nil {
		t.Errorf("runtime not installed again: %v", err)
	}
	if st, _ := f.d.Prefixes.Load(f.prefixName()); st.RuntimeID != "idx-rt" {
		t.Errorf("runtime of the prefix changed: %q", st.RuntimeID)
	}
}

func TestRunFailingWinebootNamesLog(t *testing.T) {
	f := newFixture(t)
	t.Setenv("FAKEWINE_EXIT", "1")
	t.Setenv("FAKEWINE_STDERR", "fake wineboot trouble")
	_, err := f.run(launch.Request{Target: f.game})
	if err == nil {
		t.Fatal("no error")
	}
	logs, _ := filepath.Glob(filepath.Join(f.d.Layout.Logs(f.prefixName()), "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs %v", logs)
	}
	if !errors.Is(err, ui.ErrStep) || !strings.Contains(err.Error(), logs[0]) {
		t.Errorf("error does not name the log %s: %v", logs[0], err)
	}
	if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), "fake wineboot trouble") {
		t.Errorf("log content %q", b)
	}
}

func TestRunMarksPrefixRunning(t *testing.T) {
	f := newFixture(t)
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv("FAKEWINE_ON_RUN", "touch '"+started+"'; sleep 1")
	done := make(chan error, 1)
	go func() {
		_, err := f.run(launch.Request{Target: f.game})
		done <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("program did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := f.d.Prefixes.LockIdle(f.prefixName()); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Errorf("while running: err %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	unlock, err := f.d.Prefixes.LockIdle(f.prefixName())
	if err != nil {
		t.Fatalf("after the end: %v", err)
	}
	unlock()
}

func TestRunKosmicKrispEnvPerBackend(t *testing.T) {
	keys := []string{"CX_LIBVULKAN", "CX_ACTIVE_GRAPHICS_BACKEND", "VK_DRIVER_FILES"}
	for _, tc := range []struct {
		gfx  config.Backend
		want bool
	}{
		{config.DXVK, true}, {config.Vulkan, true}, {config.DXMT, false}, {config.WineD3D, false},
	} {
		t.Run(string(tc.gfx), func(t *testing.T) {
			f := newFixture(t)
			f.mustRun(launch.Request{Target: f.game, Gfx: tc.gfx})
			env := f.last().Env
			kk := f.d.Layout.Component("kosmickrisp", "1.0")
			if !strings.Contains(kk, " ") {
				t.Fatalf("component dir has no space: %q", kk)
			}
			if tc.want {
				want := map[string]string{
					"CX_LIBVULKAN":               kk + "/lib/libvulkan.1.dylib",
					"CX_ACTIVE_GRAPHICS_BACKEND": "wined3d",
					"VK_DRIVER_FILES":            kk + "/share/vulkan/icd.d/kosmickrisp_icd.json",
				}
				for k, v := range want {
					if env[k] != v {
						t.Errorf("%s=%q, want %q", k, env[k], v)
					}
				}
				return
			}
			for _, k := range keys {
				if v, ok := env[k]; ok {
					t.Errorf("%s=%q must not be set", k, v)
				}
			}
		})
	}
}

// A DXVK run puts DXVK's DLLs into system32. A later run with another
// backend must not keep using them: they are replaced by the runtime's own
// builtin DLL, or removed when the runtime has none.
func TestRunOtherBackendRestoresBuiltinDLLs(t *testing.T) {
	f := newFixture(t)
	rtDir := strings.TrimPrefix(f.spec, "path:")
	mustWrite(t, filepath.Join(rtDir, "lib", "wine", "x86_64-windows", "d3d9.dll"), "wine-d3d9")
	sys32 := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "system32")
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "dxvk-d3d9" {
		t.Fatalf("after dxvk: %q", b)
	}
	f.mustRun(launch.Request{Target: f.game, Gfx: config.WineD3D})
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "wine-d3d9" {
		t.Errorf("d3d9.dll after wined3d: %q, want the runtime's builtin", b)
	}
	// The runtime has no d3d11.dll, so DXVK's copy is removed.
	if _, err := os.Stat(filepath.Join(sys32, "d3d11.dll")); !os.IsNotExist(err) {
		t.Errorf("d3d11.dll after wined3d: %v, want removed", err)
	}
	// Running DXVK again puts DXVK's DLLs back.
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "dxvk-d3d9" {
		t.Errorf("after dxvk again: %q", b)
	}
}

// A DLL that is not byte-for-byte the component's file (for example one the
// user put there) is never touched.
func TestRunOtherBackendKeepsForeignDLLs(t *testing.T) {
	f := newFixture(t)
	sys32 := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "system32")
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	mustWrite(t, filepath.Join(sys32, "d3d9.dll"), "my-own-d3d9")
	f.mustRun(launch.Request{Target: f.game, Gfx: config.WineD3D})
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "my-own-d3d9" {
		t.Errorf("foreign d3d9.dll changed: %q", b)
	}
}

// The 32-bit folder (syswow64) is restored the same way.
func TestRunOtherBackendRestoresSyswow64(t *testing.T) {
	f := newFixture(t)
	for i, c := range f.d.Index.Components {
		if c.Name == "dxvk" {
			f.d.Index.Components[i].PrefixDLLs["i386"] = []string{"x32/d3d9.dll"}
		}
	}
	// The served dxvk archive has no x32 file, so give the installed copy one.
	f.mustRun(launch.Request{Target: f.game, Gfx: config.WineD3D})
	dxvkDir := f.d.Layout.Component("dxvk", "2.5")
	if _, err := f.d.Components.Ensure(context.Background(), "dxvk", "2.5"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dxvkDir, "x32", "d3d9.dll"), "dxvk32-d3d9")
	wow := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "syswow64")
	mustWrite(t, filepath.Join(wow, "d3d9.dll"), "dxvk32-d3d9")
	rtDir := strings.TrimPrefix(f.spec, "path:")
	mustWrite(t, filepath.Join(rtDir, "lib", "wine", "i386-windows", "d3d9.dll"), "wine32-d3d9")
	st, err := f.d.Prefixes.Load(f.prefixName())
	if err != nil {
		t.Fatal(err)
	}
	st.Components["dxvk"] = "2.5"
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, Gfx: config.WineD3D})
	if b, _ := os.ReadFile(filepath.Join(wow, "d3d9.dll")); string(b) != "wine32-d3d9" {
		t.Errorf("syswow64 d3d9.dll: %q, want the runtime's builtin", b)
	}
}

// After an upgrade the pin is newer than the DLLs in the prefix; the older
// installed version's DLLs are restored too.
func TestRunOtherBackendRestoresOlderVersionDLLs(t *testing.T) {
	f := newFixture(t)
	sys32 := filepath.Join(f.d.Layout.Prefix(f.prefixName()), "drive_c", "windows", "system32")
	f.mustRun(launch.Request{Target: f.game, Gfx: config.DXVK})
	st, err := f.d.Prefixes.Load(f.prefixName())
	if err != nil {
		t.Fatal(err)
	}
	st.Components["dxvk"] = "9.9" // as if upgraded to a version that is not installed here
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, Gfx: config.WineD3D})
	if _, err := os.Stat(filepath.Join(sys32, "d3d9.dll")); !os.IsNotExist(err) {
		t.Errorf("old dxvk d3d9.dll still there: %v", err)
	}
}

func steamProfile(filters map[string]index.ProfileFilter) index.ProfileManifest {
	return index.ProfileManifest{Name: "steam", Components: []string{"dxmt", "dxvk", "kosmickrisp"}, Filters: filters}
}

// newSteamPrefix creates the prefix "steam" of kind steam. With pin set, the
// profile p is pinned in its state.
func (f *fixture) newSteamPrefix(p index.ProfileManifest, pin bool) {
	f.t.Helper()
	// Like the real index: DXMT has no overrides of its own.
	for i := range f.d.Index.Components {
		if f.d.Index.Components[i].Name == "dxmt" {
			f.d.Index.Components[i].Overrides = nil
		}
	}
	f.d.Index.Profiles = []index.ProfileManifest{p}
	rt, err := f.d.Runtimes.Ensure(context.Background(), f.spec)
	if err != nil {
		f.t.Fatal(err)
	}
	st, err := f.d.Prefixes.Create(context.Background(), "steam", "steam", rt, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if pin {
		st.PinProfile(p)
		if err := f.d.Prefixes.Save(st); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) sys32(name string) string {
	return filepath.Join(f.d.Layout.Prefix(name), "drive_c", "windows", "system32")
}

func readFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

func TestRunSteamProfile(t *testing.T) {
	f := newFixture(t)
	f.newSteamPrefix(steamProfile(map[string]index.ProfileFilter{
		"dxvk": {PrefixDLLs: []string{"d3d9.dll"}, Overrides: []string{"d3d9"}},
	}), true)
	// --gfx does not change the profile of the steam prefix.
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam", Gfx: config.WineD3D})

	sys32 := f.sys32("steam")
	if got := readFile(filepath.Join(sys32, "d3d9.dll")); got != "dxvk-d3d9" {
		t.Errorf("d3d9.dll: %q", got)
	}
	// d3d11.dll is DXMT's, never DXVK's.
	if got := readFile(filepath.Join(sys32, "d3d11.dll")); got != "dxmt-d3d11" {
		t.Errorf("d3d11.dll: %q", got)
	}
	c := f.last()
	o := c.Env["WINEDLLOVERRIDES"]
	if !strings.Contains(o, "d3d9=n,b") || strings.Contains(o, "d3d11") {
		t.Errorf("WINEDLLOVERRIDES=%q", o)
	}
	if !strings.HasSuffix(c.Env["CX_LIBVULKAN"], "/lib/libvulkan.1.dylib") || c.Env["CX_ACTIVE_GRAPHICS_BACKEND"] != "wined3d" || c.Env["VK_DRIVER_FILES"] == "" {
		t.Errorf("kosmickrisp env missing: %v", c.Env)
	}
	// The DXMT overlay was built.
	if m, _ := filepath.Glob(filepath.Join(f.d.Layout.Overlays(), "*", "lib", "wine", "winemetal.so")); len(m) != 1 {
		t.Errorf("overlay: %v", m)
	}
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if st.Components["dxmt"] != "0.6" || st.Components["dxvk"] != "2.5" || st.Components["kosmickrisp"] != "1.0" {
		t.Errorf("components %v", st.Components)
	}
	if !strings.Contains(f.out.String(), "Backend:  profile steam") {
		t.Errorf("output %q", f.out.String())
	}
}

// The pinned filters stay when the index changes or drops the profile.
func TestRunSteamProfileFrozen(t *testing.T) {
	f := newFixture(t)
	f.newSteamPrefix(steamProfile(map[string]index.ProfileFilter{
		"dxvk": {PrefixDLLs: []string{"d3d9.dll"}, Overrides: []string{"d3d9"}},
	}), true)
	f.d.Index.Profiles = []index.ProfileManifest{steamProfile(nil)} // all of dxvk
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if got := readFile(filepath.Join(f.sys32("steam"), "d3d11.dll")); got != "dxmt-d3d11" {
		t.Errorf("index change: d3d11.dll %q", got)
	}
	f.d.Index.Profiles = nil
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if o := f.last().Env["WINEDLLOVERRIDES"]; !strings.Contains(o, "d3d9=n,b") || strings.Contains(o, "d3d11") {
		t.Errorf("no profile in index: WINEDLLOVERRIDES=%q", o)
	}
}

// A steam prefix without a pinned profile pins the index profile "steam" on
// the first run.
func TestRunSteamPinsProfile(t *testing.T) {
	f := newFixture(t)
	f.newSteamPrefix(steamProfile(map[string]index.ProfileFilter{
		"dxvk": {PrefixDLLs: []string{"d3d9.dll"}, Overrides: []string{"d3d9"}},
	}), false)
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if st.Profile != "steam" || len(st.ProfileFilters) != 3 || !slices.Equal(st.ProfileFilters["dxvk"].Overrides, []string{"d3d9"}) {
		t.Errorf("state %+v", st)
	}
	if !slices.Equal(st.ProfileComponents, []string{"dxmt", "dxvk", "kosmickrisp"}) {
		t.Errorf("components %v", st.ProfileComponents)
	}
	if st.ProfileFilters["dxmt"].PrefixDLLs != nil {
		t.Errorf("dxmt filter %+v", st.ProfileFilters["dxmt"])
	}
}

func TestRunSteamUnknownProfile(t *testing.T) {
	f := newFixture(t)
	f.newSteamPrefix(steamProfile(nil), false)
	f.d.Index.Profiles = nil
	if _, err := f.run(launch.Request{Target: f.game, PrefixName: "steam"}); err == nil {
		t.Fatal("expected error")
	}
}

// Pinned components that are not in the profile are still undone.
func TestRunSteamRestoresNonMembers(t *testing.T) {
	f := newFixture(t)
	files := map[string]string{"x/x64/d3d12.dll": "extra-d3d12"}
	data := tarGz(t, files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	f.d.Index.Components = append(f.d.Index.Components, index.ComponentManifest{
		Name: "extra", Version: "1", URL: srv.URL + "/x.tar.gz", SHA256: hex.EncodeToString(sum[:]), Root: "x", Source: "url",
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d12.dll"}},
	})
	f.newSteamPrefix(steamProfile(nil), true)
	c, err := f.d.Components.Ensure(context.Background(), "extra", "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := component.InstallPrefixDLLs(f.d.Layout.Prefix("steam"), "", c, nil); err != nil {
		t.Fatal(err)
	}
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	st.Components["extra"] = "1"
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if _, err := os.Stat(filepath.Join(f.sys32("steam"), "d3d12.dll")); !os.IsNotExist(err) {
		t.Errorf("extra d3d12.dll still there: %v", err)
	}
	if got := readFile(filepath.Join(f.sys32("steam"), "d3d9.dll")); got != "dxvk-d3d9" {
		t.Errorf("member d3d9.dll: %q", got)
	}
}

// The components of a profile are set up in the pinned order, so a later
// component wins when two write the same DLL name.
func TestRunSteamProfileKeepsOrder(t *testing.T) {
	f := newFixture(t)
	// Sorted order (dxmt, dxvk) would give DXVK's d3d11.dll. The profile
	// lists dxvk first, so DXMT's d3d11.dll must win.
	p := index.ProfileManifest{Name: "steam", Components: []string{"kosmickrisp", "dxvk", "dxmt"}}
	f.newSteamPrefix(p, true)
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.ProfileComponents, p.Components) {
		t.Fatalf("pinned %v", st.ProfileComponents)
	}
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if got := readFile(filepath.Join(f.sys32("steam"), "d3d11.dll")); got != "dxmt-d3d11" {
		t.Errorf("d3d11.dll: %q", got)
	}
	// With the other order, DXVK's file wins.
	st.ProfileComponents = []string{"dxmt", "dxvk", "kosmickrisp"}
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if got := readFile(filepath.Join(f.sys32("steam"), "d3d11.dll")); got != "dxvk-d3d11" {
		t.Errorf("other order: d3d11.dll %q", got)
	}
}

func TestRunSteamKeepsWindowsVersion(t *testing.T) {
	f := newFixture(t)
	f.newSteamPrefix(steamProfile(nil), true)
	fixDir := filepath.Join(t.TempDir(), "fixes")
	mustWrite(t, filepath.Join(fixDir, "game.toml"), "revision = 1\n[match]\nexe = \"game.exe\"\n[settings]\nwindows_version = \"win7\"\n")
	db, errs := fixes.Load(fixDir, filepath.Join(t.TempDir(), "local"))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	f.d.Index.Fixes = db
	mustWrite(t, filepath.Join(filepath.Dir(f.game), "windoof.toml"), "windows_version = \"winxp\"\n")
	before, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	// Only the calls of the run count, not those of the prefix setup.
	if err := os.WriteFile(f.log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	for _, c := range f.calls() {
		if len(c.Argv) > 0 && c.Argv[0] == "winecfg" {
			t.Errorf("winecfg in the Steam prefix: %v", c.Argv)
		}
	}
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if st.WindowsVersion != before.WindowsVersion || st.AppliedFixes["game"] != 1 {
		t.Errorf("windows version %q (was %q), applied %v", st.WindowsVersion, before.WindowsVersion, st.AppliedFixes)
	}
	if n := strings.Count(f.out.String(), ui.MsgRunSteamWindowsVersion); n != 1 {
		t.Errorf("%d warnings in %q", n, f.out.String())
	}
}

// A profile member with prefix_from_runtime gets the runtime file copied
// into the prefix on every run, and undone when the member is not used.
func TestRunSteamProfileFromRuntime(t *testing.T) {
	f := newFixture(t)
	files := map[string]string{"steam-webhelper/x86_64-windows/winmm.dll": "proxy"}
	data := tarGz(t, files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	f.d.Index.Components = append(f.d.Index.Components, index.ComponentManifest{
		Name: "steam-webhelper", Version: "whfix-1", URL: srv.URL + "/wh.tar.xz", SHA256: hex.EncodeToString(sum[:]),
		Root: "steam-webhelper", Source: "url", Default: true,
		PrefixDLLs:        map[string][]string{"x86_64": {"x86_64-windows/winmm.dll"}},
		PrefixFromRuntime: []index.FileMap{{From: "lib/wine/x86_64-windows/winmm.dll", To: "x86_64/winmm_orig.dll"}},
	})
	rtDir := strings.TrimPrefix(f.spec, "path:")
	builtin := filepath.Join(rtDir, "lib", "wine", "x86_64-windows", "winmm.dll")
	mustWrite(t, builtin, "builtin-winmm")
	p := index.ProfileManifest{Name: "steam", Components: []string{"dxmt", "dxvk", "kosmickrisp", "steam-webhelper"},
		// A filter does not apply to prefix_from_runtime.
		Filters: map[string]index.ProfileFilter{"steam-webhelper": {PrefixDLLs: []string{"winmm.dll"}}}}
	f.newSteamPrefix(p, true)
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	sys32 := f.sys32("steam")
	if got := readFile(filepath.Join(sys32, "winmm.dll")); got != "proxy" {
		t.Errorf("winmm.dll: %q", got)
	}
	if got := readFile(filepath.Join(sys32, "winmm_orig.dll")); got != "builtin-winmm" {
		t.Errorf("winmm_orig.dll: %q", got)
	}
	// A new runtime file is copied on the next run.
	mustWrite(t, builtin, "builtin-winmm-2")
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if got := readFile(filepath.Join(sys32, "winmm_orig.dll")); got != "builtin-winmm-2" {
		t.Errorf("updated winmm_orig.dll: %q", got)
	}
	// Without the member, the copy is removed again.
	st, err := f.d.Prefixes.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	st.ProfileComponents = []string{"dxmt", "dxvk", "kosmickrisp"}
	delete(st.ProfileFilters, "steam-webhelper")
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	f.mustRun(launch.Request{Target: f.game, PrefixName: "steam"})
	if _, err := os.Stat(filepath.Join(sys32, "winmm_orig.dll")); !os.IsNotExist(err) {
		t.Errorf("winmm_orig.dll still there: %v", err)
	}
	if got := readFile(filepath.Join(sys32, "winmm.dll")); got != "builtin-winmm-2" {
		t.Errorf("winmm.dll after restore: %q", got)
	}
}
