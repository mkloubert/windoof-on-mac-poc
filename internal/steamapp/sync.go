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

package steamapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/gamefiles"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// GameStatus describes one installed Steam game.
type GameStatus struct {
	App       steam.App
	FixID     string // empty: no fix
	FixRev    int    // revision of the fix in the index
	Applied   int    // revision that sync applied for this game (0: none yet)
	Held      int    // revision that a rollback undid (0: none)
	NeedsRun  bool   // the game must be started with `windoof steam run`
	D3DMetal  bool   // the fix asks for D3DMetal, which the Steam prefix does not support
	Anticheat string // "", "eac" or "battleye"
	Exe       string // unix path of the game exe (empty: not found)
	// GameFilesNote says when the game files of the fix are not in place
	// (empty: nothing to say).
	GameFilesNote string
}

// game is a GameStatus with its fix entry.
type game struct {
	GameStatus
	entry  fixes.Entry
	hasFix bool
	exeErr error
}

// Sync applies the fixes of all installed games, like the watcher does,
// and tries fixes again that failed before in this process. It holds the
// prefix lock. A newer revision of a fix (or of the [steam] values) is
// applied at once, after a backup. Errors of single games go into the log
// and do not stop the others.
func (s Service) Sync(ctx context.Context) ([]GameStatus, error) {
	return s.sync(ctx, true, 0)
}

// Poll is Sync for the watcher, which runs every few seconds: a fix that
// failed in this process is not tried again until the next Sync. So a
// broken fix does not add a backup every few seconds.
func (s Service) Poll(ctx context.Context) ([]GameStatus, error) {
	return s.sync(ctx, false, 0)
}

// List returns the installed games with their fix status. It writes
// nothing: no lock, no log, no state.
func (s Service) List(ctx context.Context) ([]GameStatus, error) {
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	games, _ := s.games()
	return statuses(games, st, s.prefixDir()), nil
}

// Changes returns the fixes that sync applied again in a newer revision,
// oldest first.
func (s Service) Changes() ([]prefix.SteamChange, error) {
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	return st.SteamChanges, nil
}

// statuses returns the status of the games, with the applied and held
// revisions from st and the game files note from the ledgers in the prefix
// at dir.
func statuses(games []game, st prefix.State, dir string) []GameStatus {
	out := make([]GameStatus, 0, len(games))
	for _, g := range games {
		gs := g.GameStatus
		if g.hasFix {
			gs.Applied, _ = st.SteamAppliedRev(g.App.AppID, g.entry.ID)
			gs.Held, _ = st.SteamHeldRev(g.App.AppID, g.entry.ID)
			if gs.Held < g.entry.Revision {
				// A newer revision clears the hold at the next sync.
				gs.Held = 0
			}
		}
		gs.GameFilesNote = gameFilesNote(dir, g.App.AppID, st)
		out = append(out, gs)
	}
	return out
}

// games scans the Steam libraries and finds the fix of every installed
// game: by AppID, then by the SHA-256 and name of its exe. The returned
// error collects the problems of single files and games.
func (s Service) games() ([]game, error) {
	out, _, err := s.scan()
	return out, err
}

// scan is games, and also returns the AppIDs of all app manifests found,
// also of games that Steam still downloads or updates.
func (s Service) scan() ([]game, map[int]bool, error) {
	dir := s.prefixDir()
	steamDir := s.SteamDir()
	var errs []error
	libs, err := steam.Libraries(steamDir, func(win string) (string, error) { return apps.WinToUnix(dir, win) })
	errs = append(errs, err)
	list, err := steam.ScanApps(libs)
	errs = append(errs, err)
	var db *fixes.DB
	if s.D.Index != nil {
		db = s.D.Index.Fixes
	}
	appinfo := filepath.Join(steamDir, "appcache", "appinfo.vdf")
	var out []game
	known := map[int]bool{}
	for _, app := range list {
		known[app.AppID] = true
		if !app.Installed {
			continue
		}
		g := game{GameStatus: GameStatus{App: app}}
		exe, _, exeErr := gameExe(app, appinfo)
		g.exeErr = exeErr
		if exeErr == nil {
			g.Exe = exe
		}
		// The exe is hashed only if the AppID finds no fix.
		e, ok := db.LookupLazy(app.AppID, func() fixes.Query {
			var q fixes.Query
			if exeErr == nil {
				q.ExeName = filepath.Base(exe)
				q.SHA256, q.Product = exeInfo(exe)
			}
			return q
		})
		if ok {
			g.entry, g.hasFix = e, true
			g.FixID = e.ID
			g.FixRev = e.Revision
			g.NeedsRun = e.RequiresWindoofRun()
			g.D3DMetal = e.WantsD3DMetal()
			g.Anticheat = e.Anticheat
		}
		out = append(out, g)
	}
	return out, known, errors.Join(errs...)
}

// gameExeCache keeps the results of steam.GameExe for the life of the
// process, so the watcher does not read appinfo.vdf and walk the game
// folders every few seconds. An entry counts while the app manifest and
// appinfo.vdf have the same modification time and the exe is still there.
var gameExeCache = struct {
	sync.Mutex
	m map[string]gameExeEntry
}{m: map[string]gameExeEntry{}}

type gameExeEntry struct {
	manifest time.Time
	appinfo  time.Time
	exe      string
	args     string
	err      error
}

// modTime returns the modification time of path (zero if it is missing).
func modTime(path string) time.Time {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

// gameExe is steam.GameExe with gameExeCache.
func gameExe(app steam.App, appinfo string) (string, string, error) {
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", appinfo, app.Library, app.AppID, app.InstallDir)
	manifest := modTime(filepath.Join(app.Library, "steamapps", fmt.Sprintf("appmanifest_%d.acf", app.AppID)))
	info := modTime(appinfo)
	gameExeCache.Lock()
	e, ok := gameExeCache.m[key]
	gameExeCache.Unlock()
	if ok && e.manifest.Equal(manifest) && e.appinfo.Equal(info) {
		if e.err != nil {
			return "", "", e.err
		}
		if fi, err := os.Stat(e.exe); err == nil && fi.Mode().IsRegular() {
			return e.exe, e.args, nil
		}
	}
	exe, args, err := steam.GameExe(app, appinfo)
	gameExeCache.Lock()
	gameExeCache.m[key] = gameExeEntry{manifest: manifest, appinfo: info, exe: exe, args: args, err: err}
	gameExeCache.Unlock()
	return exe, args, err
}

// exeCache keeps the SHA-256 and product name of game exes, so the watcher
// does not read big files again every few seconds.
var exeCache = struct {
	sync.Mutex
	m map[string]exeEntry
}{m: map[string]exeEntry{}}

type exeEntry struct {
	size    int64
	mod     time.Time
	sha     string
	product string
}

// exeInfo returns the SHA-256 and product name of the exe at path. Both are
// empty if the file cannot be read.
func exeInfo(path string) (sha, product string) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", ""
	}
	exeCache.Lock()
	e, ok := exeCache.m[path]
	exeCache.Unlock()
	if ok && e.size == fi.Size() && e.mod.Equal(fi.ModTime()) {
		return e.sha, e.product
	}
	sha, err = launch.FileSHA(path)
	if err != nil {
		return "", ""
	}
	if info, err := peinfo.Read(path); err == nil {
		product = info.Product
	}
	exeCache.Lock()
	exeCache.m[path] = exeEntry{size: fi.Size(), mod: fi.ModTime(), sha: sha, product: product}
	exeCache.Unlock()
	return sha, product
}

// failed remembers the fixes (app, id and revision) that failed in this
// process, per prefix folder. The watcher does not try them again; Sync does.
var failed = struct {
	sync.Mutex
	m map[string]map[string]bool
}{m: map[string]map[string]bool{}}

func failKey(appid int, id string, rev int) string { return fmt.Sprintf("%d/%s@%d", appid, id, rev) }

func hasFailed(dir string, appid int, id string, rev int) bool {
	failed.Lock()
	defer failed.Unlock()
	return failed.m[dir][failKey(appid, id, rev)]
}

func markFailed(dir string, appid int, id string, rev int) {
	failed.Lock()
	defer failed.Unlock()
	if failed.m[dir] == nil {
		failed.m[dir] = map[string]bool{}
	}
	failed.m[dir][failKey(appid, id, rev)] = true
}

func resetFailed(dir string) {
	failed.Lock()
	defer failed.Unlock()
	delete(failed.m, dir)
}

// syncRun holds what one sync needs. The log and the Wine environment are
// made only when a fix must be applied.
type syncRun struct {
	s     Service
	d     launch.Deps
	st    *prefix.State
	log   *lazyLog
	env   *wine.Env
	saved bool // the state must be saved
}

// wineEnv returns the Wine environment of the prefix. It uses the plain
// runtime: sync only imports registry values and installs deps, which need
// no graphics components.
func (r *syncRun) wineEnv(ctx context.Context) (wine.Env, error) {
	if r.env != nil {
		return *r.env, nil
	}
	rt, err := launch.EnsureRuntime(ctx, r.d, r.st.RuntimeID)
	if err != nil {
		return wine.Env{}, err
	}
	w := wine.Env{Runtime: rt, Prefix: r.s.prefixDir()}
	// Only a real file: with a pipe, cmd.Wait would wait for a wineserver
	// that the command started.
	if f := r.log.file(); f != nil {
		w.Log = f
	}
	if r.st.WoW64New {
		w.Arch = "wow64"
	}
	r.env = &w
	return w, nil
}

func (r *syncRun) logErr(err error) {
	fmt.Fprintln(r.log, err)
}

// flush lets Wine write the registry to disk before a backup. It does this
// only if no program runs in the prefix: `wineserver -w` would wait for
// Steam to end. While Steam runs, the backup may miss the newest registry
// changes of Steam itself. The wait is bounded: a Steam that runs without
// the running lock must not block sync. After the time is up, sync goes on
// without the flush.
func (r *syncRun) flush(ctx context.Context, w wine.Env) {
	idle, err := r.d.Prefixes.LockIdle(PrefixName)
	if err != nil {
		return
	}
	defer idle()
	fctx, cancel := context.WithTimeout(ctx, r.s.flushWait())
	defer cancel()
	err = w.Server(fctx, "-w").Run()
	switch {
	case ctx.Err() == nil && errors.Is(fctx.Err(), context.DeadlineExceeded):
		fmt.Fprintln(r.log, ui.MsgSteamSyncFlushTimeout())
	case err != nil:
		r.logErr(ui.ErrSteamSyncFlush(err))
	}
}

// depInstaller returns the installer for the deps of e. While a program
// (Steam) runs in the prefix, `wineserver -w` after an install would wait
// until Steam ends, with the prefix lock held. Then the wait is bounded by
// the flush wait time.
func (r *syncRun) depInstaller(e fixes.Entry) prefix.DepInstaller {
	inst := r.d.DepInstaller
	b, ok := inst.(prefix.BoundedDepInstaller)
	if len(e.Settings.Deps) == 0 || !ok {
		return inst
	}
	idle, err := r.d.Prefixes.LockIdle(PrefixName)
	if err == nil {
		idle()
		return inst
	}
	return b.WithServerWait(r.s.flushWait())
}

// apply applies the stateful parts of e for one app (appid 0: Steam
// itself) if they are new or newer. It returns true if something changed.
func (r *syncRun) apply(ctx context.Context, retry bool, e fixes.Entry, appid int, exe string) (bool, error) {
	old, had := r.st.SteamAppliedRev(appid, e.ID)
	if had && old >= e.Revision {
		return false, nil
	}
	if r.st.SteamHeldBlocks(appid, e.ID, e.Revision) {
		// A rollback undid this revision.
		return false, nil
	}
	dir := r.s.prefixDir()
	if !retry && hasFailed(dir, appid, e.ID, e.Revision) {
		return false, nil
	}
	w, err := r.wineEnv(ctx)
	if err != nil {
		markFailed(dir, appid, e.ID, e.Revision)
		return false, err
	}
	if had {
		// A backup follows.
		r.flush(ctx, w)
	}
	exeBase := ""
	if exe != "" {
		exeBase = filepath.Base(exe)
	}
	r.saved = true // deps may be recorded even when a later step fails
	changed, err := prefix.ApplyStatefulAuto(ctx, r.d.Prefixes, r.st, e, appid, exeBase, w, r.depInstaller(e))
	if err != nil {
		markFailed(dir, appid, e.ID, e.Revision)
		return false, err
	}
	return changed, nil
}

// sync applies the fixes of the installed games. With only > 0, it applies
// only the fix of that app (and the [steam] values).
func (s Service) sync(ctx context.Context, retry bool, only int) ([]GameStatus, error) {
	d := s.deps()
	if !d.Prefixes.Exists(PrefixName) {
		return nil, ui.ErrSteamNotInstalled
	}
	unlock, err := d.Prefixes.Lock(PrefixName)
	if err != nil {
		return nil, err
	}
	defer unlock()
	st, err := s.loadState()
	if err != nil {
		return nil, err
	}
	if retry {
		resetFailed(s.prefixDir())
	}
	log := &lazyLog{d: d}
	defer log.Close()
	r := &syncRun{s: s, d: d, st: &st, log: log}

	if d.Index != nil && d.Index.Steam != nil {
		m := *d.Index.Steam
		changed, err := r.apply(ctx, retry, steamEntry(m), 0, "")
		if err != nil {
			r.logErr(ui.ErrSteamSync(err))
		}
		if changed && m.WindowsVersion != "" && m.WindowsVersion != st.WindowsVersion {
			w, _ := r.wineEnv(ctx) // made by apply
			if err := prefix.SetWindowsVersion(ctx, &st, w, m.WindowsVersion); err != nil {
				r.logErr(ui.ErrSteamSync(err))
			}
		}
	}

	games, known, scanErr := s.scan()
	out := s.out()
	for _, g := range games {
		if !g.hasFix || (only > 0 && g.App.AppID != only) {
			continue
		}
		if g.D3DMetal && retry {
			// Only once per Sync or Run, not on every poll of the watcher.
			fmt.Fprintln(s.warn(), ui.MsgSteamD3DMetalWarn(g.App.AppID, g.App.Name, g.entry.ID))
		}
		changed, err := r.apply(ctx, retry, g.entry, g.App.AppID, g.Exe)
		if err != nil {
			r.logErr(ui.ErrSteamSyncApp(g.App.AppID, g.App.Name, ui.ErrEntryWrap(g.entry.ID, errors.Join(err, g.exeErr))))
			continue
		}
		if changed {
			fmt.Fprintln(out, ui.MsgSteamFixApplied(g.App.AppID, g.App.Name, g.entry.ID, g.entry.Revision))
		}
	}
	for _, g := range games {
		if only > 0 && g.App.AppID != only {
			continue
		}
		r.gameFiles(ctx, retry, g.App)
	}
	// Backups of games that are gone are dropped only when the scan saw
	// every library and manifest.
	if scanErr == nil {
		// Like scan errors, the watcher logs these only when the log is
		// open anyway.
		if err := gamefiles.Cleanup(s.prefixDir(), known, steam.LibraryReadable); err != nil && (retry || log.f != nil) {
			r.logErr(ui.ErrSteamSync(err))
		}
	}
	// Scan errors are only logged when the log is open anyway: the watcher
	// would write the same error every few seconds.
	if scanErr != nil && log.f != nil {
		r.logErr(ui.ErrSteamSync(scanErr))
	}
	if r.saved {
		if err := d.Prefixes.Save(st); err != nil {
			return nil, err
		}
	}
	if log.f != nil {
		fmt.Fprintln(out, ui.MsgRunLog(log.f.Name()))
	}
	return statuses(games, st, s.prefixDir()), nil
}
