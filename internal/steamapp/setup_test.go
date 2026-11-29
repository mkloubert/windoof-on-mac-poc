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
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func TestSetupInstallsSteam(t *testing.T) {
	f := newFixture(t)
	f.setup()

	if n := f.count("SteamSetup.exe", "/S"); n != 1 {
		t.Errorf("SteamSetup.exe /S ran %d times: %v", n, f.calls())
	}
	if n := f.count("winecfg", "-v", "win11"); n != 1 {
		t.Errorf("winecfg -v win11 ran %d times", n)
	}
	regs := f.regFiles()
	if len(regs) != 1 || !strings.Contains(regs[0], `[HKEY_CURRENT_USER\Software\Valve\Steam]`) || !strings.Contains(regs[0], `"WindoofTest"=dword:00000001`) {
		t.Errorf("registry imports: %q", regs)
	}
	st := f.state()
	if st.Kind != prefix.KindSteam || st.Name != "steam" {
		t.Errorf("kind %q name %q", st.Kind, st.Name)
	}
	if st.Profile != "steam" || len(st.ProfileComponents) != 3 || len(st.ProfileFilters) != 3 {
		t.Errorf("profile not pinned: %q %v %v", st.Profile, st.ProfileComponents, st.ProfileFilters)
	}
	if st.AppliedFixes[fixes.SteamFixID] != 1 || st.WindowsVersion != "win11" {
		t.Errorf("applied %v, windows %q", st.AppliedFixes, st.WindowsVersion)
	}
	if st.Components["dxmt"] != "0.6" || st.Components["dxvk"] != "2.5" || st.Components["kosmickrisp"] != "1.0" {
		t.Errorf("components %v", st.Components)
	}
	sys32 := filepath.Join(f.s.D.Layout.Prefix("steam"), "drive_c", "windows", "system32")
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d9.dll")); string(b) != "dxvk-d3d9" {
		t.Errorf("d3d9.dll: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(sys32, "d3d11.dll")); string(b) != "dxmt-d3d11" {
		t.Errorf("d3d11.dll: %q", b)
	}
	want := filepath.Join(f.s.D.Layout.Prefix("steam"), "drive_c", "Program Files (x86)", "Steam")
	if f.s.SteamDir() != want {
		t.Errorf("SteamDir %q", f.s.SteamDir())
	}
	// The setup copy is gone again.
	if m, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Prefix("steam"), ".windoof-tmp-*")); len(m) != 0 {
		t.Errorf("left over: %v", m)
	}
}

func TestSetupTwiceKeepsLibrary(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	addApp(t, lib, miseID, miseName, miseDir, 4, miseExe)
	save := filepath.Join(lib, "steamapps", "common", miseDir, "save ä.dat")
	mustWrite(t, save, []byte("my save"))

	f.setup()
	if n := f.count("SteamSetup.exe", "/S"); n != 2 {
		t.Errorf("SteamSetup.exe ran %d times", n)
	}
	if b, err := os.ReadFile(save); err != nil || string(b) != "my save" {
		t.Errorf("save: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(lib, "steamapps", "appmanifest_32360.acf")); err != nil {
		t.Errorf("manifest gone: %v", err)
	}
	// A repair imports the registry values again.
	if regs := f.regFiles(); len(regs) != 2 {
		t.Errorf("registry imports: %d", len(regs))
	}
	if st := f.state(); st.AppliedFixes[fixes.SteamFixID] != 1 || len(st.SteamChanges) != 0 {
		t.Errorf("state: %v %v", st.AppliedFixes, st.SteamChanges)
	}
}

func TestSetupNoIndexEntry(t *testing.T) {
	f := newFixture(t)
	f.idx.Steam = nil
	err := f.s.Setup(context.Background())
	if !errors.Is(err, ui.ErrSteamNoIndexEntry) {
		t.Fatalf("err %v", err)
	}
	if f.s.D.Prefixes.Exists("steam") {
		t.Error("prefix created")
	}
}

func TestSetupBadHashDoesNotRun(t *testing.T) {
	f := newFixture(t)
	f.idx.Steam.SetupSHA256 = strings.Repeat("0", 64)
	if err := f.s.Setup(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if n := f.count("SteamSetup.exe", "/S"); n != 0 {
		t.Errorf("SteamSetup.exe ran %d times", n)
	}
}

func TestSetupFailsWithoutSteamExe(t *testing.T) {
	f := newFixture(t)
	t.Setenv("FAKEWINE_ON_RUN", "")
	err := f.s.Setup(context.Background())
	if !errors.Is(err, ui.ErrSteamSetupNoExe) {
		t.Fatalf("err %v", err)
	}
}

func TestSetupRefusesOtherPrefixKind(t *testing.T) {
	f := newFixture(t)
	rt, err := f.s.D.Runtimes.Ensure(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.D.Prefixes.Create(context.Background(), "steam", "auto", rt, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Setup(context.Background()); !errors.Is(err, ui.ErrNotSteamPrefix) {
		t.Fatalf("err %v", err)
	}
	if n := f.count("SteamSetup.exe", "/S"); n != 0 {
		t.Errorf("SteamSetup.exe ran %d times", n)
	}
}

func TestSetupRefusesWhileRunning(t *testing.T) {
	f := newFixture(t)
	f.setup()
	release, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := f.s.Setup(context.Background()); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("err %v", err)
	}
}

// A prefix folder without prefix.json is normally deleted and created
// again. With a Steam library inside, setup refuses instead.
func TestSetupKeepsLibraryWithoutState(t *testing.T) {
	f := newFixture(t)
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, "")
	err := f.s.Setup(context.Background())
	if err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(filepath.Join(f.s.SteamDir(), "steamapps", "appmanifest_32360.acf")); err != nil {
		t.Errorf("library deleted: %v", err)
	}
	if n := len(f.calls()); n != 0 {
		t.Errorf("wine ran %d times", n)
	}
}

// A new prefix gets the default runtime of the index, not the config's
// default_runtime.
func TestSetupUsesIndexDefaultRuntime(t *testing.T) {
	f := newFixture(t)
	m := serveRuntime(t, "idx-rt")
	m.Default = true
	f.idx.Runtimes = append(f.idx.Runtimes, m)
	f.setup()
	if st := f.state(); st.RuntimeID != "idx-rt" {
		t.Errorf("runtime %q", st.RuntimeID)
	}
	// An existing prefix keeps its runtime, also when the index default
	// changes later.
	f.idx.Runtimes[len(f.idx.Runtimes)-1].Default = false
	f.setup()
	if st := f.state(); st.RuntimeID != "idx-rt" {
		t.Errorf("runtime after repair %q", st.RuntimeID)
	}
}

func TestSetupDoesNotWaitForeverForInstaller(t *testing.T) {
	f := newFixture(t)
	// The installer leaves a program running: `wineserver -w` after it
	// does not end.
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && [ -f "$WINEPREFIX/drive_c/Program Files (x86)/Steam/steam.exe" ] && sleep 3`)
	f.s.SetupWait = 100 * time.Millisecond
	start := time.Now()
	f.setup()
	if time.Since(start) > 2500*time.Millisecond {
		t.Error("setup did not stop waiting")
	}
	if !strings.Contains(f.out.String(), ui.MsgSteamSetupWaitTimeout(100*time.Millisecond)) {
		t.Errorf("no note in\n%s", f.out.String())
	}
	st := f.state()
	if rev, ok := st.SteamAppliedRev(0, fixes.SteamFixID); !ok || rev != 1 || st.WindowsVersion != "win11" {
		t.Errorf("state %+v", st)
	}
}
