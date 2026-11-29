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

package steam_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
)

// buildPE builds a small Windows PE, like the peinfo tests do.
func buildPE(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not in PATH")
	}
	out := filepath.Join(t.TempDir(), "t.exe")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", out, "./testdata/hello")
	cmd.Dir = filepath.Join("..", "peinfo")
	cmd.Env = append(cmd.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// bigger returns pe plus n extra bytes. It is still a valid PE.
func bigger(pe []byte, n int) []byte {
	return append(append([]byte{}, pe...), make([]byte, n)...)
}

// gameApp makes a library with one app folder whose name has spaces and
// Unicode.
func gameApp(t *testing.T) steam.App {
	t.Helper()
	lib := filepath.Join(t.TempDir(), "Steam Library ä")
	app := steam.App{AppID: 32360, Name: "The Secret of Monkey Island™ Special Edition", InstallDir: "Monkey Island™ SE", Library: lib, Installed: true}
	if err := os.MkdirAll(app.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	return app
}

func helperFolder(t *testing.T, app steam.App) {
	t.Helper()
	pe := buildPE(t)
	d := app.Dir()
	writeBytes(t, filepath.Join(d, "Game.exe"), pe)
	writeBytes(t, filepath.Join(d, "unins000.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "UnityCrashHandler64.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "_CommonRedist", "vc_redist.x64.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "DirectX", "DXSETUP.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "CrashReportClient.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "junk.exe"), make([]byte, 4<<20)) // not a PE
	writeBytes(t, filepath.Join(d, "a", "b", "c", "d", "e", "deep.exe"), bigger(pe, 2<<20))
	writeBytes(t, filepath.Join(d, "readme.txt"), make([]byte, 8<<20))
}

func TestGameExeFallbackSkipsHelpers(t *testing.T) {
	app := gameApp(t)
	helperFolder(t, app)
	got, args, err := steam.GameExe(app, filepath.Join(t.TempDir(), "missing", "appinfo.vdf"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "Game.exe"); got != want || args != "" {
		t.Fatalf("got %q %q, want %q", got, args, want)
	}
}

// ueFolder writes the Unreal Engine layout. The shipping exe is the
// biggest PE, the crash reporter is bigger still but is a helper.
func ueFolder(t *testing.T, app steam.App, bootstrap bool) {
	t.Helper()
	pe := buildPE(t)
	d := app.Dir()
	writeBytes(t, filepath.Join(d, "MyGame", "Binaries", "Win64", "MyGame-Win64-Shipping.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(d, "Engine", "Binaries", "Win64", "CrashReportClient.exe"), bigger(pe, 2<<20))
	writeBytes(t, filepath.Join(d, "Engine", "Extras", "Redist", "en-us", "UEPrereqSetup_x64.exe"), bigger(pe, 3<<20))
	if bootstrap {
		writeBytes(t, filepath.Join(d, "MyGame.exe"), pe)
	}
}

func TestGameExeFallbackUnrealLayout(t *testing.T) {
	for _, bootstrap := range []bool{false, true} {
		app := gameApp(t)
		ueFolder(t, app, bootstrap)
		got, _, err := steam.GameExe(app, "")
		if err != nil {
			t.Fatal(err)
		}
		// The largest PE wins, so the shipping exe is picked even when the
		// small bootstrap exe exists in the game folder.
		if want := filepath.Join(app.Dir(), "MyGame", "Binaries", "Win64", "MyGame-Win64-Shipping.exe"); got != want {
			t.Fatalf("bootstrap %v: got %q, want %q", bootstrap, got, want)
		}
	}
}

func TestGameExeFallbackTooDeep(t *testing.T) {
	app := gameApp(t)
	pe := buildPE(t)
	writeBytes(t, filepath.Join(app.Dir(), "Small.exe"), pe)
	writeBytes(t, filepath.Join(app.Dir(), "a", "b", "c", "d", "ok.exe"), bigger(pe, 1<<20))
	writeBytes(t, filepath.Join(app.Dir(), "a", "b", "c", "d", "e", "deep.exe"), bigger(pe, 2<<20))
	got, _, err := steam.GameExe(app, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "a", "b", "c", "d", "ok.exe"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGameExeNextLaunchEntry(t *testing.T) {
	app := gameApp(t)
	helperFolder(t, app)
	writeBytes(t, filepath.Join(app.Dir(), "bin32", "Game32.exe"), []byte("x"))
	p := appinfoFile(t, 41, app.AppID, []steam.Launch{
		{Executable: `bin64\gone.exe`, Arguments: "-a", Type: "default", OSArch: "64"},
		{Executable: `..\escape.exe`, Arguments: "-b", Type: "default"},
		{Executable: `bin32\Game32.exe`, Arguments: "-c", Type: "default", OSArch: "32"},
		{Executable: "Game.exe", Arguments: "-d", Type: "option1"},
	})
	got, args, err := steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "bin32", "Game32.exe"); got != want || args != "-c" {
		t.Fatalf("got %q %q, want %q -c", got, args, want)
	}
}

func TestGameExeNothingFound(t *testing.T) {
	app := gameApp(t)
	writeBytes(t, filepath.Join(app.Dir(), "junk.exe"), []byte("MZ no"))
	if _, _, err := steam.GameExe(app, ""); err == nil {
		t.Fatal("expected an error")
	}
}

func appinfoFile(t *testing.T, version int, appid int, l []steam.Launch) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "appcache", "appinfo.vdf")
	writeBytes(t, p, writeAppinfo(t, version, map[int][]steam.Launch{appid: l, 10: {{Executable: "x.exe"}}}))
	return p
}

func TestGameExeFromAppinfo(t *testing.T) {
	app := gameApp(t)
	helperFolder(t, app)
	writeBytes(t, filepath.Join(app.Dir(), "bin", "MISE.exe"), []byte("not checked"))
	p := appinfoFile(t, 41, app.AppID, []steam.Launch{
		{Executable: "MISE.app", OSList: "macos"},
		{Executable: `bin\MISE.exe`, Arguments: "-fullscreen 1", OSList: "windows"},
	})
	got, args, err := steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "bin", "MISE.exe"); got != want || args != "-fullscreen 1" {
		t.Fatalf("got %q %q", got, args)
	}
}

func TestGameExeAppinfoFileMissingFallsBack(t *testing.T) {
	app := gameApp(t)
	helperFolder(t, app)
	p := appinfoFile(t, 40, app.AppID, []steam.Launch{{Executable: `bin\gone.exe`, Arguments: "-x"}})
	got, args, err := steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "Game.exe"); got != want || args != "" {
		t.Fatalf("got %q %q", got, args)
	}
}

// shard mirrors the shard index from the SteamAppInfo README.
func shard(appid uint32) uint32 {
	h := appid
	h ^= h >> 16
	h *= 0x85EBCA6B
	h ^= h >> 13
	h *= 0xC2B2AE35
	h ^= h >> 16
	return h & 0xFF
}

func TestGameExeShardFile(t *testing.T) {
	app := gameApp(t)
	writeBytes(t, filepath.Join(app.Dir(), "Real.exe"), []byte("x"))
	cache := filepath.Join(t.TempDir(), "appcache")
	data := writeAppinfo(t, 42, map[int][]steam.Launch{app.AppID: {{Executable: "Real.exe", Arguments: "-s"}}})
	writeBytes(t, filepath.Join(cache, "appinfo", fmt.Sprintf("appinfo_%02x.vdf", shard(uint32(app.AppID)))), data)
	got, args, err := steam.GameExe(app, filepath.Join(cache, "appinfo.vdf"))
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(app.Dir(), "Real.exe") || args != "-s" {
		t.Fatalf("got %q %q", got, args)
	}
}

func TestGameExeRejectsEscape(t *testing.T) {
	for _, exe := range []string{`..\..\x.exe`, `bin\..\..\x.exe`, `C:\x.exe`, `\x.exe`, "/x.exe", "c:x.exe"} {
		app := gameApp(t)
		helperFolder(t, app)
		// The escaped target exists, so only the check can stop it.
		writeBytes(t, filepath.Join(app.Library, "steamapps", "x.exe"), []byte("x"))
		writeBytes(t, filepath.Join(app.Dir(), "bin", "x.exe"), []byte("x"))
		p := appinfoFile(t, 41, app.AppID, []steam.Launch{{Executable: exe, Arguments: "-evil"}})
		got, args, err := steam.GameExe(app, p)
		if err != nil {
			t.Fatalf("%s: %v", exe, err)
		}
		if want := filepath.Join(app.Dir(), "Game.exe"); got != want || args != "" {
			t.Fatalf("%s: got %q %q, want the fallback", exe, got, args)
		}
	}
}

func TestGameExeInstallDirEscape(t *testing.T) {
	pe := buildPE(t)
	for _, dir := range []string{"../../outside", `..\..\outside`, "", "/abs"} {
		app := gameApp(t)
		app.InstallDir = dir
		writeBytes(t, filepath.Join(app.Library, "outside", "Game.exe"), pe)
		writeBytes(t, filepath.Join(filepath.Dir(app.Library), "outside", "Game.exe"), pe)
		if got, _, err := steam.GameExe(app, ""); err == nil {
			t.Fatalf("%q: expected an error, got %q", dir, got)
		}
	}
}

func TestGameExeSymlinkEscape(t *testing.T) {
	pe := buildPE(t)
	app := gameApp(t)
	outside := filepath.Join(t.TempDir(), "outside")
	writeBytes(t, filepath.Join(outside, "Game.exe"), pe)
	if err := os.Remove(app.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, app.Dir()); err != nil {
		t.Skip("no symlinks:", err)
	}
	if got, _, err := steam.GameExe(app, ""); err == nil {
		t.Fatalf("expected an error, got %q", got)
	}

	// A symlinked exe that points out of the library is not used either.
	app = gameApp(t)
	writeBytes(t, filepath.Join(app.Dir(), "Small.exe"), pe)
	if err := os.Symlink(filepath.Join(outside, "Game.exe"), filepath.Join(app.Dir(), "Big.exe")); err != nil {
		t.Fatal(err)
	}
	p := appinfoFile(t, 41, app.AppID, []steam.Launch{{Executable: "Big.exe"}})
	got, _, err := steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "Small.exe"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGameExeSymlinkInsideLibrary(t *testing.T) {
	pe := buildPE(t)
	// The game folder links to another folder of the same library.
	app := gameApp(t)
	other := filepath.Join(app.Library, "elsewhere", "Game")
	writeBytes(t, filepath.Join(other, "Game.exe"), pe)
	if err := os.Remove(app.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, app.Dir()); err != nil {
		t.Skip("no symlinks:", err)
	}
	if got, _, err := steam.GameExe(app, ""); err == nil {
		t.Fatalf("expected an error, got %q", got)
	}

	// An exe that links to a file of the library outside the game folder.
	app = gameApp(t)
	writeBytes(t, filepath.Join(app.Dir(), "Small.exe"), pe)
	writeBytes(t, filepath.Join(app.Library, "steamapps", "common", "Other", "Big.exe"), pe)
	if err := os.Symlink(filepath.Join(app.Library, "steamapps", "common", "Other", "Big.exe"), filepath.Join(app.Dir(), "Big.exe")); err != nil {
		t.Fatal(err)
	}
	p := appinfoFile(t, 41, app.AppID, []steam.Launch{{Executable: "Big.exe"}})
	got, _, err := steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "Small.exe"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// A link that stays inside the game folder is fine.
	writeBytes(t, filepath.Join(app.Dir(), "bin", "Real.exe"), []byte("x"))
	if err := os.Symlink(filepath.Join(app.Dir(), "bin", "Real.exe"), filepath.Join(app.Dir(), "Link.exe")); err != nil {
		t.Fatal(err)
	}
	p = appinfoFile(t, 41, app.AppID, []steam.Launch{{Executable: "Link.exe"}})
	got, _, err = steam.GameExe(app, p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(app.Dir(), "Link.exe"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGameExeAppinfoFIFO(t *testing.T) {
	app := gameApp(t)
	helperFolder(t, app)
	cache := filepath.Join(t.TempDir(), "appcache")
	if err := os.MkdirAll(filepath.Join(cache, "appinfo"), 0o755); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(cache, "appinfo.vdf")
	if err := mkfifo(fifo); err != nil {
		t.Skip("no FIFO:", err)
	}
	shardFifo := filepath.Join(cache, "appinfo", fmt.Sprintf("appinfo_%02x.vdf", shard(uint32(app.AppID))))
	if err := mkfifo(shardFifo); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{fifo, filepath.Join(cache, "gone.vdf")} {
		done := make(chan string, 1)
		go func() {
			got, _, _ := steam.GameExe(app, p)
			done <- got
		}()
		select {
		case got := <-done:
			if want := filepath.Join(app.Dir(), "Game.exe"); got != want {
				t.Fatalf("%s: got %q, want %q", p, got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: GameExe blocks on a FIFO", p)
		}
	}
}

func mkfifo(p string) error { return syscall.Mkfifo(p, 0o644) }
