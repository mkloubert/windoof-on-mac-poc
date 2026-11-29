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
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// setupName is the file name the Steam installer runs under.
const setupName = "SteamSetup.exe"

// Setup installs Steam into the prefix "steam", or repairs it.
//
// A new prefix gets the default runtime of the index and the "steam"
// profile, both pinned. Setup then installs the profile's components,
// downloads SteamSetup.exe (checked against the SHA-256 of the index), runs
// it with the setup args and sets the [steam] registry values and Windows
// version. Running it again runs the installer again and sets the values
// again. It never deletes the Steam library or other files. It refuses
// while a program runs in the prefix.
func (s Service) Setup(ctx context.Context) error {
	d := s.deps()
	if d.Index == nil || d.Index.Steam == nil {
		return ui.ErrSteamNoIndexEntry
	}
	prof, ok := d.Index.Profile(ProfileName)
	if !ok {
		return ui.ErrProfileUnknown(ProfileName)
	}
	logFile, err := launch.OpenLog(d, PrefixName)
	if err != nil {
		return err
	}
	defer logFile.Close()
	if err := s.setup(ctx, d, *d.Index.Steam, prof, logFile); err != nil {
		return ui.WithLog(err, logFile.Name())
	}
	return nil
}

func (s Service) setup(ctx context.Context, d launch.Deps, m index.SteamManifest, prof index.ProfileManifest, logFile *os.File) error {
	out := s.out()
	// A new prefix gets the default runtime of the index. Only without one
	// does the config's default_runtime count (empty spec).
	create := ""
	if rt, ok := d.Index.DefaultRuntime(); ok {
		create = rt.ID
	}
	// Creating a prefix deletes a folder without prefix.json first. Never
	// let that delete a Steam library.
	if !d.Prefixes.Exists(PrefixName) {
		if _, err := os.Lstat(filepath.Join(s.SteamDir(), "steamapps")); err == nil {
			return ui.ErrSteamPrefixNoState(s.prefixDir())
		}
	}
	fmt.Fprintln(out, ui.MsgSteamInstalling(PrefixName))
	st, rt, release, err := launch.PrepareCreate(ctx, d, PrefixName, create, prefix.KindSteam, logFile)
	if err != nil {
		return err
	}
	defer release()
	if st.Kind != prefix.KindSteam {
		return ui.ErrSteamPrefixKind(PrefixName, st.Kind)
	}
	// Steam must not run while its installer runs.
	idle, err := d.Prefixes.LockIdle(PrefixName)
	if err != nil {
		return err
	}
	defer idle()

	if len(st.ProfileFilters) == 0 {
		// A new prefix: pin the profile now, so the first start does not
		// pin a profile of a later index.
		st.PinProfile(prof)
	}
	w, err := launch.ProfileEnv(ctx, d, &st, rt, logFile)
	if err != nil {
		return errors.Join(err, d.Prefixes.Save(st))
	}
	if err := d.Prefixes.Save(st); err != nil {
		return err
	}

	fmt.Fprintln(out, ui.MsgSteamDownloading())
	cached, err := d.Components.Fetcher.Fetch(ctx, m.SetupURL, m.SetupSHA256)
	if err != nil {
		return err
	}
	if err := s.runSetup(ctx, w, cached, m.SetupArgs); err != nil {
		return err
	}
	if fi, err := os.Stat(filepath.Join(s.SteamDir(), "steam.exe")); err != nil || !fi.Mode().IsRegular() {
		return ui.ErrSteamSetupNoExe
	}

	// A repair sets the values of the same revision again. A newer
	// revision is applied with a backup first, like sync does.
	e := steamEntry(m)
	old, had := st.AppliedFixes[e.ID]
	if had && old >= e.Revision {
		delete(st.AppliedFixes, e.ID)
	}
	if _, err := prefix.ApplyStatefulAuto(ctx, d.Prefixes, &st, e, 0, "", w, nil); err != nil {
		if had {
			st.AppliedFixes[e.ID] = old
		}
		return errors.Join(err, d.Prefixes.Save(st))
	}
	if v := m.WindowsVersion; v != "" {
		if err := prefix.SetWindowsVersion(ctx, &st, w, v); err != nil {
			return errors.Join(err, d.Prefixes.Save(st))
		}
	}
	st.LastUsed = s.now()
	if err := d.Prefixes.Save(st); err != nil {
		return err
	}
	fmt.Fprintln(out, ui.MsgSteamInstalled(s.SteamDir()))
	fmt.Fprintln(out, ui.MsgRunLog(logFile.Name()))
	return nil
}

// runSetup copies the downloaded installer to a temporary folder in the
// prefix as SteamSetup.exe, runs it with args and waits until all Wine
// processes of the installer have ended.
func (s Service) runSetup(ctx context.Context, w wine.Env, cached string, args []string) error {
	tmp, err := os.MkdirTemp(s.prefixDir(), ".windoof-tmp-steamsetup-")
	if err != nil {
		return err
	}
	exe := filepath.Join(tmp, setupName)
	// Only the two paths made here are removed; never a whole tree.
	defer func() {
		for _, p := range []string{exe, tmp} {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) && w.Log != nil {
				fmt.Fprintln(w.Log, ui.ErrSteamSetupCleanup(p, err))
			}
		}
	}()
	if err := copyFile(cached, exe); err != nil {
		return err
	}
	cmd := w.Command(ctx, append([]string{exe}, args...)...)
	cmd.Dir = tmp
	if err := wine.InstallerResult(cmd.Run()); err != nil {
		return ui.ErrSteamSetupStep(err)
	}
	// The installer may start more processes; wait for them, but not
	// forever: the installer may leave a program (such as Steam) running.
	wctx, cancel := context.WithTimeout(ctx, s.setupWait())
	defer cancel()
	srv := w.Server(wctx, "-w")
	srv.WaitDelay = time.Second
	err = srv.Run()
	if ctx.Err() == nil && errors.Is(wctx.Err(), context.DeadlineExceeded) {
		note := ui.MsgSteamSetupWaitTimeout(s.setupWait())
		if w.Log != nil {
			fmt.Fprintln(w.Log, note)
		}
		fmt.Fprintln(s.out(), note)
		return nil
	}
	if err != nil {
		return ui.ErrPrefixStep("wineserver", err)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
