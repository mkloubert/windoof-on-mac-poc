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

package steamapp_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// waitSteamCall waits (up to 5 s) until steam.exe was called with args. Run
// starts Steam in the background and does not wait for it.
func (f *fixture) waitSteamCall(args ...string) testutil.WineCall {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for _, c := range f.steamCalls() {
			if slices.Equal(c.Argv[1:], args) {
				return c
			}
		}
	}
	f.t.Fatalf("no steam.exe %q in %+v", args, f.calls())
	return testutil.WineCall{}
}

// gameCalls returns the logged calls of the game exe name.
func (f *fixture) gameCalls(name string) []testutil.WineCall {
	var out []testutil.WineCall
	for _, c := range f.calls() {
		if len(c.Argv) > 0 && filepath.Base(c.Argv[0]) == name {
			out = append(out, c)
		}
	}
	return out
}

const miseArgsFix = `id = "mise"
revision = 1
[match]
steam_appid = 32360
[settings]
args = ["-windowed"]
[[registry]]
key = 'HKEY_CURRENT_USER\Software\LucasArts\MISE'
name = "Fullscreen"
type = "REG_DWORD"
value = "0"
`

func TestRunSetsSteamAppId(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseArgsFix)
	f.resetLog()
	t.Setenv("FAKEWINE_EXE_EXIT", "7")

	code, err := f.s.Run(context.Background(), "monkey island™", []string{"-x", "a b"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code != 7 {
		t.Errorf("exit code %d", code)
	}
	// Steam did not run, so it is started silently.
	f.waitSteamCall("-silent")

	exe := filepath.Join(f.s.SteamDir(), "steamapps", "common", miseDir, miseExe)
	gc := f.gameCalls(miseExe)
	if len(gc) != 1 {
		t.Fatalf("game calls %+v", f.calls())
	}
	c := gc[0]
	if c.Argv[0] != exe || !slices.Equal(c.Argv[1:], []string{"-x", "a b"}) {
		t.Errorf("argv %q", c.Argv)
	}
	if c.Cwd != filepath.Dir(exe) {
		t.Errorf("cwd %q", c.Cwd)
	}
	id := strconv.Itoa(miseID)
	if c.Env["SteamAppId"] != id || c.Env["SteamGameId"] != id {
		t.Errorf("env %v", c.Env)
	}
	if !strings.HasSuffix(c.Env["CX_LIBVULKAN"], "/lib/libvulkan.1.dylib") {
		t.Errorf("no profile env: %v", c.Env)
	}
	// The fix of this game was synced before the start.
	if rev, ok := f.state().SteamAppliedRev(miseID, "mise"); !ok || rev != 1 {
		t.Errorf("fix not applied: %d %v", rev, ok)
	}
	// The running lock is free again (the fake Steam has ended).
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		unlock, err := f.s.D.Prefixes.LockIdle("steam")
		if err == nil {
			unlock()
			break
		}
		if time.Now().After(end) {
			t.Fatalf("running lock still held: %v", err)
		}
	}
}

func TestRunFixArgsWithoutUserArgs(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseArgsFix)
	f.resetLog()
	if _, err := f.s.Run(context.Background(), strconv.Itoa(miseID), nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	gc := f.gameCalls(miseExe)
	if len(gc) != 1 || !slices.Equal(gc[0].Argv[1:], []string{"-windowed"}) {
		t.Fatalf("game calls %+v", gc)
	}
}

func TestRunWhileSteamOpenDoesNotStartSteam(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.resetLog()
	// The Steam UI holds the open lock and the running lock.
	unlock, err := paths.TryLockFile(f.s.D.Layout.Prefix("steam") + ".steam-open.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	running, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer running()

	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(f.gameCalls(miseExe)) != 1 {
		t.Fatalf("calls %+v", f.calls())
	}
	time.Sleep(50 * time.Millisecond)
	if sc := f.steamCalls(); len(sc) != 0 {
		t.Errorf("a second Steam was started: %+v", sc)
	}
}

func TestRunAmbiguousName(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	addApp(t, lib, miseID, miseName, miseDir, 4, miseExe)
	addApp(t, lib, 32460, "Monkey Island 2 Special Edition", "MI2SE", 4, "MISE2.exe")
	addApp(t, lib, 32470, "Monkey Island 3", "MI3", 1026, "") // still downloading
	f.resetLog()
	_, err := f.s.Run(context.Background(), "monkey", nil)
	if !errors.Is(err, ui.ErrSteamAmbiguousGame) {
		t.Fatalf("err %v", err)
	}
	for _, s := range []string{"32360", miseName, "32460", "Monkey Island 2 Special Edition"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not name %q", err, s)
		}
	}
	if strings.Contains(err.Error(), "Monkey Island 3") {
		t.Errorf("error names a game that is not installed: %q", err)
	}
	if len(f.calls()) != 0 {
		t.Errorf("calls %+v", f.calls())
	}

	_, err = f.s.Run(context.Background(), "Half-Life", nil)
	if !errors.Is(err, ui.ErrSteamNoGame) {
		t.Fatalf("err %v", err)
	}
	_, err = f.s.Run(context.Background(), "32470", nil)
	if !errors.Is(err, ui.ErrSteamNoGame) {
		t.Fatalf("a game that is still downloading: err %v", err)
	}
}

func TestRunUnknownExeUsesApplaunch(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, "") // no exe in the folder
	f.resetLog()
	t.Setenv("FAKEWINE_EXE_EXIT", "3")
	code, err := f.s.Run(context.Background(), "Monkey", []string{"-x"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code != 3 {
		t.Errorf("exit code %d", code)
	}
	f.waitSteamCall("-applaunch", strconv.Itoa(miseID), "-x")
}

func TestRunAnticheatWarns(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", strings.Replace(miseArgsFix, "revision = 1\n", "revision = 1\nanticheat = \"eac\"\n", 1))
	f.out.Reset()
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	want := ui.MsgSteamAnticheat("eac")
	lines := strings.Split(f.out.String(), "\n")
	if len(lines) == 0 || lines[0] != want {
		t.Errorf("first line is not the warning %q:\n%s", want, f.out.String())
	}
}

// indexOf returns the position of the first logged call whose argv[0] has
// the base name, or -1.
func (f *fixture) indexOf(name string) int {
	for i, c := range f.calls() {
		if len(c.Argv) > 0 && filepath.Base(c.Argv[0]) == name {
			return i
		}
	}
	return -1
}

func TestRunWaitsForSteamReady(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.resetLog()
	t.Setenv("READY_AFTER", "3")
	t.Setenv("READY_COUNT", filepath.Join(t.TempDir(), "count"))
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	if n := len(f.gameCalls("reg.exe")); n != 3 {
		t.Errorf("%d ready checks, want 3", n)
	}
	// The game starts after the last check.
	calls := f.calls()
	last := -1
	for i, c := range calls {
		if c.Argv[0] == "reg.exe" {
			last = i
		}
	}
	if g := f.indexOf(miseExe); g < last {
		t.Errorf("game (call %d) started before Steam was ready (call %d)", g, last)
	}
	if strings.Contains(f.out.String(), "not ready") {
		t.Errorf("out %q", f.out.String())
	}
}

func TestRunSteamNeverReadyWarns(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.resetLog()
	t.Setenv("READY_AFTER", "1000000")
	t.Setenv("READY_COUNT", filepath.Join(t.TempDir(), "count"))
	f.s.ReadyWait = 100 * time.Millisecond
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	if !strings.Contains(f.out.String(), ui.MsgSteamNotReady(100*time.Millisecond)) {
		t.Errorf("no warning:\n%s", f.out.String())
	}
	if len(f.gameCalls(miseExe)) != 1 {
		t.Errorf("the game did not start: %+v", f.calls())
	}
}

func TestRunNoReadyCheckWhileSteamRuns(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.resetLog()
	running, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer running()
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if n := len(f.gameCalls("reg.exe")); n != 0 {
		t.Errorf("%d ready checks", n)
	}
}

func TestRunUsesConfigDefaults(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.resetLog()
	gfx := config.WineD3D
	f.s.D.Global.Defaults = config.Settings{
		Gfx:          &gfx,
		Env:          map[string]string{"CX_ACTIVE_GRAPHICS_BACKEND": "from-config"},
		Args:         []string{"-from-config"},
		DLLOverrides: map[string]string{"d3d11": "native"},
	}
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	gc := f.gameCalls(miseExe)
	if len(gc) != 1 {
		t.Fatalf("calls %+v", f.calls())
	}
	c := gc[0]
	if !slices.Equal(c.Argv[1:], []string{"-from-config"}) || c.Env["CX_ACTIVE_GRAPHICS_BACKEND"] != "from-config" {
		t.Errorf("argv %q env %v", c.Argv, c.Env)
	}
	// The profile owns the DLL overrides.
	if strings.Contains(c.Env["WINEDLLOVERRIDES"], "d3d11") {
		t.Errorf("overrides %q", c.Env["WINEDLLOVERRIDES"])
	}

	// Fix args replace the config args.
	f.writeFix("mise", miseArgsFix)
	f.resetLog()
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if gc := f.gameCalls(miseExe); len(gc) != 1 || !slices.Equal(gc[0].Argv[1:], []string{"-windowed"}) {
		t.Errorf("calls %+v", gc)
	}
}

func TestRunSilentSteamKeepsRunningLock(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	release := filepath.Join(t.TempDir(), "release")
	t.Setenv("RELEASE", release)
	t.Setenv("FAKEWINE_ON_RUN", onRun+`
case "$1" in
*steam.exe)
	if [ "$2" = -silent ]; then
		i=0
		while [ ! -e "$RELEASE" ] && [ $i -lt 200 ]; do sleep 0.025; i=$((i+1)); done
	fi
	;;
esac`)
	defer os.WriteFile(release, nil, 0o644) // never leave the fake Steam behind
	if _, err := f.s.Run(context.Background(), "Monkey", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	// The game has ended, but Steam still runs and holds the lock.
	if unlock, err := f.s.D.Prefixes.LockIdle("steam"); err == nil {
		unlock()
		t.Fatal("the running lock ended with the game")
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		unlock, err := f.s.D.Prefixes.LockIdle("steam")
		if err == nil {
			unlock()
			break
		}
		if time.Now().After(end) {
			t.Fatalf("running lock still held after Steam ended: %v", err)
		}
	}
}

// appinfoV40 builds a small appinfo.vdf (version 40) with one launch entry.
func appinfoV40(appid int, exe, args string) []byte {
	var kv bytes.Buffer
	open := func(k string) { kv.WriteByte(0); kv.WriteString(k); kv.WriteByte(0) }
	str := func(k, v string) {
		kv.WriteByte(1)
		kv.WriteString(k)
		kv.WriteByte(0)
		kv.WriteString(v)
		kv.WriteByte(0)
	}
	end := func() { kv.WriteByte(8) }
	open("appinfo")
	open("config")
	open("launch")
	open("0")
	str("executable", exe)
	str("arguments", args)
	str("type", "default")
	open("config")
	str("oslist", "windows")
	end() // config
	end() // 0
	end() // launch
	end() // config
	end() // appinfo
	end() // root

	le := func(b *bytes.Buffer, v uint32) { binary.Write(b, binary.LittleEndian, v) }
	var e bytes.Buffer
	le(&e, 2)                 // info state
	le(&e, 1700000000)        // last updated
	e.Write(make([]byte, 8))  // PICS token
	e.Write(make([]byte, 20)) // SHA-1
	le(&e, 1)                 // change number
	e.Write(make([]byte, 20)) // binary SHA-1
	e.Write(kv.Bytes())
	var out bytes.Buffer
	le(&out, 0x07564400|40)
	le(&out, 1) // universe
	le(&out, uint32(appid))
	le(&out, uint32(e.Len()))
	out.Write(e.Bytes())
	le(&out, 0) // end of the list
	return out.Bytes()
}

func TestRunAppinfoArgsFirst(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	mustWrite(t, filepath.Join(f.s.SteamDir(), "appcache", "appinfo.vdf"), appinfoV40(miseID, miseExe, `-lang "en us"`))
	f.resetLog()
	if _, err := f.s.Run(context.Background(), "Monkey", []string{"-x"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	f.waitSteamCall("-silent")
	gc := f.gameCalls(miseExe)
	if len(gc) != 1 || !slices.Equal(gc[0].Argv[1:], []string{"-lang", "en us", "-x"}) {
		t.Fatalf("calls %+v", gc)
	}
}

func TestRunScanErrorIsShown(t *testing.T) {
	f := newFixture(t)
	f.setup()
	mustWrite(t, filepath.Join(f.s.SteamDir(), "steamapps", "appmanifest_999.acf"), []byte("\"AppState\"\n{\n\t\"appid\" {"))
	_, err := f.s.Run(context.Background(), "999", nil)
	if err == nil || errors.Is(err, ui.ErrSteamNoGame) {
		t.Fatalf("err %v", err)
	}
}
