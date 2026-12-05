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

package upgrade_test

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
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/upgrade"
)

func mustWrite(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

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

func newRuntime(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	mustWrite(t, filepath.Join(dir, "windoof-runtime.toml"), "wow64_new = true\nbackends = [\"wined3d\", \"dxvk\"]\n")
	return "path:" + dir
}

type fixture struct {
	t    *testing.T
	d    launch.Deps
	name string
	log  string
	exe  string
}

// newFixture makes a prefix "app" that pins dxvk 2.6 while the index default
// is dxvk 2.7. dxvk 2.6 is installed and system32/d3d9.dll holds its DLL.
func newFixture(t *testing.T, fixEntry string) *fixture {
	t.Helper()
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
	idx := &index.Index{}
	for _, v := range []string{"2.6", "2.7"} {
		data := tarGz(t, map[string]string{"dxvk/x64/d3d9.dll": "dxvk-" + v})
		files["/dxvk-"+v+".tar.gz"] = data
		sum := sha256.Sum256(data)
		idx.Components = append(idx.Components, index.ComponentManifest{
			Name: "dxvk", Version: v, URL: srv.URL + "/dxvk-" + v + ".tar.gz", SHA256: hex.EncodeToString(sum[:]),
			Root: "dxvk", Source: "url", Default: v == "2.7",
			PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll"}},
			Overrides:  []string{"d3d9"},
		})
	}
	fixDir := t.TempDir()
	if fixEntry != "" {
		mustWrite(t, filepath.Join(fixDir, "x.toml"), fixEntry)
	}
	db, errs := fixes.Load(fixDir, "")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	idx.Fixes = db

	layout := paths.Layout{Root: t.TempDir()}
	spec := newRuntime(t)
	g := config.Global{DefaultRuntime: spec}
	fetcher := download.Fetcher{Client: srv.Client(), CacheDir: layout.Cache()}
	f := &fixture{t: t, name: "app", log: filepath.Join(t.TempDir(), "wine.log")}
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	t.Setenv("FAKEWINE_ON_RUN", "")
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	f.d = launch.Deps{
		Layout: layout, Global: g, Index: idx,
		Runtimes: wdruntime.Store{
			Sources: []wdruntime.Source{wdruntime.IndexSource{Index: idx, Layout: layout, Fetcher: fetcher}, wdruntime.PathSource{}},
			Layout:  layout, Global: g, Index: idx,
		},
		Components: component.Store{Layout: layout, Index: idx, Fetcher: fetcher},
		Prefixes: prefix.Manager{Layout: layout, Version: "test", Now: func() time.Time {
			now = now.Add(time.Second)
			return now
		}},
		Apps: apps.Registry{Path: layout.Apps()},
	}
	ctx := context.Background()
	st, _, release, err := launch.Prepare(ctx, f.d, f.name, "", "app", nil)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := f.d.Components.Ensure(ctx, "dxvk", "2.6"); err != nil {
		t.Fatal(err)
	}
	f.exe = filepath.Join(t.TempDir(), "game.exe")
	mustWrite(t, f.exe, "MZ not a real PE")
	st.Components = map[string]string{"dxvk": "2.6"}
	st.LastExe = f.exe
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.dll(), "dxvk-2.6")
	return f
}

func (f *fixture) dll() string {
	return filepath.Join(f.d.Layout.Prefix(f.name), "drive_c", "windows", "system32", "d3d9.dll")
}

func (f *fixture) state() prefix.State {
	f.t.Helper()
	st, err := f.d.Prefixes.Load(f.name)
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

func (f *fixture) backups() []string {
	dirs, _ := filepath.Glob(filepath.Join(f.d.Layout.Prefix(f.name), ".windoof-backup", "*"))
	return dirs
}

func TestUpgradeComponentsBacksUpDLLs(t *testing.T) {
	f := newFixture(t, "")
	sum, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true})
	if err != nil {
		t.Fatal(err)
	}
	if sum == "" {
		t.Error("empty summary")
	}
	if got := f.state().Components["dxvk"]; got != "2.7" {
		t.Errorf("dxvk %q, want 2.7", got)
	}
	dirs := f.backups()
	if len(dirs) != 1 {
		t.Fatalf("backups %v", dirs)
	}
	b, err := os.ReadFile(filepath.Join(dirs[0], "drive_c", "windows", "system32", "d3d9.dll"))
	if err != nil || string(b) != "dxvk-2.6" {
		t.Errorf("backup of d3d9.dll: %q, %v", b, err)
	}
	if !fileExists(filepath.Join(dirs[0], "prefix.json")) {
		t.Error("prefix.json not in backup")
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestRollbackRestores(t *testing.T) {
	f := newFixture(t, "")
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.dll(), "dxvk-2.7") // what the next run would write
	if err := f.d.Prefixes.Rollback(f.name); err != nil {
		t.Fatal(err)
	}
	if got := f.state().Components["dxvk"]; got != "2.6" {
		t.Errorf("dxvk %q, want 2.6", got)
	}
	if b, _ := os.ReadFile(f.dll()); string(b) != "dxvk-2.6" {
		t.Errorf("d3d9.dll %q", b)
	}
	if len(f.backups()) != 0 {
		t.Errorf("backup not removed: %v", f.backups())
	}
}

func TestRollbackNoBackup(t *testing.T) {
	f := newFixture(t, "")
	if err := f.d.Prefixes.Rollback(f.name); !errors.Is(err, ui.ErrNoBackup) {
		t.Errorf("err %v, want ErrNoBackup", err)
	}
}

func (f *fixture) calls() []testutil.WineCall { return testutil.ReadWineLog(f.t, f.log) }

func TestUpgradeRuntimeRunsWinebootU(t *testing.T) {
	f := newFixture(t, "")
	other := newRuntime(t)
	before := len(f.calls())
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Runtime: other}); err != nil {
		t.Fatal(err)
	}
	st := f.state()
	if st.RuntimeID != other || !st.WoW64New {
		t.Errorf("state runtime %q wow64 %v", st.RuntimeID, st.WoW64New)
	}
	if st.Components["dxvk"] != "2.6" {
		t.Errorf("components changed: %v", st.Components)
	}
	calls := f.calls()[before:]
	if len(calls) < 2 || !slices.Equal(calls[0].Argv, []string{"-k"}) || !slices.Equal(calls[1].Argv, []string{"wineboot", "-u"}) {
		t.Errorf("calls %v", calls)
	}
	// wineserver -w ended by itself: nothing is stopped after wineboot.
	kills := 0
	for _, c := range calls {
		if slices.Equal(c.Argv, []string{"-k"}) {
			kills++
		}
	}
	if kills != 1 {
		t.Errorf("wineserver -k ran %d times, want 1 (before the backup)", kills)
	}
}

// wineboot -u also starts the autostart programs of the prefix (Steam adds
// itself to the Run key). They never end, so the upgrade must not wait for
// them forever: it waits a short time and then stops them.
func TestUpgradeRuntimeStopsAutostartPrograms(t *testing.T) {
	f := newFixture(t, "")
	other := newRuntime(t)
	upgrade.SetServerWait(t, 100*time.Millisecond)
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 3`)
	before := len(f.calls())
	start := time.Now()
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Runtime: other}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("upgrade did not stop waiting")
	}
	if st := f.state(); st.RuntimeID != other {
		t.Errorf("state runtime %q", st.RuntimeID)
	}
	var argv [][]string
	for _, c := range f.calls()[before:] {
		argv = append(argv, c.Argv)
	}
	want := [][]string{{"-k"}, {"wineboot", "-u"}, {"-w"}, {"-k"}}
	if len(argv) < len(want) || !slices.EqualFunc(argv[:len(want)], want, slices.Equal[[]string]) {
		t.Errorf("calls %v, want first %v", argv, want)
	}
}

const fixToml = `id = "x"
revision = 2

[match]
exe = "game.exe"

[[registry]]
key = 'HKEY_CURRENT_USER\Software\Game'
name = "Mode"
type = "REG_DWORD"
value = "1"
`

func TestUpgradeFixesReapplies(t *testing.T) {
	f := newFixture(t, fixToml)
	st := f.state()
	st.AppliedFixes = map[string]int{"x": 1}
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	before := len(f.calls())
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Fixes: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.state().AppliedFixes["x"]; got != 2 {
		t.Errorf("applied %d, want 2", got)
	}
	var regedit bool
	for _, c := range f.calls()[before:] {
		if len(c.Argv) > 0 && c.Argv[0] == "regedit" {
			regedit = true
		}
	}
	if !regedit {
		t.Error("regedit was not called")
	}
}

func TestUpgradeFixesWithoutLastExeIsNote(t *testing.T) {
	f := newFixture(t, fixToml)
	st := f.state()
	st.LastExe = ""
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	sum, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Fixes: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum, ui.MsgUpgradeFixesNoExe) {
		t.Errorf("summary %q lacks the note", sum)
	}
}

func TestUpgradeDefaultsToAll(t *testing.T) {
	f := newFixture(t, fixToml)
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{}); err != nil {
		t.Fatal(err)
	}
	st := f.state()
	if st.Components["dxvk"] != "2.7" || st.AppliedFixes["x"] != 2 {
		t.Errorf("state %+v", st)
	}
}

func TestUpgradeStopsWineBeforeBackup(t *testing.T) {
	f := newFixture(t, "")
	before := len(f.calls())
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true}); err != nil {
		t.Fatal(err)
	}
	calls := f.calls()[before:]
	if len(calls) == 0 || !slices.Equal(calls[0].Argv, []string{"-k"}) {
		t.Fatalf("first call should be wineserver -k, calls %v", calls)
	}
	if len(f.backups()) != 1 {
		t.Errorf("backups %v", f.backups())
	}
}

func TestUpgradeRuntimeWithMissingOldRuntime(t *testing.T) {
	f := newFixture(t, "")
	old := strings.TrimPrefix(f.state().RuntimeID, "path:")
	if err := os.RemoveAll(old); err != nil {
		t.Fatal(err)
	}
	other := newRuntime(t)
	before := len(f.calls())
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Runtime: other}); err != nil {
		t.Fatal(err)
	}
	if st := f.state(); st.RuntimeID != other {
		t.Errorf("runtime %q", st.RuntimeID)
	}
	if calls := f.calls()[before:]; len(calls) == 0 || !slices.Equal(calls[0].Argv, []string{"wineboot", "-u"}) {
		t.Errorf("calls %v", calls)
	}
}

func TestUpgradeRefusesWhileRunning(t *testing.T) {
	f := newFixture(t, "")
	done, err := f.d.Prefixes.MarkRunning(f.name)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	before := len(f.calls())
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{}); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("err %v", err)
	}
	if len(f.calls()) != before || len(f.backups()) != 0 {
		t.Error("upgrade touched the prefix")
	}
}

func TestUpgradeErrorAfterBackupHintsRollback(t *testing.T) {
	f := newFixture(t, "")
	other := newRuntime(t)
	t.Setenv("FAKEWINE_EXIT", "1") // wineserver -k is fine, wineboot -u fails
	_, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Runtime: other})
	if err == nil || !strings.Contains(err.Error(), "windoof upgrade "+f.name+" --rollback") {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), f.d.Layout.Logs(f.name)) {
		t.Errorf("error does not name the log: %v", err)
	}
}

// newSteamFixture makes a Steam prefix that pinned the profile "steam" with
// all DLLs of dxvk (no filter), while the index profile now only uses
// d3d9.dll. system32 holds dxvk's d3d9.dll and d3d11.dll.
func newSteamFixture(t *testing.T) *fixture {
	t.Helper()
	data := tarGz(t, map[string]string{"dxvk/x64/d3d9.dll": "dxvk-d3d9", "dxvk/x64/d3d11.dll": "dxvk-d3d11"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	db, errs := fixes.Load(t.TempDir(), "")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	idx := &index.Index{Fixes: db}
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "dxvk", Version: "3.2", URL: srv.URL + "/dxvk.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		Root: "dxvk", Source: "url", Default: true,
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll", "x64/d3d11.dll"}},
		Overrides:  []string{"d3d9", "d3d11"},
	})
	idx.Profiles = []index.ProfileManifest{{
		Name: "steam", Components: []string{"dxvk"},
		Filters: map[string]index.ProfileFilter{"dxvk": {PrefixDLLs: []string{"d3d9.dll"}, Overrides: []string{"d3d9"}}},
	}}
	layout := paths.Layout{Root: t.TempDir()}
	spec := newRuntime(t)
	g := config.Global{DefaultRuntime: spec}
	fetcher := download.Fetcher{Client: srv.Client(), CacheDir: layout.Cache()}
	f := &fixture{t: t, name: "steam", log: filepath.Join(t.TempDir(), "wine.log")}
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	t.Setenv("FAKEWINE_ON_RUN", "")
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	f.d = launch.Deps{
		Layout: layout, Global: g, Index: idx,
		Runtimes: wdruntime.Store{
			Sources: []wdruntime.Source{wdruntime.PathSource{}},
			Layout:  layout, Global: g, Index: idx,
		},
		Components: component.Store{Layout: layout, Index: idx, Fetcher: fetcher},
		Prefixes: prefix.Manager{Layout: layout, Version: "test", Now: func() time.Time {
			now = now.Add(time.Second)
			return now
		}},
		Apps: apps.Registry{Path: layout.Apps()},
	}
	ctx := context.Background()
	st, _, release, err := launch.PrepareCreate(ctx, f.d, f.name, "", prefix.KindSteam, nil)
	if err != nil {
		t.Fatal(err)
	}
	release()
	c, err := f.d.Components.Ensure(ctx, "dxvk", "3.2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := component.InstallPrefixDLLs(f.d.Layout.Prefix(f.name), "", c, nil); err != nil {
		t.Fatal(err)
	}
	st.Components = map[string]string{"dxvk": "3.2"}
	st.PinProfile(index.ProfileManifest{Name: "steam", Components: []string{"dxvk"}})
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	// Wine's own d3d11.dll in the runtime.
	mustWrite(t, filepath.Join(strings.TrimPrefix(spec, "path:"), "lib", "wine", "x86_64-windows", "d3d11.dll"), "builtin-d3d11")
	return f
}

func (f *fixture) sys32(name string) string {
	b, err := os.ReadFile(filepath.Join(f.d.Layout.Prefix(f.name), "drive_c", "windows", "system32", name))
	if err != nil {
		return "missing"
	}
	return string(b)
}

func TestUpgradeSteamRepinsProfile(t *testing.T) {
	f := newSteamFixture(t)
	sum, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true})
	if err != nil {
		t.Fatal(err)
	}
	st := f.state()
	if got := st.ProfileFilters["dxvk"]; !slices.Equal(got.PrefixDLLs, []string{"d3d9.dll"}) || !slices.Equal(got.Overrides, []string{"d3d9"}) {
		t.Errorf("filter %+v", got)
	}
	if st.Profile != "steam" || !slices.Equal(st.ProfileComponents, []string{"dxvk"}) {
		t.Errorf("profile %q %v", st.Profile, st.ProfileComponents)
	}
	if !strings.Contains(sum, ui.MsgUpgradeProfile("steam")) {
		t.Errorf("summary %q", sum)
	}
	// The dropped DLL is Wine's own again; the kept one stays.
	if got := f.sys32("d3d11.dll"); got != "builtin-d3d11" {
		t.Errorf("d3d11.dll %q", got)
	}
	if got := f.sys32("d3d9.dll"); got != "dxvk-d3d9" {
		t.Errorf("d3d9.dll %q", got)
	}

	if err := f.d.Prefixes.Rollback(f.name); err != nil {
		t.Fatal(err)
	}
	if got := f.state().ProfileFilters["dxvk"]; got.PrefixDLLs != nil || got.Overrides != nil {
		t.Errorf("filter after rollback %+v", got)
	}
	if got := f.sys32("d3d11.dll"); got != "dxvk-d3d11" {
		t.Errorf("d3d11.dll after rollback %q", got)
	}
}

func TestUpgradeSteamKeepsForeignDLL(t *testing.T) {
	f := newSteamFixture(t)
	// Not dxvk's file: it is left alone.
	mustWrite(t, filepath.Join(f.d.Layout.Prefix(f.name), "drive_c", "windows", "system32", "d3d11.dll"), "other-d3d11")
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.sys32("d3d11.dll"); got != "other-d3d11" {
		t.Errorf("d3d11.dll %q", got)
	}
}

func TestUpgradeSteamProfileGoneKeepsPin(t *testing.T) {
	f := newSteamFixture(t)
	f.d.Index.Profiles = nil
	if _, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true}); err != nil {
		t.Fatal(err)
	}
	if got := f.state().ProfileFilters["dxvk"]; got.PrefixDLLs != nil {
		t.Errorf("filter %+v", got)
	}
	if got := f.sys32("d3d11.dll"); got != "dxvk-d3d11" {
		t.Errorf("d3d11.dll %q", got)
	}
}

func TestUpgradeSteamNoIndexKeepsPin(t *testing.T) {
	f := newSteamFixture(t)
	f.d.Index = nil
	sum, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Components: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sum, ui.MsgUpgradeProfileGone("steam")) || !strings.Contains(sum, ui.MsgUpgradeProfileNoIndex("steam")) {
		t.Errorf("summary %q", sum)
	}
	if got := f.state().ProfileFilters["dxvk"]; got.PrefixDLLs != nil {
		t.Errorf("filter %+v", got)
	}
}

func TestUpgradeSteamFixes(t *testing.T) {
	f := newSteamFixture(t)
	// --fixes alone is refused: sync applies the Steam fixes.
	_, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{Fixes: true})
	if !errors.Is(err, ui.ErrUpgradeSteamFixes) {
		t.Fatalf("err %v", err)
	}
	if len(f.backups()) != 0 {
		t.Errorf("backup written: %v", f.backups())
	}
	// The default upgrade skips the fixes with a hint.
	sum, err := upgrade.Run(context.Background(), f.d, f.name, upgrade.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum, ui.MsgUpgradeSteamFixes) {
		t.Errorf("summary %q", sum)
	}
}
