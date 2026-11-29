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
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// defaultArgs are the Steam start flags if the index has no [steam] table.
var defaultArgs = []string{"-cef-disable-gpu"}

// steamExe returns the unix path of steam.exe in the prefix.
func (s Service) steamExe() (string, error) {
	p := filepath.Join(s.SteamDir(), "steam.exe")
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return "", ui.ErrSteamClientMissing
	}
	return p, nil
}

// openLock is the single-instance lock of Open.
func (s Service) openLock() string { return s.prefixDir() + ".steam-open.lock" }

// startArgs returns the [steam] start flags of the index.
func (s Service) startArgs() []string {
	if s.D.Index != nil && s.D.Index.Steam != nil {
		return s.D.Index.Steam.Args
	}
	return defaultArgs
}

// profileEnv puts the components of the Steam profile in place and returns
// the Wine environment, like `windoof run` does. It holds the prefix lock
// while it does that, and takes the shared running lock before it releases
// the prefix lock, so that an upgrade cannot start in between. The caller
// calls done when its program has ended.
func (s Service) profileEnv(ctx context.Context, d launch.Deps, logFile *os.File) (w wine.Env, done func(), err error) {
	unlock, err := d.Prefixes.Lock(PrefixName)
	if err != nil {
		return wine.Env{}, nil, err
	}
	defer unlock()
	st, err := s.loadState()
	if err != nil {
		return wine.Env{}, nil, err
	}
	if hint := s.outdatedHintFor(st); hint != "" {
		fmt.Fprintln(s.warn(), hint)
	}
	rt, err := launch.EnsureRuntime(ctx, d, st.RuntimeID)
	if err != nil {
		return wine.Env{}, nil, err
	}
	w, err = launch.ProfileEnv(ctx, d, &st, rt, logFile)
	if err != nil {
		return wine.Env{}, nil, errors.Join(err, d.Prefixes.Save(st))
	}
	st.LastUsed = s.now()
	if err := d.Prefixes.Save(st); err != nil {
		return wine.Env{}, nil, err
	}
	done, err = d.Prefixes.MarkRunning(PrefixName)
	if err != nil {
		return wine.Env{}, nil, err
	}
	return w, done, nil
}

// outdatedHint returns the hint to run `windoof upgrade steam`, when the
// index profile has components that the pinned profile of the prefix lacks.
// It is empty when there is nothing to say. It never changes the prefix.
func (s Service) outdatedHint() string {
	st, err := s.loadState()
	if err != nil {
		return ""
	}
	return s.outdatedHintFor(st)
}

func (s Service) outdatedHintFor(st prefix.State) string {
	if s.D.Index == nil {
		return ""
	}
	if missing := st.MissingProfileComponents(s.D.Index); len(missing) > 0 {
		return ui.MsgSteamProfileOutdated(missing)
	}
	return ""
}

// exitResult turns the result of a finished command into its exit code. Only
// a command that could not run is an error.
func exitResult(err error) (int, error) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	return 0, err
}

// Open runs Steam with its UI, as the Mac app does.
//
// Only one Open runs per prefix (a lock file). A second Open only starts
// steam.exe once more, which brings the running Steam to the front. The
// first Open syncs the fixes, starts Steam with the [steam] args and holds
// the shared running lock while Steam runs, so `upgrade` and `rm` refuse.
// A watcher looks for newly installed games every few seconds and applies
// their fixes. When Steam ends, Open waits until all programs in the prefix
// have ended (Steam may restart itself for an update), then stops the
// watcher. A cancelled ctx ends Steam, the watcher and the locks.
func (s Service) Open(ctx context.Context) error {
	if _, err := s.loadState(); err != nil {
		return err
	}
	exe, err := s.steamExe()
	if err != nil {
		return err
	}
	unlock, err := paths.TryLockFile(s.openLock())
	if errors.Is(err, paths.ErrLocked) {
		return s.raise(ctx, exe)
	}
	if err != nil {
		return err
	}
	defer unlock()

	if _, err := s.Sync(ctx); err != nil {
		return err
	}
	d := s.deps()
	logFile, err := launch.OpenLog(d, PrefixName)
	if err != nil {
		return err
	}
	defer logFile.Close()
	if err := s.open(ctx, d, exe, logFile); err != nil {
		return ui.WithLog(err, logFile.Name())
	}
	return nil
}

func (s Service) open(ctx context.Context, d launch.Deps, exe string, logFile *os.File) error {
	w, done, err := s.profileEnv(ctx, d, logFile)
	if err != nil {
		return err
	}
	defer done()
	out := s.out()
	fmt.Fprintln(out, ui.MsgSteamStarting())
	fmt.Fprintln(out, ui.MsgRunLog(logFile.Name()))

	// Steam does not end with ctx at once: after a cancel, it first gets
	// the chance to shut down (see wait).
	steamCtx, kill := context.WithCancel(context.WithoutCancel(ctx))
	defer kill()
	cmd := w.Command(steamCtx, append([]string{exe}, s.startArgs()...)...)
	cmd.Dir = s.SteamDir()
	if err := cmd.Start(); err != nil {
		return ui.ErrSteamStart(err)
	}
	watchCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.watch(watchCtx)
	}()
	// The watcher must be stopped on every path below.
	_, runErr := exitResult(s.wait(ctx, w, exe, cmd, kill))
	var srvErr error
	if ctx.Err() == nil {
		// Steam may restart itself for an update; the watcher keeps
		// running until all programs in the prefix have ended.
		srvErr = w.Server(ctx, "-w").Run()
	}
	stop()
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if runErr != nil {
		return ui.ErrSteamStart(runErr)
	}
	if srvErr != nil {
		return ui.ErrPrefixStep("wineserver", srvErr)
	}
	fmt.Fprintln(out, ui.MsgSteamEnded())
	return nil
}

// wait waits until the Steam command ends. If ctx ends first, it runs
// `steam.exe -shutdown` and gives Steam the cancel wait time to end, then
// calls kill, which ends the command hard.
func (s Service) wait(ctx context.Context, w wine.Env, exe string, cmd *exec.Cmd, kill func()) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cancelWait())
	defer cancel()
	shutdown := w.Command(sctx, exe, "-shutdown")
	shutdown.Dir = s.SteamDir()
	shutdown.Run() // best effort
	select {
	case err := <-done:
		return err
	case <-sctx.Done():
		kill()
		return <-done
	}
}

// watch runs Poll every poll interval until ctx ends. Errors are only
// logged by Poll itself: the watcher must keep running.
func (s Service) watch(ctx context.Context) {
	t := time.NewTicker(s.pollInterval())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Poll(ctx)
		}
	}
}

// raise starts steam.exe once more, with the [steam] args. A running Steam then comes to the front
// and the new process ends at once.
func (s Service) raise(ctx context.Context, exe string) error {
	d := s.deps()
	fmt.Fprintln(s.out(), ui.MsgSteamRaise())
	logFile, err := launch.OpenLog(d, PrefixName)
	if err != nil {
		return err
	}
	defer logFile.Close()
	w, done, err := s.profileEnv(ctx, d, logFile)
	if err != nil {
		return ui.WithLog(err, logFile.Name())
	}
	defer done()
	cmd := w.Command(ctx, append([]string{exe}, s.startArgs()...)...)
	cmd.Dir = s.SteamDir()
	if _, err := exitResult(cmd.Run()); err != nil {
		return ui.WithLog(ui.ErrSteamStart(err), logFile.Name())
	}
	return nil
}

// Stop quits Steam: it runs `steam.exe -shutdown`, waits up to the stop
// wait time until all programs in the prefix have ended, and then runs
// `wineserver -k` for anything that is left. If nothing runs in the prefix
// (no Open and no running lock), it only says so. It needs no index.
func (s Service) Stop(ctx context.Context) error {
	st, err := s.loadState()
	if err != nil {
		return err
	}
	exe, err := s.steamExe()
	if err != nil {
		return err
	}
	if !s.steamRunning() {
		fmt.Fprintln(s.out(), ui.MsgSteamNotRunning())
		return nil
	}
	d := s.deps()
	// Only the installed runtime: Stop needs no index and no network. A
	// running Steam has its runtime on disk.
	rt, err := launch.LoadRuntime(ctx, d, st.RuntimeID)
	if err != nil {
		return err
	}
	logFile, err := launch.OpenLog(d, PrefixName)
	if err != nil {
		return err
	}
	defer logFile.Close()
	// The plain runtime is enough: these commands only talk to the
	// running Steam and wineserver.
	w := wine.Env{Runtime: rt, Prefix: s.prefixDir(), Log: logFile}
	if st.WoW64New {
		w.Arch = "wow64"
	}
	fmt.Fprintln(s.out(), ui.MsgSteamStopping())
	cmd := w.Command(ctx, exe, "-shutdown")
	cmd.Dir = s.SteamDir()
	if _, err := exitResult(cmd.Run()); err != nil {
		return ui.WithLog(ui.ErrSteamStart(err), logFile.Name())
	}
	waitCtx, cancel := context.WithTimeout(ctx, s.stopWait())
	// A timeout is no error: -k below ends what is left.
	w.Server(waitCtx, "-w").Run()
	timedOut := errors.Is(waitCtx.Err(), context.DeadlineExceeded)
	cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	if timedOut {
		fmt.Fprintln(s.out(), ui.MsgSteamStopForce())
	}
	// -k fails when no wineserver is left; only a failed start counts.
	if _, err := exitResult(w.Server(ctx, "-k").Run()); err != nil {
		return ui.WithLog(ui.ErrPrefixStep("wineserver", err), logFile.Name())
	}
	return nil
}
