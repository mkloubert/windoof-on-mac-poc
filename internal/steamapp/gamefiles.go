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
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/gamefiles"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// gameFiles brings the game files of app in line with the components that
// the applied fix revision recorded (spec 5.4). A game without a record is
// only reconciled when its ledger is not empty, so windoof's files go away
// again. If one component cannot be found or downloaded, nothing changes
// for this game in this pass. Errors go into the sync log. The watcher
// does not try a game again that failed in this process until the next
// Sync.
func (r *syncRun) gameFiles(ctx context.Context, retry bool, app steam.App) {
	if !app.FullyInstalled() {
		// Steam updates, downloads or checks the game now. A pass now
		// could take Steam's new file for a user change.
		return
	}
	pdir := r.s.prefixDir()
	dir := gamefiles.Dir(pdir, app.AppID)
	refs := r.st.SteamGameComponentsFor(app.AppID)
	if len(refs) == 0 {
		l, err := gamefiles.LoadLedger(dir)
		if err == nil && len(l.Files) == 0 {
			return
		}
	}
	key := gameFilesKey(refs)
	if !retry && hasFailed(pdir, app.AppID, key, 0) {
		return
	}
	if !safeDirName(app.InstallDir) {
		markFailed(pdir, app.AppID, key, 0)
		r.logErr(ui.ErrSteamSyncApp(app.AppID, app.Name, ui.ErrSteamInstallDir(app.InstallDir)))
		return
	}
	res, err := r.reconcile(ctx, app, dir, refs)
	if err != nil {
		markFailed(pdir, app.AppID, key, 0)
		r.logErr(ui.ErrSteamSyncApp(app.AppID, app.Name, err))
		return
	}
	out := r.s.out()
	if n := len(res.Placed); n > 0 {
		fmt.Fprintln(out, ui.MsgSteamGameFilesPlaced(app.AppID, app.Name, n))
	}
	if n := len(res.Restored) + len(res.Removed); n > 0 {
		fmt.Fprintln(out, ui.MsgSteamGameFilesRestored(app.AppID, app.Name, n))
	}
}

// safeDirName reports whether name is one plain folder name: not empty,
// not "." or "..", and without "/" or "\".
func safeDirName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// gameFilesKey is the key of a failed game files pass in the failed list.
// It names the components, so a new record is tried at once.
func gameFilesKey(refs []string) string {
	return "game_files:" + strings.Join(refs, ",")
}

// reconcile makes sure every component of refs is installed, maps their
// game files and calls gamefiles.Reconcile. Ensure takes the shared data
// lock itself.
func (r *syncRun) reconcile(ctx context.Context, app steam.App, dir string, refs []string) (gamefiles.Result, error) {
	var want []gamefiles.Want
	for _, s := range refs {
		ref, ok := fixes.ParseComponentRef(s)
		if !ok {
			return gamefiles.Result{}, ui.ErrGameFilesRef(s)
		}
		inst, err := r.d.Components.Ensure(ctx, ref.Name, ref.Version)
		if err != nil {
			return gamefiles.Result{}, ui.ErrGameFilesComponent(s, err)
		}
		if !inst.Manifest.HasGameFiles() {
			return gamefiles.Result{}, ui.ErrGameFilesRef(s)
		}
		for _, fm := range inst.Manifest.GameFiles {
			// Like the other component files: from is relative to the
			// installed folder (the component root).
			if !filepath.IsLocal(filepath.FromSlash(fm.From)) || strings.Contains(fm.From, `\`) {
				return gamefiles.Result{}, ui.ErrComponentPath(fm.From)
			}
			want = append(want, gamefiles.Want{To: fm.To, Src: filepath.Join(inst.Dir, filepath.FromSlash(fm.From)), Component: ref.String()})
		}
	}
	return gamefiles.Reconcile(app.Dir(), app.Library, app.BuildID, dir, want)
}

// gameFilesNote returns the NOTE of the game files of appid. It reads only
// the ledger: no hashing, no writes.
func gameFilesNote(pdir string, appid int, st prefix.State) string {
	l, err := gamefiles.LoadLedger(gamefiles.Dir(pdir, appid))
	if err != nil {
		return ""
	}
	for _, e := range l.Files {
		if e.UserChanged {
			return ui.NoteSteamGameFilesUserChanged
		}
	}
	if len(st.SteamGameComponentsFor(appid)) > 0 && len(l.Files) == 0 {
		return ui.NoteSteamGameFilesPending
	}
	return ""
}
