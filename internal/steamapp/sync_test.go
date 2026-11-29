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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const portalFix = `id = "portal"
revision = 1
[match]
steam_appid = 400
[[registry]]
key = 'HKEY_CURRENT_USER\Software\Valve\Portal'
name = "Test"
type = "REG_DWORD"
value = "1"
`

func (f *fixture) sync() []steamapp.GameStatus {
	f.t.Helper()
	got, err := f.s.Sync(context.Background())
	if err != nil {
		f.t.Fatalf("sync: %v", err)
	}
	return got
}

// regsWith returns how many imported .reg files contain s.
func (f *fixture) regsWith(s string) int {
	n := 0
	for _, r := range f.regFiles() {
		if strings.Contains(r, s) {
			n++
		}
	}
	return n
}

func TestSyncAppliesFixByAppID(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	addApp(t, lib, miseID, miseName, miseDir, 4, miseExe)
	addApp(t, lib, 400, "Portal", "Portal", 1026, "portal.exe") // still downloading
	f.writeFix("mise", miseFix(1))
	f.writeFix("portal", portalFix)

	got := f.sync()
	if len(got) != 1 {
		t.Fatalf("statuses %+v", got)
	}
	g := got[0]
	if g.App.AppID != miseID || g.App.Name != miseName || g.FixID != "mise" || g.NeedsRun || g.Anticheat != "" {
		t.Errorf("status %+v", g)
	}
	if g.Exe != filepath.Join(lib, "steamapps", "common", miseDir, miseExe) {
		t.Errorf("exe %q", g.Exe)
	}
	if n := f.regsWith(`[HKEY_CURRENT_USER\Software\Wine\AppDefaults\MISE.exe]`); n != 1 {
		t.Errorf("AppDefaults imports: %d %q", n, f.regFiles())
	}
	if n := f.regsWith(`"Version"="winxp"`); n != 1 {
		t.Errorf("version imports: %d", n)
	}
	if n := f.regsWith(`LucasArts\MISE`); n != 1 {
		t.Errorf("fix registry imports: %d", n)
	}
	if n := f.regsWith(`Valve\Portal`); n != 0 {
		t.Errorf("fix of a downloading game was applied")
	}
	st := f.state()
	if st.SteamApplied[miseID]["mise"] != 1 || st.SteamApplied[400]["portal"] != 0 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
	// The whole prefix keeps win11.
	if st.WindowsVersion != "win11" {
		t.Errorf("windows version %q", st.WindowsVersion)
	}
	if len(st.SteamChanges) != 0 {
		t.Errorf("changes %v", st.SteamChanges)
	}

	// The same revision is not applied again.
	before := len(f.regFiles())
	f.sync()
	if n := len(f.regFiles()); n != before {
		t.Errorf("second sync imported %d files", n-before)
	}

	// Portal finished downloading: now its fix is applied.
	addApp(t, lib, 400, "Portal", "Portal", 4, "portal.exe")
	if got := f.sync(); len(got) != 2 {
		t.Errorf("statuses %+v", got)
	}
	if n := f.regsWith(`Valve\Portal`); n != 1 {
		t.Errorf("portal imports: %d", n)
	}
}

func TestSyncNewRevisionAuto(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))
	f.sync()
	if n := f.count("-w"); n == 0 {
		t.Fatal("setup did not wait for the wineserver")
	}
	flushes := f.count("-w")

	f.writeFix("mise", miseFix(2))
	f.idx.Steam.Revision = 2
	f.idx.Steam.WindowsVersion = "win10"
	f.sync()

	st := f.state()
	if st.SteamApplied[miseID]["mise"] != 2 || st.AppliedFixes[fixes.SteamFixID] != 2 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
	if st.WindowsVersion != "win10" || f.count("winecfg", "-v", "win10") == 0 {
		t.Errorf("windows version %q", st.WindowsVersion)
	}
	if n := f.regsWith(`"Fullscreen"=dword:00000002`); n != 1 {
		t.Errorf("new revision imports: %d", n)
	}
	if n := f.regsWith(`"WindoofTest"=dword:00000001`); n != 2 {
		t.Errorf("steam registry imports: %d", n)
	}
	var mise bool
	for _, c := range st.SteamChanges {
		if c.AppID == miseID && c.FixID == "mise" && c.From == 1 && c.To == 2 && !c.At.IsZero() {
			mise = true
		}
	}
	if !mise {
		t.Errorf("changes %+v", st.SteamChanges)
	}
	// The registry was flushed before the backups (Steam does not run).
	if f.count("-w") <= flushes {
		t.Error("no wineserver -w before the backup")
	}
	backups, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Prefix("steam"), ".windoof-backup", "*", "backup.json"))
	if len(backups) == 0 {
		t.Fatal("no backup")
	}
	changes, err := f.s.Changes()
	if err != nil || len(changes) != len(st.SteamChanges) {
		t.Errorf("Changes: %v %v", changes, err)
	}

	// `upgrade steam --rollback` restores the state before the last backup.
	if err := f.s.D.Prefixes.Rollback("steam"); err != nil {
		t.Fatal(err)
	}
	if st := f.state(); st.SteamApplied[miseID]["mise"] != 1 {
		t.Errorf("after rollback: %v", st.SteamApplied)
	}
}

func TestSyncNoFlushWhileSteamRuns(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))
	f.sync()
	release, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	flushes := f.count("-w")
	f.writeFix("mise", miseFix(2))
	f.sync()
	if f.count("-w") != flushes {
		t.Error("wineserver -w while Steam runs")
	}
	if st := f.state(); st.SteamApplied[miseID]["mise"] != 2 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
}

func TestSyncSecondLibrary(t *testing.T) {
	f := newFixture(t)
	f.setup()
	second := filepath.Join(t.TempDir(), "Spiele ä", "SteamLibrary")
	if err := os.MkdirAll(second, 0o755); err != nil {
		t.Fatal(err)
	}
	dos := filepath.Join(f.s.D.Layout.Prefix("steam"), "dosdevices")
	if err := os.MkdirAll(dos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(second), filepath.Join(dos, "d:")); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(f.s.SteamDir(), "steamapps", "libraryfolders.vdf"), []byte(`"libraryfolders"
{
	"0" { "path" "C:\\Program Files (x86)\\Steam" }
	"1" { "path" "D:\\SteamLibrary" }
}
`))
	addApp(t, second, miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))

	got := f.sync()
	if len(got) != 1 || got[0].FixID != "mise" || !strings.HasPrefix(got[0].Exe, filepath.Join(f.s.D.Layout.Prefix("steam"), "dosdevices", "d:")) {
		t.Fatalf("statuses %+v", got)
	}
	if st := f.state(); st.SteamApplied[miseID]["mise"] != 1 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
}

func TestSyncBadAppDoesNotStopOthers(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	// No exe: the per-program Windows version cannot be set.
	addApp(t, lib, miseID, miseName, miseDir, 4, "")
	addApp(t, lib, 400, "Portal", "Portal", 4, "portal.exe")
	f.writeFix("mise", miseFix(1))
	f.writeFix("portal", portalFix)

	got := f.sync()
	if len(got) != 2 {
		t.Fatalf("statuses %+v", got)
	}
	st := f.state()
	if st.SteamApplied[miseID]["mise"] != 0 || st.SteamApplied[400]["portal"] != 1 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
	logs, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Logs("steam"), "*.log"))
	found := false
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), "mise") {
			found = true
		}
	}
	if !found {
		t.Errorf("error not in the logs %v", logs)
	}

	// A watcher poll does not try the failed fix again; a sync does.
	imports := len(f.regFiles())
	if _, err := f.s.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.regFiles()) != imports {
		t.Error("poll tried the failed fix again")
	}
	addApp(t, lib, miseID, miseName, miseDir, 4, miseExe)
	if _, err := f.s.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := f.state(); st.SteamApplied[miseID]["mise"] != 0 {
		t.Error("poll applied the failed fix")
	}
	f.sync()
	if st := f.state(); st.SteamApplied[miseID]["mise"] != 1 {
		t.Errorf("sync did not retry: %v", st.SteamApplied)
	}
}

func TestSyncNotInstalled(t *testing.T) {
	f := newFixture(t)
	if _, err := f.s.Sync(context.Background()); !errors.Is(err, ui.ErrSteamNotInstalled) {
		t.Errorf("sync: %v", err)
	}
	if _, err := f.s.List(context.Background()); !errors.Is(err, ui.ErrSteamNotInstalled) {
		t.Errorf("list: %v", err)
	}
}

type fileInfo struct {
	size int64
	mod  int64
}

func snapshot(t *testing.T, root string) map[string]fileInfo {
	t.Helper()
	out := map[string]fileInfo{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out[p] = fileInfo{fi.Size(), fi.ModTime().UnixNano()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestListNoWrites(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	addApp(t, lib, miseID, miseName, miseDir, 4, miseExe)
	addApp(t, lib, 400, "Portal", "Portal", 4, "portal.exe")
	addApp(t, lib, 500, "Downloading", "Downloading", 2, "dl.exe")
	f.writeFix("mise", miseFix(1))
	f.writeFix("portal", "anticheat = \"eac\"\n"+portalFix+"[settings.env]\nDXVK_HUD = \"1\"\n")

	before := snapshot(t, f.s.D.Layout.Root)
	calls := len(f.calls())
	got, err := f.s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("statuses %+v", got)
	}
	byID := map[int]steamapp.GameStatus{}
	for _, g := range got {
		byID[g.App.AppID] = g
	}
	if g := byID[400]; g.FixID != "portal" || !g.NeedsRun || g.Anticheat != "eac" {
		t.Errorf("portal %+v", g)
	}
	if g := byID[miseID]; g.FixID != "mise" || g.NeedsRun || !strings.HasSuffix(g.Exe, miseExe) {
		t.Errorf("mise %+v", g)
	}
	after := snapshot(t, f.s.D.Layout.Root)
	if len(before) != len(after) {
		t.Errorf("files: %d before, %d after", len(before), len(after))
	}
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Errorf("changed: %s", p)
		}
	}
	if n := len(f.calls()); n != calls {
		t.Errorf("list ran wine %d times", n-calls)
	}
	if st := f.state(); len(st.AppliedFixes) != 1 || len(st.SteamApplied) != 0 {
		t.Errorf("applied %v %v", st.AppliedFixes, st.SteamApplied)
	}
}

// One fix that matches two games by SHA-256 is applied for each game, with
// the per-program values of each game's own exe.
func TestSyncOneFixTwoGames(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	addApp(t, lib, 1001, "Game A", "Game A", 4, "GameA.exe")
	addApp(t, lib, 1002, "Game B ä", "Game B ä", 4, "GameB.exe")
	sum := sha256.Sum256(pe(t))
	f.writeFix("shared", fmt.Sprintf("id = \"shared\"\nrevision = 1\n[match]\nsha256 = [%q]\n[settings]\nwindows_version = \"win7\"\n", hex.EncodeToString(sum[:])))

	got := f.sync()
	if len(got) != 2 || got[0].FixID != "shared" || got[1].FixID != "shared" {
		t.Fatalf("statuses %+v", got)
	}
	for _, exe := range []string{"GameA.exe", "GameB.exe"} {
		if n := f.regsWith(`[HKEY_CURRENT_USER\Software\Wine\AppDefaults\` + exe + `]`); n != 1 {
			t.Errorf("%s: %d imports", exe, n)
		}
	}
	st := f.state()
	if st.SteamApplied[1001]["shared"] != 1 || st.SteamApplied[1002]["shared"] != 1 {
		t.Errorf("applied %v", st.SteamApplied)
	}
	if _, ok := st.AppliedFixes["shared"]; ok {
		t.Errorf("recorded for the prefix: %v", st.AppliedFixes)
	}
	// Nothing is applied again.
	n := len(f.regFiles())
	f.sync()
	if len(f.regFiles()) != n {
		t.Error("applied again")
	}
}

// miseSetting is miseFix with one more line in [settings].
func miseSetting(rev int, line string) string {
	return strings.Replace(miseFix(rev), "[settings]\n", "[settings]\n"+line+"\n", 1)
}

// serveDep adds a dependency verb to the index of f.
func (f *fixture) serveDep(verb string) {
	f.t.Helper()
	data := []byte("MZ fake " + verb)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	f.t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	f.idx.DepList = append(f.idx.DepList, index.DepManifest{Verb: verb, URL: srv.URL + "/" + verb + ".exe", SHA256: hex.EncodeToString(sum[:]), Kind: "exe"})
}

func TestSyncDepsDoNotWaitForSteam(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.serveDep("d3dx9")
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseSetting(1, `deps = ["d3dx9"]`))
	// Steam runs: `wineserver -w` after the install would wait until it ends.
	release, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 3`)
	f.s.FlushWait = 100 * time.Millisecond
	start := time.Now()
	f.sync()
	if time.Since(start) > 2500*time.Millisecond {
		t.Error("sync waited for Steam")
	}
	st := f.state()
	if rev, _ := st.SteamAppliedRev(miseID, "mise"); rev != 1 || !slices.Contains(st.Deps, "d3dx9") {
		t.Errorf("applied %v deps %v", st.SteamApplied, st.Deps)
	}
}

func TestSyncDepsWaitWhenIdle(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.serveDep("d3dx9")
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseSetting(1, `deps = ["d3dx9"]`))
	// Nothing runs: the install waits for all its Wine programs, as before.
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 0.5`)
	f.s.FlushWait = 50 * time.Millisecond
	start := time.Now()
	f.sync()
	if time.Since(start) < 500*time.Millisecond {
		t.Error("sync did not wait for the installer")
	}
	if st := f.state(); !slices.Contains(st.Deps, "d3dx9") {
		t.Errorf("deps %v", st.Deps)
	}
}

func TestSyncRollbackHoldsFix(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))
	f.sync()
	f.writeFix("mise", miseFix(2))
	f.sync()
	if err := f.s.D.Prefixes.Rollback("steam"); err != nil {
		t.Fatal(err)
	}
	// The next sync does not apply the undone revision again.
	f.sync()
	if rev, _ := f.state().SteamAppliedRev(miseID, "mise"); rev != 1 {
		t.Errorf("rev after rollback and sync %d", rev)
	}
	if n := f.regsWith(`"Fullscreen"=dword:00000002`); n != 1 {
		t.Errorf("revision 2 imports: %d", n)
	}
	list, err := f.s.List(context.Background())
	if err != nil || len(list) != 1 || list[0].Held != 2 || list[0].Applied != 1 || list[0].FixRev != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	// A newer revision in the index is applied and clears the hold.
	f.writeFix("mise", miseFix(3))
	f.sync()
	st := f.state()
	if rev, _ := st.SteamAppliedRev(miseID, "mise"); rev != 3 || st.SteamHeld != nil {
		t.Errorf("rev %d held %+v", rev, st.SteamHeld)
	}
	if list, _ := f.s.List(context.Background()); len(list) != 1 || list[0].Held != 0 || list[0].Applied != 3 {
		t.Errorf("list %+v", list)
	}
}

func TestSyncD3DMetalFix(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	addApp(t, f.s.SteamDir(), 400, "Portal", "Portal", 4, "portal.exe")
	f.writeFix("mise", miseSetting(1, `gfx = "d3dmetal"`))
	f.writeFix("portal", strings.Replace(portalFix, "[[registry]]", "[settings]\ngfx = \"vulkan\"\n[[registry]]", 1))
	list, err := f.s.List(context.Background())
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	for _, g := range list {
		if g.NeedsRun {
			t.Errorf("%d needs windoof steam run", g.App.AppID)
		}
		if g.D3DMetal != (g.App.AppID == miseID) {
			t.Errorf("%d: d3dmetal %v", g.App.AppID, g.D3DMetal)
		}
	}
	warn := ui.MsgSteamD3DMetalWarn(miseID, miseName, "mise")
	f.out.Reset()
	f.sync()
	if n := strings.Count(f.out.String(), warn); n != 1 {
		t.Errorf("%d warnings in\n%s", n, f.out.String())
	}
	// The watcher does not repeat it.
	f.out.Reset()
	if _, err := f.s.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.out.String(), warn) {
		t.Errorf("poll warned:\n%s", f.out.String())
	}
}

func TestListHashesOnlyWithoutAppIDFix(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	addApp(t, f.s.SteamDir(), 400, "Portal", "Portal", 4, "portal.exe")
	f.writeFix("mise", miseFix(1))
	// A fix by exe name: games without an AppID fix need their exe data.
	f.writeFix("byname", "id = \"byname\"\n[match]\nexe = \"other.exe\"\n")
	list, err := f.s.List(context.Background())
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	mise := filepath.Join(f.s.SteamDir(), "steamapps", "common", miseDir, miseExe)
	portal := filepath.Join(f.s.SteamDir(), "steamapps", "common", "Portal", "portal.exe")
	if steamapp.ExeHashed(mise) {
		t.Error("exe with an AppID fix was hashed")
	}
	if !steamapp.ExeHashed(portal) {
		t.Error("exe without an AppID fix was not hashed")
	}
}

func TestGameExeIsCached(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), 400, "Portal", "Portal", 4, "portal.exe")
	exeOf := func() string {
		t.Helper()
		list, err := f.s.List(context.Background())
		if err != nil || len(list) != 1 {
			t.Fatalf("list %+v %v", list, err)
		}
		return filepath.Base(list[0].Exe)
	}
	if got := exeOf(); got != "portal.exe" {
		t.Fatalf("exe %q", got)
	}
	// A bigger exe would win, but the manifest did not change: the cached
	// result is used.
	dir := filepath.Join(f.s.SteamDir(), "steamapps", "common", "Portal")
	mustWrite(t, filepath.Join(dir, "big.exe"), append(pe(t), make([]byte, 4096)...))
	if got := exeOf(); got != "portal.exe" {
		t.Errorf("exe %q, want the cached one", got)
	}
	// Steam writes the manifest again (an update): the exe is looked up again.
	manifest := filepath.Join(f.s.SteamDir(), "steamapps", "appmanifest_400.acf")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(manifest, later, later); err != nil {
		t.Fatal(err)
	}
	if got := exeOf(); got != "big.exe" {
		t.Errorf("exe %q after the manifest changed", got)
	}
}
