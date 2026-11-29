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
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// Run starts one installed Steam game directly (path B) and returns its
// exit code.
//
// query is an AppID or a part of the game name. If Steam does not run in
// the prefix, Run starts it in the background with -silent. It applies the
// fix of the game first, then starts the game exe in the Steam prefix with
// the profile env, the env and args of the fix (args replace the fix args)
// and SteamAppId/SteamGameId, as Steam itself does. If the exe is not known,
// it asks Steam to start the game with -applaunch. The shared running lock
// is held while the game runs.
func (s Service) Run(ctx context.Context, query string, args []string) (int, error) {
	if _, err := s.loadState(); err != nil {
		return 0, err
	}
	exe, err := s.steamExe()
	if err != nil {
		return 0, err
	}
	g, err := s.findGame(query)
	if err != nil {
		return 0, err
	}
	if g.Anticheat != "" {
		fmt.Fprintln(s.warn(), ui.MsgSteamAnticheat(g.Anticheat))
	}
	// Check and sync before Steam is started here: while nothing runs, sync
	// can flush the registry before its backup, and the fix is in place
	// before Steam starts. (While a program runs, sync skips the flush.)
	running := s.steamRunning()
	if _, err := s.sync(ctx, true, g.App.AppID); err != nil {
		return 0, err
	}
	d := s.deps()
	logFile, err := launch.OpenLog(d, PrefixName)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	code, err := s.run(ctx, d, g, running, exe, args, logFile)
	if err != nil {
		return 0, ui.WithLog(err, logFile.Name())
	}
	return code, nil
}

// findGame finds one installed game by AppID or name.
func (s Service) findGame(query string) (game, error) {
	games, scanErr := s.games()
	list := make([]steam.App, 0, len(games))
	for _, g := range games {
		list = append(list, g.App)
	}
	m := steam.Match(list, query)
	switch len(m) {
	case 0:
		if scanErr != nil {
			// The game may be in the part that could not be read.
			return game{}, scanErr
		}
		return game{}, ui.ErrSteamNoGameFor(query)
	case 1:
	default:
		items := make([]string, 0, len(m))
		for _, a := range m {
			items = append(items, ui.MsgSteamGameItem(a.AppID, a.Name))
		}
		return game{}, ui.ErrSteamAmbiguous(items)
	}
	for _, g := range games {
		if g.App.AppID == m[0].AppID {
			return g, nil
		}
	}
	return game{}, ui.ErrSteamNoGameFor(query)
}

// steamRunning tells if Steam (or another program) runs in the prefix:
// Open holds its lock, or someone holds the running lock.
func (s Service) steamRunning() bool {
	unlock, err := paths.TryLockFile(s.openLock())
	if err != nil {
		return true
	}
	unlock()
	idle, err := s.D.Prefixes.LockIdle(PrefixName)
	if err != nil {
		return true
	}
	idle()
	return false
}

func (s Service) run(ctx context.Context, d launch.Deps, g game, running bool, exe string, args []string, logFile *os.File) (int, error) {
	w, done, err := s.profileEnv(ctx, d, logFile)
	if err != nil {
		return 0, err
	}
	defer done()
	out := s.out()
	if !running {
		fmt.Fprintln(out, ui.MsgSteamStartingSilent())
		if err := s.startSilent(w, exe); err != nil {
			return 0, err
		}
		if err := s.waitReady(ctx, w); err != nil {
			return 0, err
		}
	}
	appid := strconv.Itoa(g.App.AppID)
	var argv []string
	dir := s.SteamDir()
	if g.Exe == "" {
		fmt.Fprintln(out, ui.MsgSteamApplaunch(g.App.AppID))
		argv = append([]string{exe, "-applaunch", appid}, args...)
	} else {
		var fix, cli config.Settings
		if g.hasFix {
			fix = g.entry.Stateless()
		}
		if len(args) > 0 {
			cli.Args = args
		}
		// From config.toml only env and args: the profile and AppDefaults
		// own the graphics and DLL overrides in this prefix.
		def := d.Global.Defaults
		set := config.Merge(config.Settings{Env: def.Env, Args: def.Args}, fix, cli)
		extra := maps.Clone(w.Extra)
		if extra == nil {
			extra = map[string]string{}
		}
		maps.Copy(extra, set.Env)
		extra["SteamAppId"] = appid
		extra["SteamGameId"] = appid
		w.Extra = extra
		argv = []string{g.Exe}
		// The args of the launch entry in appinfo.vdf come first.
		if p, launchArgs, err := gameExe(g.App, s.appinfo()); err == nil && p == g.Exe {
			argv = append(argv, splitArgs(launchArgs)...)
		}
		argv = append(argv, set.Args...)
		dir = filepath.Dir(g.Exe)
		fmt.Fprintln(out, ui.MsgSteamRunGame(g.App.AppID, g.App.Name))
	}
	fmt.Fprintln(out, ui.MsgRunLog(logFile.Name()))
	cmd := w.Command(ctx, argv...)
	cmd.Dir = dir
	return exitResult(cmd.Run())
}

// startSilent starts Steam in the background with -silent and does not wait
// for it. Steam gets its own copy of the running lock: the lock then lasts
// as long as Steam runs, also after windoof has ended. Steam runs in its own
// process group, so Ctrl-C on the game does not end it.
func (s Service) startSilent(w wine.Env, exe string) error {
	f, err := s.D.Prefixes.RunningFile(PrefixName)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := w.Command(context.Background(), exe, "-silent")
	cmd.Dir = s.SteamDir()
	cmd.ExtraFiles = []*os.File{f}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return ui.ErrSteamStart(err)
	}
	go cmd.Wait()
	return nil
}

// activeProcessKey holds the user that is logged in to the running Steam.
const activeProcessKey = `HKCU\Software\Valve\Steam\ActiveProcess`

// waitReady waits until the Steam that was just started has a logged-in
// user (ActiveUser is set and not 0), so that the game finds Steam. After
// the ready wait time it writes a warning and returns nil: the game is
// started anyway. Only a cancelled ctx is an error.
func (s Service) waitReady(ctx context.Context, w wine.Env) error {
	wctx, cancel := context.WithTimeout(ctx, s.readyWait())
	defer cancel()
	t := time.NewTicker(s.readyInterval())
	defer t.Stop()
	for {
		if s.steamReady(wctx, w) {
			return nil
		}
		select {
		case <-wctx.Done():
			if err := ctx.Err(); err != nil {
				return err
			}
			fmt.Fprintln(s.warn(), ui.MsgSteamNotReady(s.readyWait()))
			return nil
		case <-t.C:
		}
	}
}

// steamReady asks the registry of the prefix for the ActiveUser of Steam.
// The output goes to a file, not a pipe: with a pipe, Wait would also wait
// for a wineserver that the command started.
func (s Service) steamReady(ctx context.Context, w wine.Env) bool {
	f, err := os.CreateTemp(s.prefixDir(), ".windoof-tmp-regquery-")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	defer f.Close()
	cmd := w.Command(ctx, "reg.exe", "query", activeProcessKey, "/v", "ActiveUser")
	cmd.Stdout = f
	cmd.Run() // a missing value is an exit code; only the output counts
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false
	}
	out, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return false
	}
	return activeUser(string(out))
}

// activeUser tells if the output of `reg query ... /v ActiveUser` has a
// value that is not 0.
func activeUser(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || !strings.EqualFold(f[0], "ActiveUser") || !strings.EqualFold(f[1], "REG_DWORD") {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(f[2]), "0x"), 16, 32)
		return err == nil && v != 0
	}
	return false
}

// appinfo is the unix path of Steam's appinfo.vdf.
func (s Service) appinfo() string {
	return filepath.Join(s.SteamDir(), "appcache", "appinfo.vdf")
}

// splitArgs splits the args of a Steam launch entry at spaces. Double
// quotes keep spaces in one arg; the quotes themselves are dropped.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quoted, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
			has = true
		case (r == ' ' || r == '\t') && !quoted:
			if has {
				out = append(out, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has {
		out = append(out, cur.String())
	}
	return out
}
