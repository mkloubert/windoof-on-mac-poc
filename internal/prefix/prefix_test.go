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

package prefix_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

func TestAutoNameUnicode(t *testing.T) {
	got := prefix.AutoName("/Users/x/Spiele/Mein Spiel \u00dc")
	if !regexp.MustCompile(`^mein-spiel-u-[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("got %q", got)
	}
	if err := prefix.ValidName(got); err != nil {
		t.Error(err)
	}
}

func TestAutoNameDistinctDirs(t *testing.T) {
	a, b := prefix.AutoName("/a/Game"), prefix.AutoName("/b/Game")
	if a == b {
		t.Errorf("same name %q", a)
	}
	if a[:5] != "game-" || b[:5] != "game-" {
		t.Errorf("got %q %q", a, b)
	}
}

func TestAutoNameEmpty(t *testing.T) {
	got := prefix.AutoName("/x/日本")
	if !regexp.MustCompile(`^app-[0-9a-f]{6}$`).MatchString(got) {
		t.Errorf("got %q", got)
	}
}

func TestAutoNameCapped(t *testing.T) {
	got := prefix.AutoName("/x/" + string(make([]byte, 0)) + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	if len(got) != 32+1+6 {
		t.Errorf("got %q", got)
	}
}

func TestValidName(t *testing.T) {
	for _, n := range []string{"a", "my-game.1", "0x"} {
		if prefix.ValidName(n) != nil {
			t.Errorf("%q rejected", n)
		}
	}
	for _, n := range []string{"", "-a", "A", "a/b", "..", "a b"} {
		if prefix.ValidName(n) == nil {
			t.Errorf("%q accepted", n)
		}
	}
}

func setup(t *testing.T) (prefix.Manager, *testing.T, string) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "wine.log")
	t.Setenv("FAKEWINE_LOG", log)
	m := prefix.Manager{Layout: paths.Layout{Root: t.TempDir()}, Version: "test", Now: func() time.Time { return time.Unix(1000, 0).UTC() }}
	return m, t, log
}

func TestCreateWoW64(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	rt.Caps.WoW64New = true
	st, err := m.Create(context.Background(), "g", "app", rt, map[string]string{"dxvk": "2.5"})
	if err != nil {
		t.Fatal(err)
	}
	if !m.Exists("g") || !st.WoW64New || st.RuntimeID != "fake" || st.Components["dxvk"] != "2.5" {
		t.Errorf("state %+v", st)
	}
	calls := testutil.ReadWineLog(t, log)
	if len(calls) != 3 {
		t.Fatalf("calls %v", calls)
	}
	if calls[0].Argv[0] != "wineboot" || calls[0].Argv[1] != "--init" || calls[0].Env["WINEARCH"] != "wow64" {
		t.Errorf("call 0: %+v", calls[0])
	}
	if calls[1].Argv[0] != "-w" {
		t.Errorf("call 1: %+v", calls[1])
	}
	if calls[2].Argv[0] != "winecfg" || calls[2].Argv[1] != "-v" || calls[2].Argv[2] != "win10" {
		t.Errorf("call 2: %+v", calls[2])
	}
	got, err := m.Load("g")
	if err != nil || got.Name != "g" || got.Kind != "app" || got.WindoofVersion != "test" || got.Created.IsZero() {
		t.Errorf("loaded %+v %v", got, err)
	}
}

func TestCreateNoWoW64Arch(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	if _, err := m.Create(context.Background(), "g", "auto", rt, nil); err != nil {
		t.Fatal(err)
	}
	if a, ok := testutil.ReadWineLog(t, log)[0].Env["WINEARCH"]; ok {
		t.Errorf("WINEARCH set: %q", a)
	}
}

func TestCreateFailureWritesNoState(t *testing.T) {
	m, _, _ := setup(t)
	t.Setenv("FAKEWINE_EXIT", "1")
	rt := testutil.FakeRuntime(t, t.TempDir())
	if _, err := m.Create(context.Background(), "g", "auto", rt, nil); err == nil {
		t.Error("want error")
	}
	if m.Exists("g") {
		t.Error("prefix.json written")
	}
}

func TestCreateRecoversPartialPrefix(t *testing.T) {
	m, _, _ := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	junk := filepath.Join(m.Layout.Prefix("g"), "junk")
	mustWrite(t, junk, "x")
	if _, err := m.Create(context.Background(), "g", "auto", rt, nil); err != nil {
		t.Fatal(err)
	}
	if fileExists(junk) {
		t.Error("junk survived")
	}
}

func TestLockSerializesCreate(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock, err := m.Lock("g")
			if err != nil {
				t.Error(err)
				return
			}
			defer unlock()
			if !m.Exists("g") {
				if _, err := m.Create(context.Background(), "g", "auto", rt, nil); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	n := 0
	for _, c := range testutil.ReadWineLog(t, log) {
		if c.Argv[0] == "wineboot" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("wineboot ran %d times", n)
	}
}

func TestManagerListRemove(t *testing.T) {
	m, _, _ := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	for _, n := range []string{"b", "a"} {
		if _, err := m.Create(context.Background(), n, "auto", rt, nil); err != nil {
			t.Fatal(err)
		}
	}
	l, err := m.List()
	if err != nil || len(l) != 2 || l[0].Name != "a" {
		t.Fatalf("list %v %v", l, err)
	}
	if err := m.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if m.Exists("a") {
		t.Error("still exists")
	}
}

func stateful() fixes.Entry {
	w := "win7"
	return fixes.Entry{
		ID: "x", Revision: 2,
		Settings: config.Settings{WindowsVersion: &w},
		Registry: []fixes.RegValue{{Key: `HKEY_CURRENT_USER\Software\T`, Name: "n", Type: "REG_SZ", Value: "v"}},
	}
}

func TestApplyStatefulOnce(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	dir := m.Layout.Prefix("g")
	mustWrite(t, filepath.Join(dir, "system.reg"), "")
	w := wine.Env{Runtime: rt, Prefix: dir}
	st := &prefix.State{Name: "g"}
	pending, err := prefix.ApplyStateful(context.Background(), st, stateful(), w, nil)
	if err != nil || pending {
		t.Fatal(pending, err)
	}
	if st.AppliedFixes["x"] != 2 {
		t.Errorf("applied %v", st.AppliedFixes)
	}
	calls := testutil.ReadWineLog(t, log)
	var sawReg, sawVer bool
	for _, c := range calls {
		if c.Argv[0] == "regedit" && c.Argv[1] == "/S" && strings.HasPrefix(c.Argv[2], "Z:\\") && !strings.Contains(c.Argv[2], "/") {
			sawReg = true
		}
		if c.Argv[0] == "winecfg" && c.Argv[2] == "win7" {
			sawVer = true
		}
	}
	if !sawReg || !sawVer {
		t.Errorf("calls %v", calls)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".windoof-tmp-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	n := len(calls)
	if _, err := prefix.ApplyStateful(context.Background(), st, stateful(), w, nil); err != nil {
		t.Fatal(err)
	}
	if got := len(testutil.ReadWineLog(t, log)); got != n {
		t.Errorf("second call logged %d new lines", got-n)
	}
}

// A fix without a revision field (revision 0) is applied only once, like
// any other revision.
func TestApplyStatefulRevisionZeroOnce(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	dir := m.Layout.Prefix("g")
	mustWrite(t, filepath.Join(dir, "system.reg"), "")
	w := wine.Env{Runtime: rt, Prefix: dir}
	st := &prefix.State{Name: "g"}
	e := stateful()
	e.Revision = 0
	if _, err := prefix.ApplyStateful(context.Background(), st, e, w, nil); err != nil {
		t.Fatal(err)
	}
	if rev, ok := st.AppliedFixes["x"]; !ok || rev != 0 {
		t.Fatalf("applied %v", st.AppliedFixes)
	}
	n := len(testutil.ReadWineLog(t, log))
	if n == 0 {
		t.Fatal("first call ran nothing")
	}
	pending, err := prefix.ApplyStateful(context.Background(), st, e, w, nil)
	if err != nil || pending {
		t.Fatal(pending, err)
	}
	if got := len(testutil.ReadWineLog(t, log)); got != n {
		t.Errorf("second call logged %d new lines", got-n)
	}
	// A newer revision is still reported as pending.
	e.Revision = 1
	if pending, err := prefix.ApplyStateful(context.Background(), st, e, w, nil); err != nil || !pending {
		t.Errorf("pending %v, err %v", pending, err)
	}
}

func TestApplyStatefulPending(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	w := wine.Env{Runtime: rt, Prefix: m.Layout.Prefix("g")}
	st := &prefix.State{AppliedFixes: map[string]int{"x": 1}}
	pending, err := prefix.ApplyStateful(context.Background(), st, stateful(), w, nil)
	if err != nil || !pending {
		t.Fatal(pending, err)
	}
	if fileExists(log) {
		t.Error("wine was called")
	}
}

type fakeDeps struct{ verbs []string }

func (f *fakeDeps) Install(_ context.Context, verb string, _ *prefix.State, _ wine.Env) error {
	f.verbs = append(f.verbs, verb)
	return nil
}

func TestApplyStatefulDeps(t *testing.T) {
	m, _, _ := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	w := wine.Env{Runtime: rt, Prefix: m.Layout.Prefix("g")}
	e := fixes.Entry{ID: "d", Revision: 1, Settings: config.Settings{Deps: []string{"vcrun2022"}}}
	if _, err := prefix.ApplyStateful(context.Background(), &prefix.State{}, e, w, nil); err == nil {
		t.Error("nil installer accepted")
	}
	f := &fakeDeps{}
	st := &prefix.State{}
	if _, err := prefix.ApplyStateful(context.Background(), st, e, w, f); err != nil {
		t.Fatal(err)
	}
	if len(f.verbs) != 1 || f.verbs[0] != "vcrun2022" || st.AppliedFixes["d"] != 1 {
		t.Errorf("%v %v", f.verbs, st.AppliedFixes)
	}
}

func TestRegFile(t *testing.T) {
	got, err := prefix.RegFile([]fixes.RegValue{
		{Key: `HKEY_CURRENT_USER\Software\T`, Name: "", Type: "REG_SZ", Value: "def"},
		{Key: `HKEY_CURRENT_USER\Software\T`, Name: "Path", Type: "REG_SZ", Value: `C:\Games "x"`},
		{Key: `HKEY_CURRENT_USER\Software\U`, Name: "N", Type: "REG_DWORD", Value: "42"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "REGEDIT4\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\T]\r\n" +
		"@=\"def\"\r\n" +
		"\"Path\"=\"C:\\\\Games \\\"x\\\"\"\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\U]\r\n" +
		"\"N\"=dword:0000002a\r\n"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestRegFileRejectsInjection(t *testing.T) {
	bad := []fixes.RegValue{
		{Key: `HKEY_CURRENT_USER\T`, Name: "x\r\n[HKEY_LOCAL_MACHINE\\Software\\Microsoft\\Windows\\CurrentVersion\\Run]", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_SZ", Value: "x\r\n[HKEY_LOCAL_MACHINE\\Software\\Microsoft\\Windows\\CurrentVersion\\Run]"},
		{Key: "HKEY_CURRENT_USER\\T]\r\n[X", Name: "n", Type: "REG_SZ", Value: "v"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "abc"},
		{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "4294967296"},
	}
	for _, v := range bad {
		if _, err := prefix.RegFile([]fixes.RegValue{v}); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
	if s, err := prefix.RegFile([]fixes.RegValue{{Key: `HKEY_CURRENT_USER\T`, Name: "n", Type: "REG_DWORD", Value: "0x10"}}); err != nil || !strings.Contains(s, "dword:00000010") {
		t.Errorf("hex dword: %q %v", s, err)
	}
}

func TestApplyStatefulNilInstallerChangesNothing(t *testing.T) {
	m, _, log := setup(t)
	rt := testutil.FakeRuntime(t, t.TempDir())
	w := wine.Env{Runtime: rt, Prefix: m.Layout.Prefix("g")}
	e := stateful()
	e.Settings.Deps = []string{"vcrun2022"}
	if _, err := prefix.ApplyStateful(context.Background(), &prefix.State{}, e, w, nil); err == nil {
		t.Error("want error")
	}
	if fileExists(log) {
		t.Error("wine was called before the check")
	}
}

func TestAutoNameSameFolderSpellings(t *testing.T) {
	root := t.TempDir()
	// NFC and NFD spellings of the same name, and a case difference.
	nfc, nfd := filepath.Join(root, "Spïel"), filepath.Join(root, "Spïel")
	if a, b := prefix.AutoName(nfc), prefix.AutoName(nfd); a != b {
		t.Errorf("NFC %q, NFD %q", a, b)
	}
	if a, b := prefix.AutoName(filepath.Join(root, "Game")), prefix.AutoName(filepath.Join(root, "GAME")); a != b {
		t.Errorf("case: %q %q", a, b)
	}
	// A folder reached through a symlink.
	real := filepath.Join(root, "real", "Game")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "real"), link); err != nil {
		t.Fatal(err)
	}
	if a, b := prefix.AutoName(real), prefix.AutoName(filepath.Join(link, "Game")); a != b {
		t.Errorf("symlink: %q %q", a, b)
	}
}

func TestLockIdleFailsWhileRunning(t *testing.T) {
	m := prefix.Manager{Layout: paths.Layout{Root: t.TempDir()}}
	done1, err := m.MarkRunning("g")
	if err != nil {
		t.Fatal(err)
	}
	done2, err := m.MarkRunning("g") // a second program in the same prefix
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.LockIdle("g"); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("err %v", err)
	}
	done1()
	if _, err := m.LockIdle("g"); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("one program still runs: err %v", err)
	}
	done2()
	unlock, err := m.LockIdle("g")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestRunningFileLastsInChild(t *testing.T) {
	m := prefix.Manager{Layout: paths.Layout{Root: t.TempDir()}}
	f, err := m.RunningFile("g")
	if err != nil {
		t.Fatal(err)
	}
	// A copy of the file (as a child process gets it) keeps the lock after
	// the first copy is closed.
	fd, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := m.LockIdle("g"); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("the copy should hold the lock: err %v", err)
	}
	syscall.Close(fd)
	unlock, err := m.LockIdle("g")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}
