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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

const monkeyExe = "The Secret of Monkey Island™ Special Edition.exe"

func steamFix(rev int) fixes.Entry {
	win := "win7"
	gfx := config.WineD3D
	return fixes.Entry{
		ID: "monkey", Revision: rev,
		Match: fixes.Match{Exe: monkeyExe}, // no steam_appid: the AppID comes from the caller
		Settings: config.Settings{
			WindowsVersion: &win,
			Gfx:            &gfx,
			DLLOverrides:   map[string]string{"d3dx9_43": "native,builtin", "dxgi": "native"},
		},
		Registry: []fixes.RegValue{{Key: `HKEY_CURRENT_USER\Software\T`, Name: "n", Type: "REG_SZ", Value: "v"}},
	}
}

// steamSetup returns a manager with a saved steam prefix and a wine env for it.
func steamSetup(t *testing.T) (prefix.Manager, *prefix.State, wine.Env, string, string) {
	t.Helper()
	m, _, log := setup(t)
	regDir := filepath.Join(t.TempDir(), "reg")
	t.Setenv("FAKEWINE_REG_DIR", regDir)
	rt := testutil.FakeRuntime(t, t.TempDir())
	st := &prefix.State{Name: "steam", Kind: prefix.KindSteam}
	dir := m.Layout.Prefix("steam")
	mustWrite(t, filepath.Join(dir, "user.reg"), "old user.reg\n")
	if err := m.Save(*st); err != nil {
		t.Fatal(err)
	}
	return m, st, wine.Env{Runtime: rt, Prefix: dir}, log, regDir
}

func readRegCopies(t *testing.T, regDir string) []string {
	t.Helper()
	ents, err := os.ReadDir(regDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(regDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, decodeReg(t, b))
	}
	return out
}

func TestApplyStatefulAutoNewRevision(t *testing.T) {
	m, st, w, log, regDir := steamSetup(t)
	ctx := context.Background()

	changed, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(1), 32360, monkeyExe, w, nil)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if st.SteamApplied[32360]["monkey"] != 1 {
		t.Errorf("applied %v", st.SteamApplied)
	}
	if len(st.SteamChanges) != 0 {
		t.Errorf("first apply recorded a change: %+v", st.SteamChanges)
	}
	if st.WindowsVersion != "" {
		t.Errorf("prefix-wide windows version set: %q", st.WindowsVersion)
	}
	if b, _ := filepath.Glob(filepath.Join(w.Prefix, ".windoof-backup", "*")); len(b) != 0 {
		t.Errorf("backup on first apply: %v", b)
	}
	if err := m.Save(*st); err != nil {
		t.Fatal(err)
	}

	changed, err = prefix.ApplyStatefulAuto(ctx, m, st, steamFix(2), 32360, monkeyExe, w, nil)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if st.SteamApplied[32360]["monkey"] != 2 {
		t.Errorf("applied %v", st.SteamApplied)
	}
	want := prefix.SteamChange{AppID: 32360, FixID: "monkey", From: 1, To: 2, At: time.Unix(1000, 0).UTC()}
	if len(st.SteamChanges) != 1 || st.SteamChanges[0] != want {
		t.Errorf("changes %+v", st.SteamChanges)
	}
	backups, _ := filepath.Glob(filepath.Join(w.Prefix, ".windoof-backup", "*", "backup.json"))
	if len(backups) != 1 {
		t.Fatalf("backups %v", backups)
	}
	saved, err := os.ReadFile(filepath.Join(filepath.Dir(backups[0]), "prefix.json"))
	if err != nil || !strings.Contains(string(saved), `"monkey": 1`) {
		t.Errorf("backup state %s %v", saved, err)
	}

	for _, c := range testutil.ReadWineLog(t, log) {
		if c.Argv[0] == "winecfg" {
			t.Errorf("winecfg was called: %v", c.Argv)
		}
	}
	regs := readRegCopies(t, regDir)
	if len(regs) != 2 {
		t.Fatalf("regedit imports: %d", len(regs))
	}
	key := `[HKEY_CURRENT_USER\Software\Wine\AppDefaults\` + monkeyExe
	for _, r := range regs {
		for _, s := range []string{
			"Windows Registry Editor Version 5.00\r\n",
			"[HKEY_CURRENT_USER\\Software\\T]\r\n\"n\"=\"v\"\r\n",
			key + "]\r\n\"Version\"=\"win7\"\r\n",
			key + "\\DllOverrides]\r\n",
			"\"d3d8\"=\"builtin\"\r\n",
			"\"d3d9\"=\"builtin\"\r\n",
			"\"d3d10core\"=\"builtin\"\r\n",
			"\"d3d11\"=\"builtin\"\r\n",
			"\"d3dx9_43\"=\"native,builtin\"\r\n",
			"\"dxgi\"=\"native\"\r\n", // the fix's own override wins over gfx
		} {
			if !strings.Contains(r, s) {
				t.Errorf("missing %q in\n%s", s, r)
			}
		}
	}
}

func TestApplyStatefulAutoSameRevisionNoop(t *testing.T) {
	m, st, w, log, _ := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(2), 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	n := len(testutil.ReadWineLog(t, log))
	for _, rev := range []int{2, 1} {
		changed, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(rev), 32360, monkeyExe, w, nil)
		if err != nil || changed {
			t.Fatalf("rev %d: %v %v", rev, changed, err)
		}
	}
	if got := len(testutil.ReadWineLog(t, log)); got != n {
		t.Errorf("wine called %d more times", got-n)
	}
	if b, _ := filepath.Glob(filepath.Join(w.Prefix, ".windoof-backup", "*")); len(b) != 0 {
		t.Errorf("backup made: %v", b)
	}
	if st.SteamApplied[32360]["monkey"] != 2 || len(st.SteamChanges) != 0 {
		t.Errorf("state %+v", st)
	}
}

func TestApplyStatefulAutoDepsAndChecks(t *testing.T) {
	m, st, w, log, _ := steamSetup(t)
	ctx := context.Background()
	e := fixes.Entry{ID: "d", Revision: 1, Match: fixes.Match{SteamAppID: 7}, Settings: config.Settings{Deps: []string{"vcrun2022"}}}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, e, 9, "g.exe", w, nil); err == nil {
		t.Error("nil installer accepted")
	}
	f := &fakeDeps{}
	changed, err := prefix.ApplyStatefulAuto(ctx, m, st, e, 9, "", w, f)
	if err != nil || !changed || len(f.verbs) != 1 || st.SteamApplied[9]["d"] != 1 {
		t.Errorf("deps: %v %v %v %v", changed, err, f.verbs, st.SteamApplied)
	}
	// A per-program setting with a bad exe name fails before wine runs.
	bad := steamFix(1)
	bad.ID = "bad"
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, bad, 32360, `..\x.exe`, w, nil); err == nil {
		t.Error("bad exe accepted")
	}
	if fileExists(log) {
		t.Error("wine was called")
	}
	if _, ok := st.SteamApplied[32360]["bad"]; ok {
		t.Error("bad fix recorded")
	}
}

func TestSteamChangesKeepsNewest(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	for rev := 1; rev <= 25; rev++ {
		e := fixes.Entry{ID: "r", Revision: rev, Match: fixes.Match{SteamAppID: 9}}
		if _, err := prefix.ApplyStatefulAuto(ctx, m, st, e, 9, "g.exe", w, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.SteamChanges) != 20 {
		t.Fatalf("kept %d", len(st.SteamChanges))
	}
	if st.SteamChanges[0].To != 6 || st.SteamChanges[19].To != 25 {
		t.Errorf("first %+v last %+v", st.SteamChanges[0], st.SteamChanges[19])
	}
}

func TestApplyStatefulUnchanged(t *testing.T) {
	// ApplyStateful still leaves newer revisions pending and sets the
	// Windows version prefix-wide.
	_, st, w, log, _ := steamSetup(t)
	pending, err := prefix.ApplyStateful(context.Background(), st, steamFix(1), w, nil)
	if err != nil || pending || st.WindowsVersion != "win7" {
		t.Fatal(pending, err, st.WindowsVersion)
	}
	n := len(testutil.ReadWineLog(t, log))
	pending, err = prefix.ApplyStateful(context.Background(), st, steamFix(2), w, nil)
	if err != nil || !pending || st.AppliedFixes["monkey"] != 1 || len(testutil.ReadWineLog(t, log)) != n {
		t.Errorf("pending %v err %v state %+v", pending, err, st)
	}
}

func TestApplyStatefulAutoRevisionZeroOnce(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	e := fixes.Entry{ID: "z", Match: fixes.Match{Exe: "g.exe"}, Settings: config.Settings{Deps: []string{"vcrun2022"}}}
	f := &fakeDeps{}
	if changed, err := prefix.ApplyStatefulAuto(ctx, m, st, e, 5, "g.exe", w, f); err != nil || !changed {
		t.Fatal(changed, err)
	}
	changed, err := prefix.ApplyStatefulAuto(ctx, m, st, e, 5, "g.exe", w, f)
	if err != nil || changed {
		t.Fatalf("second apply: %v %v", changed, err)
	}
	if len(f.verbs) != 1 || len(st.SteamChanges) != 0 {
		t.Errorf("verbs %v changes %+v", f.verbs, st.SteamChanges)
	}
	if b, _ := filepath.Glob(filepath.Join(w.Prefix, ".windoof-backup", "*")); len(b) != 0 {
		t.Errorf("backup made: %v", b)
	}
}

func TestApplyStatefulAutoFailedApply(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(1), 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKEWINE_EXIT", "1")
	changed, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(2), 32360, monkeyExe, w, nil)
	if err == nil || changed {
		t.Fatalf("want error: %v %v", changed, err)
	}
	if b, _ := filepath.Glob(filepath.Join(w.Prefix, ".windoof-backup", "*", "backup.json")); len(b) != 1 {
		t.Errorf("backups %v", b)
	}
	if st.SteamApplied[32360]["monkey"] != 1 || len(st.SteamChanges) != 0 {
		t.Errorf("state %+v", st)
	}
}

// One fix that matches two games is applied for each game, and appid 0
// (the prefix itself) uses AppliedFixes.
func TestApplyStatefulAutoPerApp(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	e := steamFix(1)
	for _, app := range []struct {
		id  int
		exe string
	}{{32360, "a.exe"}, {32361, "b.exe"}} {
		changed, err := prefix.ApplyStatefulAuto(ctx, m, st, e, app.id, app.exe, w, nil)
		if err != nil || !changed {
			t.Fatalf("app %d: %v %v", app.id, changed, err)
		}
	}
	if st.SteamApplied[32360]["monkey"] != 1 || st.SteamApplied[32361]["monkey"] != 1 {
		t.Errorf("applied %v", st.SteamApplied)
	}
	if _, ok := st.AppliedFixes["monkey"]; ok {
		t.Errorf("recorded for the prefix: %v", st.AppliedFixes)
	}
	own := fixes.Entry{ID: "own", Revision: 3}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, own, 0, "", w, nil); err != nil {
		t.Fatal(err)
	}
	if st.AppliedFixes["own"] != 3 || len(st.SteamApplied) != 2 {
		t.Errorf("appid 0: %v %v", st.AppliedFixes, st.SteamApplied)
	}
	if rev, ok := st.SteamAppliedRev(32361, "monkey"); !ok || rev != 1 {
		t.Errorf("SteamAppliedRev %d %v", rev, ok)
	}
}

func TestApplyStatefulAutoDropsOldAppDefaults(t *testing.T) {
	m, st, w, _, regDir := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(1), 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(*st); err != nil {
		t.Fatal(err)
	}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(2), 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	regs := readRegCopies(t, regDir)
	if len(regs) != 2 {
		t.Fatalf("regedit imports: %d", len(regs))
	}
	drop := "\r\n[-HKEY_CURRENT_USER\\Software\\Wine\\AppDefaults\\" + monkeyExe + "]\r\n"
	if strings.Contains(regs[0], "[-") {
		t.Errorf("first apply deletes a key:\n%s", regs[0])
	}
	i := strings.Index(regs[1], drop)
	j := strings.Index(regs[1], "\r\n[HKEY_")
	if i < 0 || j < 0 || i > j {
		t.Errorf("no delete line before the values:\n%s", regs[1])
	}
}

func TestApplyStatefulAutoDropOnlyValues(t *testing.T) {
	// A newer revision without per-program values still clears the old ones.
	m, st, w, _, regDir := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(1), 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(*st); err != nil {
		t.Fatal(err)
	}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, fixes.Entry{ID: "monkey", Revision: 2}, 32360, monkeyExe, w, nil); err != nil {
		t.Fatal(err)
	}
	regs := readRegCopies(t, regDir)
	if len(regs) != 2 || !strings.Contains(regs[1], "[-HKEY_CURRENT_USER\\Software\\Wine\\AppDefaults\\"+monkeyExe+"]") || strings.Contains(regs[1], "\r\n[HKEY_") {
		t.Errorf("imports %q", regs)
	}
}

func TestRollbackHoldsSteamFix(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	apply := func(rev int) bool {
		t.Helper()
		changed, err := prefix.ApplyStatefulAuto(ctx, m, st, steamFix(rev), 32360, monkeyExe, w, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Save(*st); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	apply(1)
	// A fix of another game, applied for the first time after the backup.
	other := steamFix(1)
	other.ID = "other"
	apply(2)
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, other, 400, "other.exe", w, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(*st); err != nil {
		t.Fatal(err)
	}
	if err := m.Rollback("steam"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if rev, _ := got.SteamAppliedRev(32360, "monkey"); rev != 1 {
		t.Errorf("applied after rollback %d", rev)
	}
	if rev, ok := got.SteamHeldRev(32360, "monkey"); !ok || rev != 2 {
		t.Errorf("held %v %v", rev, ok)
	}
	if _, ok := got.SteamHeldRev(400, "other"); ok {
		t.Errorf("first-time fix held: %+v", got.SteamHeld)
	}
	*st = got
	if apply(2) {
		t.Error("held revision applied again")
	}
	if !apply(3) {
		t.Error("newer revision not applied")
	}
	if _, ok := st.SteamHeldRev(32360, "monkey"); ok || st.SteamHeld != nil {
		t.Errorf("hold not cleared: %+v", st.SteamHeld)
	}
}

func TestRollbackNoHoldOutsideSteam(t *testing.T) {
	m, _, _ := setup(t)
	st := prefix.State{Name: "p", Kind: "app", SteamApplied: map[int]map[string]int{1: {"x": 2}}}
	if err := os.MkdirAll(m.Layout.Prefix("p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(prefix.State{Name: "p", Kind: "app", SteamApplied: map[int]map[string]int{1: {"x": 1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Backup(st, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := m.Rollback("p"); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Load("p"); got.SteamHeld != nil {
		t.Errorf("held %+v", got.SteamHeld)
	}
}

const ra2AppID = 2229850

// gameFix is a Steam fix with the given game file components. A dep makes
// the fix fail when the dep installer fails.
func gameFix(rev int, refs ...string) fixes.Entry {
	e := fixes.Entry{ID: "ra2", Revision: rev, Match: fixes.Match{SteamAppID: ra2AppID}}
	for _, r := range refs {
		name, version, _ := strings.Cut(r, "@")
		e.GameFiles.Components = append(e.GameFiles.Components, fixes.ComponentRef{Name: name, Version: version})
	}
	return e
}

// failDeps is a dep installer that always fails.
type failDeps struct{}

func (failDeps) Install(context.Context, string, *prefix.State, wine.Env) error {
	return os.ErrInvalid
}

func TestApplyStatefulAutoRecordsGameComponents(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	e := gameFix(1, "cnc-ddraw-ra2@7f9fef1-1")
	if _, err := prefix.ApplyStatefulAuto(context.Background(), m, st, e, ra2AppID, "", w, nil); err != nil {
		t.Fatal(err)
	}
	got := st.SteamGameComponentsFor(ra2AppID)
	if len(got) != 1 || got[0] != "cnc-ddraw-ra2@7f9fef1-1" {
		t.Errorf("record %v", got)
	}
	// The steam entry (appid 0) never records.
	s := gameFix(1, "x@1")
	s.ID = "steam"
	if _, err := prefix.ApplyStatefulAuto(context.Background(), m, st, s, 0, "", w, nil); err != nil {
		t.Fatal(err)
	}
	if len(st.SteamGameComponents) != 1 {
		t.Errorf("appid 0 recorded: %v", st.SteamGameComponents)
	}
}

func TestApplyStatefulAutoNewRevisionWithoutGameFilesClearsRecord(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, gameFix(1, "a@1"), ra2AppID, "", w, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, gameFix(2), ra2AppID, "", w, nil); err != nil {
		t.Fatal(err)
	}
	if got := st.SteamGameComponentsFor(ra2AppID); got != nil {
		t.Errorf("record %v", got)
	}
	if st.SteamGameComponents != nil {
		t.Errorf("empty map kept: %v", st.SteamGameComponents)
	}
}

func TestApplyStatefulAutoFailureKeepsRecord(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, gameFix(1, "a@1"), ra2AppID, "", w, nil); err != nil {
		t.Fatal(err)
	}
	e := gameFix(2, "a@2")
	e.Settings.Deps = []string{"vcrun2022"}
	if _, err := prefix.ApplyStatefulAuto(ctx, m, st, e, ra2AppID, "", w, failDeps{}); err == nil {
		t.Fatal("no error")
	}
	if got := st.SteamGameComponentsFor(ra2AppID); len(got) != 1 || got[0] != "a@1" {
		t.Errorf("record %v", got)
	}
}

func TestRollbackRestoresGameComponents(t *testing.T) {
	m, st, w, _, _ := steamSetup(t)
	ctx := context.Background()
	apply := func(e fixes.Entry) {
		t.Helper()
		if _, err := prefix.ApplyStatefulAuto(ctx, m, st, e, ra2AppID, "", w, nil); err != nil {
			t.Fatal(err)
		}
		if err := m.Save(*st); err != nil {
			t.Fatal(err)
		}
	}
	apply(gameFix(1, "a@1"))
	apply(gameFix(2, "a@2"))
	if err := m.Rollback("steam"); err != nil {
		t.Fatal(err)
	}
	got, err := m.Load("steam")
	if err != nil {
		t.Fatal(err)
	}
	if c := got.SteamGameComponentsFor(ra2AppID); len(c) != 1 || c[0] != "a@1" {
		t.Errorf("record %v", c)
	}
}
