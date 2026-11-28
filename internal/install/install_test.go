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

package install_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/install"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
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

type fixture struct {
	t     *testing.T
	d     launch.Deps
	log   string
	setup string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	mustWrite(t, filepath.Join(dir, "windoof-runtime.toml"), "wow64_new = true\nbackends = [\"wined3d\"]\n")
	layout := paths.Layout{Root: t.TempDir()}
	g := config.Global{DefaultRuntime: "path:" + dir}
	f := &fixture{t: t, log: filepath.Join(t.TempDir(), "wine.log")}
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	t.Setenv("FAKEWINE_ON_RUN", "")
	f.d = launch.Deps{
		Layout: layout, Global: g,
		Runtimes: wdruntime.Store{
			Sources: []wdruntime.Source{wdruntime.PathSource{}},
			Layout:  layout, Global: g,
		},
		Prefixes: prefix.Manager{Layout: layout, Version: "test"},
		Apps:     apps.Registry{Path: layout.Apps()},
	}
	f.setup = filepath.Join(t.TempDir(), "Mein Setup", "setup.exe")
	mustWrite(t, f.setup, "MZ")
	return f
}

// hook makes the fake wine run a shell snippet when the setup starts. The
// snippet can use $WINEPREFIX.
func (f *fixture) hook(snippet string) { f.t.Setenv("FAKEWINE_ON_RUN", snippet) }

// lnkFile writes a link file outside the prefix; the hook copies it in.
func (f *fixture) lnkFile(name, target string) string {
	f.t.Helper()
	p := filepath.Join(f.t.TempDir(), name)
	if err := os.WriteFile(p, buildLnk(target), 0o644); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func startMenu(d launch.Deps, name string) string {
	return filepath.Join(d.Layout.Prefix(name), "drive_c", "ProgramData", "Microsoft", "Windows", "Start Menu", "Programs")
}

func (f *fixture) mkExe(name, winRel string) {
	mustWrite(f.t, filepath.Join(f.d.Layout.Prefix(name), "drive_c", filepath.FromSlash(winRel)), "MZ")
}

func TestInstallSingleShortcut(t *testing.T) {
	f := newFixture(t)
	l := f.lnkFile("W3.lnk", `C:\Games\W3\w3.exe`)
	f.hook(`mkdir -p "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs/W3" && cp "` + l + `" "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs/W3/W3.lnk"`)
	asked := false
	app, err := install.Run(context.Background(), f.d, f.setup, "w3", func([]string) (string, error) {
		asked = true
		return "", errors.New("must not ask")
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked {
		t.Error("choose was called")
	}
	want := apps.App{Name: "w3", Prefix: "w3", WinPath: `C:\Games\W3\w3.exe`}
	if app != want {
		t.Errorf("app %+v, want %+v", app, want)
	}
	got, ok, err := f.d.Apps.Get("w3")
	if err != nil || !ok || got != want {
		t.Errorf("registry: %+v %v %v", got, ok, err)
	}
	calls := testutil.ReadWineLog(t, f.log)
	var sawSetup bool
	for _, c := range calls {
		if slices.Equal(c.Argv, []string{f.setup}) {
			sawSetup = true
		}
	}
	if !sawSetup {
		t.Errorf("setup not run unchanged: %v", calls)
	}
	last := calls[len(calls)-1].Argv
	if !slices.Equal(last, []string{"-w"}) {
		t.Errorf("last call %v, want wineserver -w", last)
	}
}

func TestInstallMsiUsesZPath(t *testing.T) {
	f := newFixture(t)
	msi := filepath.Join(t.TempDir(), "a.msi")
	mustWrite(t, msi, "x")
	_, err := install.Run(context.Background(), f.d, msi, "m", func(opts []string) (string, error) {
		if opts != nil {
			t.Errorf("options %v", opts)
		}
		return `C:\x.exe`, nil
	})
	if err == nil {
		t.Error("the answer C:\\x.exe does not exist: want error")
	}
	calls := testutil.ReadWineLog(t, f.log)
	var found bool
	for _, c := range calls {
		if len(c.Argv) == 3 && c.Argv[0] == "msiexec" && c.Argv[1] == "/i" && c.Argv[2][:3] == `Z:\` {
			found = true
		}
	}
	if !found {
		t.Errorf("no msiexec /i call: %v", calls)
	}
}

func TestInstallMultipleAsks(t *testing.T) {
	f := newFixture(t)
	l1 := f.lnkFile("b.lnk", `C:\Games\B\b.exe`)
	l2 := f.lnkFile("a.lnk", `C:\Games\A\a.exe`)
	sm := "$WINEPREFIX/drive_c/users/Public/Desktop"
	f.hook(`mkdir -p "` + sm + `" && cp "` + l1 + `" "` + sm + `/b.lnk" && cp "` + l2 + `" "` + sm + `/a.lnk"`)
	var got []string
	app, err := install.Run(context.Background(), f.d, f.setup, "multi", func(opts []string) (string, error) {
		got = opts
		return opts[1], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\Games\A\a.exe`, `C:\Games\B\b.exe`}
	if !slices.Equal(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	if app.WinPath != want[1] {
		t.Errorf("app %+v", app)
	}
}

func TestInstallNoShortcutAsksForPath(t *testing.T) {
	f := newFixture(t)
	f.hook("mkdir -p \"$WINEPREFIX/drive_c/Games\" && echo MZ > \"$WINEPREFIX/drive_c/Games/g.exe\"")
	app, err := install.Run(context.Background(), f.d, f.setup, "nolnk", func(opts []string) (string, error) {
		if len(opts) != 0 {
			t.Errorf("options %v", opts)
		}
		return `c:\games\G.EXE`, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `c:\games\G.EXE` {
		t.Errorf("app %+v", app)
	}
	// A path that does not exist is refused and nothing is registered.
	_, err = install.Run(context.Background(), f.d, f.setup, "nolnk2", func([]string) (string, error) { return `C:\nope.exe`, nil })
	if err == nil {
		t.Fatal("want error for a missing file")
	}
	if _, ok, _ := f.d.Apps.Get("nolnk2"); ok {
		t.Error("app registered despite error")
	}
}

func TestInstallIgnoresOldAndNonExeShortcuts(t *testing.T) {
	f := newFixture(t)
	l := f.lnkFile("old.lnk", `C:\Old\old.exe`)
	doc := f.lnkFile("doc.lnk", `C:\Docs\readme.txt`)
	l2 := f.lnkFile("new.lnk", `C:\New\new.exe`)
	// The prefix already has a shortcut when the setup starts.
	old := filepath.Join(startMenu(f.d, "keep"), "old.lnk")
	f.mkExe("keep", "Old/old.exe")
	st := prefix.State{Name: "keep", Kind: "app", RuntimeID: f.d.Global.DefaultRuntime, WoW64New: true}
	if err := os.MkdirAll(f.d.Layout.Prefix("keep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(l)
	mustWrite(t, old, string(b))
	sm := "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs"
	f.hook(`cp "` + doc + `" "` + sm + `/doc.lnk" && cp "` + l2 + `" "` + sm + `/new.lnk"`)
	app, err := install.Run(context.Background(), f.d, f.setup, "keep", func([]string) (string, error) {
		return "", errors.New("must not ask")
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `C:\New\new.exe` {
		t.Errorf("app %+v", app)
	}
}

func TestInstallIgnoresUninstallers(t *testing.T) {
	f := newFixture(t)
	app := f.lnkFile("App.lnk", `C:\Program Files\App\app.exe`)
	u1 := f.lnkFile("Remove.lnk", `C:\Program Files\App\unins000.exe`)
	u2 := f.lnkFile("Remove2.lnk", `C:\Program Files\App\Uninstall.EXE`)
	u3 := f.lnkFile("Uninstall App.lnk", `C:\Program Files\App\remover.exe`)
	sm := "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs"
	f.hook(`mkdir -p "` + sm + `" && cp "` + app + `" "` + sm + `/App.lnk" && cp "` + u1 + `" "` + sm + `/Remove.lnk" && cp "` + u2 + `" "` + sm + `/Remove2.lnk" && cp "` + u3 + `" "` + sm + `/Uninstall App.lnk"`)
	got, err := install.Run(context.Background(), f.d, f.setup, "unins", func([]string) (string, error) {
		return "", errors.New("must not ask")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.WinPath != `C:\Program Files\App\app.exe` {
		t.Errorf("app %+v", got)
	}
}

func TestInstallInvalidName(t *testing.T) {
	f := newFixture(t)
	_, err := install.Run(context.Background(), f.d, f.setup, "Mein Spiel", nil)
	if err == nil {
		t.Fatal("want error")
	}
	if _, statErr := os.Stat(f.d.Layout.Prefix("Mein Spiel")); statErr == nil {
		t.Error("prefix was created")
	}
	if entries, _ := os.ReadDir(filepath.Dir(f.d.Layout.Prefix("x"))); len(entries) != 0 {
		t.Errorf("prefixes dir not empty: %v", entries)
	}
}

func TestSetExeMissingFile(t *testing.T) {
	f := newFixture(t)
	if err := install.SetExe(f.d, "nope", `C:\a.exe`); err == nil {
		t.Error("missing prefix: want error")
	}
	f.mkExe("p", "Games/g.exe")
	if err := f.d.Prefixes.Save(prefix.State{Name: "p", Kind: "app"}); err != nil {
		t.Fatal(err)
	}
	if err := install.SetExe(f.d, "p", `C:\Games\missing.exe`); err == nil {
		t.Error("missing file: want error")
	}
	if _, ok, _ := f.d.Apps.Get("p"); ok {
		t.Error("registered despite error")
	}
	if err := install.SetExe(f.d, "p", `C:\games\G.exe`); err != nil {
		t.Fatal(err)
	}
	a, ok, _ := f.d.Apps.Get("p")
	if !ok || a.Prefix != "p" || a.WinPath != `C:\games\G.exe` {
		t.Errorf("app %+v", a)
	}
}

func TestShortcutsSearchPlaces(t *testing.T) {
	dir := t.TempDir()
	lnkBytes := buildLnk(`C:\x\a.exe`)
	txt := buildLnk(`C:\x\a.txt`)
	for p, b := range map[string][]byte{
		"drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs/Sub/A.lnk":           lnkBytes,
		"drive_c/users/bob/AppData/Roaming/Microsoft/Windows/Start Menu/Programs/B.lnk": lnkBytes,
		"drive_c/users/bob/Desktop/C.lnk":                                               lnkBytes,
		"drive_c/users/Public/Desktop/D.lnk":                                            lnkBytes,
		"drive_c/users/bob/Desktop/Text.lnk":                                            txt,
		"drive_c/users/bob/Desktop/Bad.lnk":                                             []byte("junk"),
		"drive_c/users/bob/Documents/Other.lnk":                                         lnkBytes,
	} {
		mustWrite(t, filepath.Join(dir, filepath.FromSlash(p)), string(b))
	}
	got, err := install.Shortcuts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Errorf("got %d shortcuts: %v", len(got), got)
	}
	for _, v := range got {
		if v != `C:\x\a.exe` {
			t.Errorf("target %q", v)
		}
	}
}

func TestInstallSuccessExitCodeAndLog(t *testing.T) {
	f := newFixture(t)
	l := f.lnkFile("W3.lnk", `C:\Games\W3\w3.exe`)
	f.hook(`mkdir -p "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs" && cp "` + l + `" "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs/W3.lnk"`)
	t.Setenv("FAKEWINE_EXE_EXIT", "3010") // success, a restart is needed
	t.Setenv("FAKEWINE_STDERR", "setup says hello")
	if _, err := install.Run(context.Background(), f.d, f.setup, "w3", nil); err != nil {
		t.Fatal(err)
	}
	logs, _ := filepath.Glob(filepath.Join(f.d.Layout.Logs("w3"), "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs %v", logs)
	}
	if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), "setup says hello") {
		t.Errorf("log %q", b)
	}
	t.Setenv("FAKEWINE_EXE_EXIT", "7")
	_, err := install.Run(context.Background(), f.d, f.setup, "w3", nil)
	if err == nil || !strings.Contains(err.Error(), f.d.Layout.Logs("w3")) {
		t.Errorf("failed setup: err %v", err)
	}
}
