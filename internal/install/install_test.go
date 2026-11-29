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
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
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
	}, install.Options{})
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
	}, install.Options{})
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
	}, install.Options{})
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
	}, install.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `c:\games\G.EXE` {
		t.Errorf("app %+v", app)
	}
	// A path that does not exist is refused and nothing is registered.
	_, err = install.Run(context.Background(), f.d, f.setup, "nolnk2", func([]string) (string, error) { return `C:\nope.exe`, nil }, install.Options{})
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
	}, install.Options{})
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
	}, install.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got.WinPath != `C:\Program Files\App\app.exe` {
		t.Errorf("app %+v", got)
	}
}

func TestInstallInvalidName(t *testing.T) {
	f := newFixture(t)
	_, err := install.Run(context.Background(), f.d, f.setup, "Mein Spiel", nil, install.Options{})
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
	if _, err := install.Run(context.Background(), f.d, f.setup, "w3", nil, install.Options{}); err != nil {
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
	_, err := install.Run(context.Background(), f.d, f.setup, "w3", nil, install.Options{})
	if err == nil || !strings.Contains(err.Error(), f.d.Layout.Logs("w3")) {
		t.Errorf("failed setup: err %v", err)
	}
}

// fakeInnoScript is a fake innoextract. It logs the working folder and every
// argument, one per line, to $FAKEINNO_LOG, followed by a "--" line.
// $FAKEINNO_LIST_EXIT is the exit code of --list. An unpack copies the
// contents of $FAKEINNO_TREE to <output-dir> (to <output-dir>/app when
// $FAKEINNO_LAYOUT is "app", like old innoextract versions; nothing at all
// when $FAKEINNO_NO_APP is set) and exits with $FAKEINNO_EXIT.
const fakeInnoScript = `#!/bin/sh
if [ -n "$FAKEINNO_LOG" ]; then
	{ printf 'cwd=%s\n' "$(pwd)"; printf '%s\n' "$@"; printf -- '--\n'; } >> "$FAKEINNO_LOG"
fi
case "$1" in
--version)
	printf 'innoextract 1.9\nmore text\n'
	exit 0
	;;
--list)
	exit "${FAKEINNO_LIST_EXIT:-0}"
	;;
esac
out=
prev=
for a in "$@"; do
	if [ "$prev" = --output-dir ]; then
		out=$a
	fi
	prev=$a
done
if [ -n "$out" ]; then
	mkdir -p "$out/tmp"
	dest=$out
	if [ "$FAKEINNO_LAYOUT" = app ]; then
		dest=$out/app
	fi
	if [ -z "$FAKEINNO_NO_APP" ]; then
		mkdir -p "$dest"
		if [ -n "$FAKEINNO_TREE" ]; then
			cp -R "$FAKEINNO_TREE/." "$dest/"
		fi
	fi
fi
echo "unpacked by fake innoextract"
exit "${FAKEINNO_EXIT:-0}"
`

// fakeInnoextract writes the fake innoextract script into a new folder and
// returns that folder.
func fakeInnoextract(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "innoextract"), []byte(fakeInnoScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

type innoFixture struct {
	*fixture
	inno    string // the fake innoextract log
	tree    string // the files that the fake puts into app/
	options install.Options
}

// newInnoFixture builds a fixture whose setup looks like an Inno Setup
// installer and that uses the fake innoextract.
func newInnoFixture(t *testing.T) *innoFixture {
	t.Helper()
	f := &innoFixture{fixture: newFixture(t)}
	mustWrite(t, f.setup, "MZ"+strings.Repeat("\x00", 128)+"rDlPtS")
	mustWrite(t, filepath.Join(filepath.Dir(f.setup), "setup-1.bin"), "data")
	tool := filepath.Join(fakeInnoextract(t), "innoextract")
	f.options = install.Options{LookPath: func(string) (string, error) { return tool, nil }}
	f.inno = filepath.Join(t.TempDir(), "inno.log")
	f.tree = t.TempDir()
	t.Setenv("FAKEINNO_LOG", f.inno)
	t.Setenv("FAKEINNO_TREE", f.tree)
	t.Setenv("FAKEINNO_EXIT", "")
	t.Setenv("FAKEINNO_LIST_EXIT", "")
	t.Setenv("FAKEINNO_NO_APP", "")
	t.Setenv("FAKEINNO_LAYOUT", "")
	return f
}

func (f *innoFixture) file(rel, body string) {
	mustWrite(f.t, filepath.Join(f.tree, filepath.FromSlash(rel)), body)
}

// leftovers returns the temporary unpack folders that are still in the prefix.
func (f *innoFixture) leftovers(name string) []string {
	m, _ := filepath.Glob(filepath.Join(f.d.Layout.Prefix(name), "drive_c", ".windoof-unpack-*"))
	return m
}

func noAsk(t *testing.T) func([]string) (string, error) {
	return func(opts []string) (string, error) {
		t.Errorf("choose was called with %v", opts)
		return "", errors.New("must not ask")
	}
}

func TestInstallInnoGOG(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"DOOM II","playTasks":[{"isPrimary":true,"type":"FileTask","path":"DOOM II.exe","arguments":"-x"}]}`)
	f.file("DOOM II.exe", "MZ")
	f.file("base/doom2.wad", "wad")
	app, err := install.Run(context.Background(), f.d, f.setup, "doom2", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	want := apps.App{Name: "doom2", Prefix: "doom2", WinPath: `C:\GOG Games\DOOM II\DOOM II.exe`}
	if app != want {
		t.Errorf("app %+v, want %+v", app, want)
	}
	if got, ok, _ := f.d.Apps.Get("doom2"); !ok || got != want {
		t.Errorf("registry %+v %v", got, ok)
	}
	game := filepath.Join(f.d.Layout.Prefix("doom2"), "drive_c", "GOG Games", "DOOM II")
	for _, p := range []string{"DOOM II.exe", "base/doom2.wad"} {
		if _, err := os.Stat(filepath.Join(game, filepath.FromSlash(p))); err != nil {
			t.Error(err)
		}
	}
	b, err := os.ReadFile(f.inno)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(b)
	drive := filepath.Join(f.d.Layout.Prefix("doom2"), "drive_c") + string(filepath.Separator) + ".windoof-unpack-"
	if !strings.Contains(logText, "--list\n--silent\n"+f.setup+"\n") {
		t.Errorf("no --list check: %s", logText)
	}
	if !strings.Contains(logText, "--silent\n--exclude-temp\n--output-dir\n"+drive) || !strings.Contains(logText, string(filepath.Separator)+"out\n") {
		t.Errorf("unpack call: %s", logText)
	}
	if !strings.Contains(logText, "cwd="+filepath.Dir(f.setup)+"\n") {
		t.Errorf("wrong working folder: %s", logText)
	}
	if l := f.leftovers("doom2"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
	for _, c := range testutil.ReadWineLog(t, f.log) {
		if slices.Contains(c.Argv, f.setup) {
			t.Errorf("setup ran in wine: %v", c.Argv)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(f.d.Layout.Logs("doom2"), "*.log"))
	if len(logs) != 1 {
		t.Fatalf("logs %v", logs)
	}
	if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), "unpacked by fake innoextract") || !strings.Contains(string(b), "-x") {
		t.Errorf("install log %q", b)
	}
}

func TestInstallInnoNoInfoChoose(t *testing.T) {
	f := newInnoFixture(t)
	f.file("b.exe", "MZ")
	f.file("a.exe", "MZ")
	f.file("unins000.exe", "MZ")
	f.file("UnityCrashHandler64.exe", "MZ")
	f.file("sub/c.exe", "MZ")
	var got []string
	app, err := install.Run(context.Background(), f.d, f.setup, "ab", func(opts []string) (string, error) {
		got = opts
		return opts[1], nil
	}, f.options)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\GOG Games\ab\a.exe`, `C:\GOG Games\ab\b.exe`}
	if !slices.Equal(got, want) {
		t.Errorf("options %q, want %q", got, want)
	}
	if app.WinPath != want[1] {
		t.Errorf("app %+v", app)
	}
}

func TestInstallInnoOneExeNoQuestion(t *testing.T) {
	f := newInnoFixture(t)
	f.file("game.exe", "MZ")
	f.file("unins000.exe", "MZ")
	app, err := install.Run(context.Background(), f.d, f.setup, "one", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `C:\GOG Games\one\game.exe` {
		t.Errorf("app %+v", app)
	}
}

func TestInstallInnoTaskFileMissing(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"Ötzi: Teil 2/3","playTasks":[{"isPrimary":true,"type":"FileTask","path":"bin/gone.exe"}]}`)
	f.file("real.exe", "MZ")
	app, err := install.Run(context.Background(), f.d, f.setup, "oetzi", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `C:\GOG Games\Ötzi Teil 2 3\real.exe` {
		t.Errorf("app %+v", app)
	}
}

func TestInstallInnoTaskInSubfolder(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"Sub Game","playTasks":[{"isPrimary":true,"type":"FileTask","path":"bin/x64/game.exe"}]}`)
	f.file("bin/x64/game.exe", "MZ")
	app, err := install.Run(context.Background(), f.d, f.setup, "sub", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `C:\GOG Games\Sub Game\bin\x64\game.exe` {
		t.Errorf("app %+v", app)
	}
}

func TestInstallInnoTargetExists(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"Same","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	f.file("g.exe", "MZ")
	if _, err := install.Run(context.Background(), f.d, f.setup, "same", noAsk(t), f.options); err != nil {
		t.Fatal(err)
	}
	f.file("new.txt", "new")
	_, err := install.Run(context.Background(), f.d, f.setup, "same", noAsk(t), f.options)
	if !errors.Is(err, ui.ErrTargetExists) {
		t.Fatalf("err %v, want target exists", err)
	}
	if l := f.leftovers("same"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
	if _, err := os.Stat(filepath.Join(f.d.Layout.Prefix("same"), "drive_c", "GOG Games", "Same", "new.txt")); err == nil {
		t.Error("the old target was changed")
	}
}

func TestInstallInnoSymlinkEscape(t *testing.T) {
	f := newInnoFixture(t)
	f.file("g.exe", "MZ")
	if err := os.Symlink("../../outside", filepath.Join(f.tree, "link")); err != nil {
		t.Fatal(err)
	}
	_, err := install.Run(context.Background(), f.d, f.setup, "esc", noAsk(t), f.options)
	if err == nil || !strings.Contains(err.Error(), "the installer contains an unsafe link") {
		t.Fatalf("err %v, want unsafe link", err)
	}
	if _, ok, _ := f.d.Apps.Get("esc"); ok {
		t.Error("app registered")
	}
	if _, err := os.Stat(filepath.Join(f.d.Layout.Prefix("esc"), "drive_c", "GOG Games")); err == nil {
		t.Error("files were moved")
	}
	if l := f.leftovers("esc"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoMissingTool(t *testing.T) {
	f := newInnoFixture(t)
	f.options.LookPath = func(string) (string, error) { return "", errors.New("not in PATH") }
	_, err := install.Run(context.Background(), f.d, f.setup, "missing", noAsk(t), f.options)
	if !errors.Is(err, ui.ErrInnoextractMissing()) {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), "brew install innoextract") || !strings.Contains(err.Error(), "--run-installer") {
		t.Errorf("text %q", err)
	}
	if f.d.Prefixes.Exists("missing") {
		t.Error("prefix was created")
	}
}

func TestInstallInnoUnsupported(t *testing.T) {
	f := newInnoFixture(t)
	t.Setenv("FAKEINNO_LIST_EXIT", "1")
	_, err := install.Run(context.Background(), f.d, f.setup, "old", noAsk(t), f.options)
	if err == nil || !strings.Contains(err.Error(), "1.9") || strings.Contains(err.Error(), "more text") {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), f.d.Layout.Logs("old")) {
		t.Errorf("error does not name the log: %v", err)
	}
	if f.d.Prefixes.Exists("old") {
		t.Error("prefix was created")
	}
}

func TestInstallInnoExtractFails(t *testing.T) {
	f := newInnoFixture(t)
	f.file("g.exe", "MZ")
	t.Setenv("FAKEINNO_EXIT", "2")
	_, err := install.Run(context.Background(), f.d, f.setup, "fail", noAsk(t), f.options)
	if err == nil {
		t.Fatal("want error")
	}
	if !strings.Contains(err.Error(), f.d.Layout.Logs("fail")) {
		t.Errorf("error does not name the log: %v", err)
	}
	if l := f.leftovers("fail"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
	if _, ok, _ := f.d.Apps.Get("fail"); ok {
		t.Error("app registered")
	}
}

func TestInstallInnoNoAppFolder(t *testing.T) {
	f := newInnoFixture(t)
	t.Setenv("FAKEINNO_NO_APP", "1")
	_, err := install.Run(context.Background(), f.d, f.setup, "noapp", noAsk(t), f.options)
	if !errors.Is(err, ui.ErrInnoNoApp()) {
		t.Fatalf("err %v", err)
	}
	if l := f.leftovers("noapp"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoRootLayoutGOG(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"DOOM II","playTasks":[{"isPrimary":true,"type":"FileTask","path":"DOOM II.exe"}]}`)
	f.file("DOOM II.exe", "MZ")
	f.file("DOOM II_Data/x", "x")
	f.file("app/a.txt", "a")
	f.file("commonappdata/c.txt", "c")
	f.file("__redist/r.txt", "r")
	f.file("UnityCrashHandler64.exe", "MZ")
	app, err := install.Run(context.Background(), f.d, f.setup, "doom2", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if want := `C:\GOG Games\DOOM II\DOOM II.exe`; app.WinPath != want {
		t.Errorf("app %+v, want %s", app, want)
	}
	game := filepath.Join(f.d.Layout.Prefix("doom2"), "drive_c", "GOG Games", "DOOM II")
	for _, p := range []string{"DOOM II.exe", "DOOM II_Data/x", "app/a.txt", "__redist/r.txt"} {
		if _, err := os.Stat(filepath.Join(game, filepath.FromSlash(p))); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Lstat(filepath.Join(game, "commonappdata")); err == nil {
		t.Error("commonappdata was moved into the game")
	}
	if l := f.leftovers("doom2"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoOldAppLayout(t *testing.T) {
	f := newInnoFixture(t)
	t.Setenv("FAKEINNO_LAYOUT", "app")
	f.file("goggame-1.info", `{"name":"Old Game","playTasks":[{"isPrimary":true,"type":"FileTask","path":"old.exe"}]}`)
	f.file("old.exe", "MZ")
	app, err := install.Run(context.Background(), f.d, f.setup, "old", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	if want := `C:\GOG Games\Old Game\old.exe`; app.WinPath != want {
		t.Errorf("app %+v, want %s", app, want)
	}
	if l := f.leftovers("old"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoOnlyConstants(t *testing.T) {
	f := newInnoFixture(t)
	f.file("commonappdata/c.txt", "c")
	f.file("tmp/t.txt", "t")
	_, err := install.Run(context.Background(), f.d, f.setup, "consts", noAsk(t), f.options)
	if !errors.Is(err, ui.ErrInnoNoApp()) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.d.Layout.Prefix("consts"), "drive_c", "GOG Games")); err == nil {
		t.Error("GOG Games folder was created")
	}
	if l := f.leftovers("consts"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoRunInstallerFlag(t *testing.T) {
	f := newInnoFixture(t)
	f.hook("mkdir -p \"$WINEPREFIX/drive_c/Games\" && echo MZ > \"$WINEPREFIX/drive_c/Games/g.exe\"")
	f.options.RunInstaller = true
	app, err := install.Run(context.Background(), f.d, f.setup, "wine", func([]string) (string, error) {
		return `C:\Games\g.exe`, nil
	}, f.options)
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != `C:\Games\g.exe` {
		t.Errorf("app %+v", app)
	}
	var sawSetup bool
	for _, c := range testutil.ReadWineLog(t, f.log) {
		if slices.Equal(c.Argv, []string{f.setup}) {
			sawSetup = true
		}
	}
	if !sawSetup {
		t.Error("setup did not run in wine")
	}
	if _, err := os.Stat(f.inno); err == nil {
		t.Error("innoextract was called")
	}
}

func TestInstallInnoChooseFailsRollsBack(t *testing.T) {
	f := newInnoFixture(t)
	f.file("a.exe", "MZ")
	f.file("b.exe", "MZ")
	game := filepath.Join(f.d.Layout.Prefix("back"), "drive_c", "GOG Games", "back")
	_, err := install.Run(context.Background(), f.d, f.setup, "back", func([]string) (string, error) {
		return "", errors.New("user stopped")
	}, f.options)
	if err == nil || !strings.Contains(err.Error(), "user stopped") {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(game); err == nil {
		t.Error("game folder was left behind")
	}
	if _, err := os.Stat(filepath.Dir(game)); err == nil {
		t.Error("GOG Games folder was left behind")
	}
	if l := f.leftovers("back"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
	app, err := install.Run(context.Background(), f.d, f.setup, "back", func(opts []string) (string, error) {
		return opts[0], nil
	}, f.options)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if app.WinPath != `C:\GOG Games\back\a.exe` {
		t.Errorf("app %+v", app)
	}
}

func TestInstallInnoRegistryFailsRollsBack(t *testing.T) {
	f := newInnoFixture(t)
	f.file("game.exe", "MZ")
	blocker := filepath.Join(t.TempDir(), "file")
	mustWrite(t, blocker, "x")
	good := f.d.Apps
	f.d.Apps = apps.Registry{Path: filepath.Join(blocker, "apps.json")}
	if _, err := install.Run(context.Background(), f.d, f.setup, "reg", noAsk(t), f.options); err == nil {
		t.Fatal("want error")
	}
	game := filepath.Join(f.d.Layout.Prefix("reg"), "drive_c", "GOG Games", "reg")
	if _, err := os.Stat(game); err == nil {
		t.Error("game folder was left behind")
	}
	if _, err := os.Stat(filepath.Dir(game)); err == nil {
		t.Error("GOG Games folder was left behind")
	}
	if l := f.leftovers("reg"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
	f.d.Apps = good
	if _, err := install.Run(context.Background(), f.d, f.setup, "reg", noAsk(t), f.options); err != nil {
		t.Fatalf("second run: %v", err)
	}
}

// checkNoGame checks that an Inno install of name left nothing behind.
func (f *innoFixture) checkNoGame(name, title string) {
	f.t.Helper()
	if _, err := os.Lstat(filepath.Join(f.d.Layout.Prefix(name), "drive_c", "GOG Games", title)); err == nil {
		f.t.Error("game folder was left behind")
	}
	if l := f.leftovers(name); len(l) != 0 {
		f.t.Errorf("temporary folders left: %v", l)
	}
	if _, ok, _ := f.d.Apps.Get(name); ok {
		f.t.Error("app registered")
	}
}

func TestInstallInnoCancelledContext(t *testing.T) {
	f := newInnoFixture(t)
	f.file("game.exe", "MZ")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := install.Run(ctx, f.d, f.setup, "stop", noAsk(t), f.options); err == nil {
		t.Fatal("want error")
	}
	f.checkNoGame("stop", "stop")
}

// cancelAfterUnpack is a context that reports Canceled once the fake
// innoextract has unpacked. Its Done channel never closes, so the unpack
// itself is not stopped. This is like a Ctrl-C that comes just when
// innoextract ends.
type cancelAfterUnpack struct {
	context.Context
	log string
}

func (c cancelAfterUnpack) Err() error {
	if b, _ := os.ReadFile(c.log); strings.Contains(string(b), "--output-dir") {
		return context.Canceled
	}
	return nil
}

func TestInstallInnoCancelledAfterUnpack(t *testing.T) {
	f := newInnoFixture(t)
	f.file("game.exe", "MZ")
	ctx := cancelAfterUnpack{Context: context.Background(), log: f.inno}
	_, err := install.Run(ctx, f.d, f.setup, "late", noAsk(t), f.options)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want canceled", err)
	}
	f.checkNoGame("late", "late")
}

func TestInstallInnoTargetCheckFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read every folder")
	}
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"First","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	f.file("g.exe", "MZ")
	if _, err := install.Run(context.Background(), f.d, f.setup, "perm", noAsk(t), f.options); err != nil {
		t.Fatal(err)
	}
	f.file("goggame-1.info", `{"name":"Second","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	gog := filepath.Join(f.d.Layout.Prefix("perm"), "drive_c", "GOG Games")
	if err := os.Chmod(gog, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(gog, 0o755) })
	_, err := install.Run(context.Background(), f.d, f.setup, "perm", noAsk(t), f.options)
	if err == nil || errors.Is(err, ui.ErrTargetExists) || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("err %v, want the permission error", err)
	}
}

func TestInstallInnoGogDirSymlink(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"First","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	f.file("g.exe", "MZ")
	if _, err := install.Run(context.Background(), f.d, f.setup, "lnk", noAsk(t), f.options); err != nil {
		t.Fatal(err)
	}
	f.file("goggame-1.info", `{"name":"Second","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	gog := filepath.Join(f.d.Layout.Prefix("lnk"), "drive_c", "GOG Games")
	if err := os.RemoveAll(gog); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, gog); err != nil {
		t.Fatal(err)
	}
	_, err := install.Run(context.Background(), f.d, f.setup, "lnk", noAsk(t), f.options)
	if err == nil || !strings.Contains(err.Error(), "is not a normal folder") || !strings.Contains(err.Error(), gog) {
		t.Fatalf("err %v, want unsafe GOG folder", err)
	}
	if e, _ := os.ReadDir(outside); len(e) != 0 {
		t.Errorf("files were moved into the link target: %v", e)
	}
	if l := f.leftovers("lnk"); len(l) != 0 {
		t.Errorf("temporary folders left: %v", l)
	}
}

func TestInstallInnoExe(t *testing.T) {
	f := newInnoFixture(t)
	f.file("a.exe", "MZ")
	f.file("b.exe", "MZ")
	f.options.Exe = `C:\GOG Games\pick\b.exe`
	app, err := install.Run(context.Background(), f.d, f.setup, "pick", noAsk(t), f.options)
	if err != nil {
		t.Fatal(err)
	}
	want := apps.App{Name: "pick", Prefix: "pick", WinPath: f.options.Exe}
	if app != want {
		t.Errorf("app %+v, want %+v", app, want)
	}
	if got, ok, _ := f.d.Apps.Get("pick"); !ok || got != want {
		t.Errorf("registry %+v %v", got, ok)
	}
}

func TestInstallInnoExeMissingRollsBack(t *testing.T) {
	f := newInnoFixture(t)
	f.file("goggame-1.info", `{"name":"Miss","playTasks":[{"isPrimary":true,"type":"FileTask","path":"g.exe"}]}`)
	f.file("g.exe", "MZ")
	f.options.Exe = `C:\GOG Games\Miss\nope.exe`
	if _, err := install.Run(context.Background(), f.d, f.setup, "miss", noAsk(t), f.options); err == nil {
		t.Fatal("want error")
	}
	f.checkNoGame("miss", "Miss")
	f.options.Exe = `C:\GOG Games\Miss\g.exe`
	app, err := install.Run(context.Background(), f.d, f.setup, "miss", noAsk(t), f.options)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if app.WinPath != f.options.Exe {
		t.Errorf("app %+v", app)
	}
}

func TestInstallExeWinsOverShortcut(t *testing.T) {
	f := newFixture(t)
	l := f.lnkFile("W3.lnk", `C:\Games\W3\w3.exe`)
	f.hook(`mkdir -p "$WINEPREFIX/drive_c/Games/W3" "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs" && echo MZ > "$WINEPREFIX/drive_c/Games/W3/w3.exe" && echo MZ > "$WINEPREFIX/drive_c/Games/W3/other.exe" && cp "` + l + `" "$WINEPREFIX/drive_c/ProgramData/Microsoft/Windows/Start Menu/Programs/W3.lnk"`)
	exe := `C:\Games\W3\other.exe`
	app, err := install.Run(context.Background(), f.d, f.setup, "w3", noAsk(t), install.Options{Exe: exe})
	if err != nil {
		t.Fatal(err)
	}
	if app.WinPath != exe {
		t.Errorf("app %+v, want %s", app, exe)
	}
	if got, _, _ := f.d.Apps.Get("w3"); got.WinPath != exe {
		t.Errorf("registry %+v", got)
	}
}

// cancelDuringList is a context that reports Canceled once the fake
// innoextract has run --list. With FAKEINNO_LIST_EXIT set, this is like a
// Ctrl-C that kills innoextract --list by a signal.
type cancelDuringList struct {
	context.Context
	log string
}

func (c cancelDuringList) Err() error {
	if b, _ := os.ReadFile(c.log); strings.Contains(string(b), "--list") {
		return context.Canceled
	}
	return nil
}

func TestInstallInnoCancelledDuringList(t *testing.T) {
	f := newInnoFixture(t)
	t.Setenv("FAKEINNO_LIST_EXIT", "130")
	ctx := cancelDuringList{Context: context.Background(), log: f.inno}
	_, err := install.Run(ctx, f.d, f.setup, "list", noAsk(t), f.options)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want canceled", err)
	}
	if strings.Contains(err.Error(), "cannot read this Inno Setup installer") {
		t.Errorf("cancel is reported as unsupported: %v", err)
	}
	if f.d.Prefixes.Exists("list") {
		t.Error("prefix was created")
	}
}
