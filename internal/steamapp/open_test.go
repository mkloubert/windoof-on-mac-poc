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
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// steamCalls returns the logged calls of steam.exe.
func (f *fixture) steamCalls() []testutil.WineCall {
	var out []testutil.WineCall
	for _, c := range f.calls() {
		if len(c.Argv) > 0 && filepath.Base(c.Argv[0]) == "steam.exe" {
			out = append(out, c)
		}
	}
	return out
}

// resetLog removes the fake wine log, so a test sees only new calls.
func (f *fixture) resetLog() {
	f.t.Helper()
	if err := os.Remove(f.log); err != nil && !os.IsNotExist(err) {
		f.t.Fatal(err)
	}
}

func TestOpenStartsSteamWithArgs(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.resetLog()
	f.s.PollInterval = 10 * time.Millisecond
	if err := f.s.Open(context.Background()); err != nil {
		t.Fatalf("open: %v", err)
	}
	sc := f.steamCalls()
	if len(sc) != 1 || !slices.Equal(sc[0].Argv[1:], []string{"-cef-disable-gpu"}) {
		t.Fatalf("steam calls %+v", sc)
	}
	if sc[0].Argv[0] != filepath.Join(f.s.SteamDir(), "steam.exe") {
		t.Errorf("steam.exe is not started by its unix path: %q", sc[0].Argv[0])
	}
	if sc[0].Cwd != f.s.SteamDir() {
		t.Errorf("cwd %q", sc[0].Cwd)
	}
	if !strings.HasSuffix(sc[0].Env["CX_LIBVULKAN"], "/lib/libvulkan.1.dylib") || sc[0].Env["VK_DRIVER_FILES"] == "" {
		t.Errorf("env %v", sc[0].Env)
	}
	// After Steam ends, open waits for all programs of the prefix.
	if f.count("-w") != 1 {
		t.Errorf("calls %+v", f.calls())
	}
	// The locks are free again.
	unlock, err := f.s.D.Prefixes.LockIdle("steam")
	if err != nil {
		t.Fatalf("running lock still held: %v", err)
	}
	unlock()
	unlock, err = paths.TryLockFile(f.s.D.Layout.Prefix("steam") + ".steam-open.lock")
	if err != nil {
		t.Fatalf("open lock still held: %v", err)
	}
	unlock()
}

func TestOpenSecondInstanceOnlyRaises(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.resetLog()
	unlock, err := paths.TryLockFile(f.s.D.Layout.Prefix("steam") + ".steam-open.lock")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))
	regs := len(f.regFiles())

	if err := f.s.Open(context.Background()); err != nil {
		t.Fatalf("open: %v", err)
	}
	sc := f.steamCalls()
	if len(sc) != 1 || !slices.Equal(sc[0].Argv[1:], []string{"-cef-disable-gpu"}) {
		t.Fatalf("steam calls %+v", sc)
	}
	// No sync and no wait: the first instance does that.
	if f.count("-w") != 0 || len(f.regFiles()) != regs {
		t.Errorf("calls %+v", f.calls())
	}
	if _, ok := f.state().SteamAppliedRev(miseID, "mise"); ok {
		t.Error("the second instance applied a fix")
	}
}

func TestOpenWatcherSyncsNewInstall(t *testing.T) {
	f := newFixture(t)
	f.setup()
	lib := f.s.SteamDir()
	// The game is still downloading when Steam starts.
	addApp(t, lib, miseID, miseName, miseDir, 1026, miseExe)
	f.writeFix("mise", miseFix(1))
	acf := filepath.Join(lib, "steamapps", fmt.Sprintf("appmanifest_%d.acf", miseID))
	done, err := os.ReadFile(acf)
	if err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(t.TempDir(), "done.acf")
	mustWrite(t, pending, []byte(strings.Replace(string(done), `"1026"`, `"4"`, 1)))
	next := filepath.Join(f.regDir, fmt.Sprintf("%d.reg", len(f.regFiles())+1))

	// While Steam runs, the download ends. Steam then waits (up to 10 s)
	// until the watcher has imported the fix.
	t.Setenv("PENDING_ACF", pending)
	t.Setenv("TARGET_ACF", acf)
	t.Setenv("NEXT_REG", next)
	t.Setenv("FAKEWINE_ON_RUN", onRun+`
case "$1" in
*steam.exe)
	if [ "$2" = -cef-disable-gpu ]; then
		cp "$PENDING_ACF" "$TARGET_ACF"
		i=0
		while [ ! -e "$NEXT_REG" ] && [ $i -lt 400 ]; do sleep 0.025; i=$((i+1)); done
	fi
	;;
esac`)
	f.s.PollInterval = 20 * time.Millisecond
	if err := f.s.Open(context.Background()); err != nil {
		t.Fatalf("open: %v", err)
	}
	if rev, ok := f.state().SteamAppliedRev(miseID, "mise"); !ok || rev != 1 {
		t.Fatalf("fix not applied: rev %d ok %v", rev, ok)
	}
	if f.regsWith("Fullscreen") == 0 {
		t.Errorf("reg files %q", f.regFiles())
	}
}

func TestOpenCancelReleasesLocks(t *testing.T) {
	f := newFixture(t)
	f.setup()
	// Steam runs until the context ends, and does not react to -shutdown.
	t.Setenv("FAKEWINE_ON_RUN", onRun+`
case "$1" in
*steam.exe) [ "$2" = -cef-disable-gpu ] && sleep 5 ;;
esac`)
	f.s.PollInterval = 10 * time.Millisecond
	f.s.CancelWait = 200 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := f.s.Open(ctx); err == nil {
		t.Fatal("no error after cancel")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("open did not stop at once")
	}
	// Steam first got the chance to shut down.
	if f.count("steam.exe", "-shutdown") != 1 {
		t.Errorf("calls %+v", f.calls())
	}
	unlock, err := f.s.D.Prefixes.LockIdle("steam")
	if err != nil {
		t.Fatalf("running lock still held: %v", err)
	}
	unlock()
	unlock, err = paths.TryLockFile(f.s.D.Layout.Prefix("steam") + ".steam-open.lock")
	if err != nil {
		t.Fatalf("open lock still held: %v", err)
	}
	unlock()
}

func TestStopShutdownThenKill(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.resetLog()
	running, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer running()
	if err := f.s.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	// The fake wineserver logs only its args.
	var got []string
	for _, c := range f.calls() {
		got = append(got, strings.TrimPrefix(strings.Join(c.Argv, " "), f.s.SteamDir()+"/"))
	}
	want := []string{"steam.exe -shutdown", "-w", "-k"}
	if !slices.Equal(got, want) {
		t.Fatalf("calls %q, want %q", got, want)
	}
	if strings.Contains(f.out.String(), ui.MsgSteamStopForce()) {
		t.Errorf("force line without a timeout:\n%s", f.out.String())
	}
}

func TestStopTimeoutClosesAll(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.resetLog()
	running, err := f.s.D.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer running()
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 3`)
	f.s.StopWait = 100 * time.Millisecond
	start := time.Now()
	if err := f.s.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("stop did not stop waiting")
	}
	if !strings.Contains(f.out.String(), ui.MsgSteamStopForce()) {
		t.Errorf("no force line:\n%s", f.out.String())
	}
	if f.count("-k") != 1 {
		t.Errorf("calls %+v", f.calls())
	}
}

func TestStopNotRunning(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.resetLog()
	f.out.Reset()
	if err := f.s.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if strings.TrimSpace(f.out.String()) != ui.MsgSteamNotRunning() {
		t.Errorf("out %q", f.out.String())
	}
	if len(f.calls()) != 0 {
		t.Errorf("calls %+v", f.calls())
	}
}

func TestSyncFlushTimeout(t *testing.T) {
	f := newFixture(t)
	f.setup()
	addApp(t, f.s.SteamDir(), miseID, miseName, miseDir, 4, miseExe)
	f.writeFix("mise", miseFix(1))
	f.sync()
	// A newer revision needs a flush before its backup. Wine never ends
	// (as with a Steam that runs without the running lock).
	f.writeFix("mise", miseFix(2))
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 3`)
	f.s.FlushWait = 100 * time.Millisecond
	start := time.Now()
	f.sync()
	if time.Since(start) > 2*time.Second {
		t.Errorf("sync did not stop waiting")
	}
	if rev, _ := f.state().SteamAppliedRev(miseID, "mise"); rev != 2 {
		t.Errorf("rev %d", rev)
	}
	logs, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Logs("steam"), "*.log"))
	found := false
	for _, l := range logs {
		b, _ := os.ReadFile(l)
		found = found || strings.Contains(string(b), ui.MsgSteamSyncFlushTimeout())
	}
	if !found {
		t.Errorf("no timeout line in the logs %q", logs)
	}
}

// addWebhelper makes the index profile list one more component than the
// pinned profile of the prefix.
func (f *fixture) addWebhelper() {
	f.t.Helper()
	f.s.D.Index.Profiles[0].Components = append(f.s.D.Index.Profiles[0].Components, "steam-webhelper")
}

func TestOpenWarnsOutdatedProfile(t *testing.T) {
	f := newFixture(t)
	f.setup()
	before := f.state()
	f.addWebhelper()
	f.s.PollInterval = 10 * time.Millisecond
	var warn strings.Builder
	f.s.Warn = &warn
	if err := f.s.Open(context.Background()); err != nil {
		t.Fatalf("open: %v", err)
	}
	want := ui.MsgSteamProfileOutdated([]string{"steam-webhelper"})
	if n := strings.Count(warn.String(), want); n != 1 {
		t.Errorf("%d hints in %q, want %q", n, warn.String(), want)
	}
	if !strings.Contains(want, "windoof upgrade steam") || !strings.Contains(want, "steam-webhelper") {
		t.Errorf("hint text %q", want)
	}
	// The prefix is not changed.
	after := f.state()
	if !slices.Equal(after.ProfileComponents, before.ProfileComponents) {
		t.Errorf("components changed: %v -> %v", before.ProfileComponents, after.ProfileComponents)
	}
}

func TestOpenNoHintWhenCurrent(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.s.PollInterval = 10 * time.Millisecond
	var warn strings.Builder
	f.s.Warn = &warn
	if err := f.s.Open(context.Background()); err != nil {
		t.Fatalf("open: %v", err)
	}
	if warn.Len() != 0 || strings.Contains(f.out.String(), "windoof upgrade") {
		t.Errorf("unexpected hint: %q %q", warn.String(), f.out.String())
	}
	// Without an index there is no hint either.
	f.addWebhelper()
	f.s.D.Index = nil
	if got := f.s.OutdatedHint(); got != "" {
		t.Errorf("hint without index: %q", got)
	}
}
