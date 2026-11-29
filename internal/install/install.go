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

// Package install runs a Windows setup program in a prefix and finds out
// which program it installed.
package install

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/lnk"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// Shortcuts returns all shortcuts of a prefix that point to a .exe file, as a
// map from the .lnk path to the Windows path of the target. Shortcuts that
// cannot be read and shortcuts of uninstallers are skipped.
func Shortcuts(prefixDir string) (map[string]string, error) {
	c := filepath.Join(prefixDir, "drive_c")
	var files []string
	roots := []string{filepath.Join(c, "ProgramData", "Microsoft", "Windows", "Start Menu", "Programs")}
	users, err := filepath.Glob(filepath.Join(c, "users", "*"))
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		roots = append(roots, filepath.Join(u, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs"))
		desk, err := filepath.Glob(filepath.Join(u, "Desktop", "*.lnk"))
		if err != nil {
			return nil, err
		}
		files = append(files, desk...)
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if p == root {
					return nil // the folder does not exist
				}
				return err
			}
			if !e.IsDir() && strings.EqualFold(filepath.Ext(p), ".lnk") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	out := map[string]string{}
	for _, f := range files {
		target, err := lnk.Target(f)
		if err != nil || !strings.EqualFold(filepath.Ext(target), ".exe") || isUninstaller(f, target) {
			continue
		}
		out[f] = target
	}
	return out, nil
}

// isUninstaller reports whether a shortcut belongs to an uninstaller: its
// target is unins*.exe or uninstall*.exe, or its name starts with "Uninstall".
func isUninstaller(link, winTarget string) bool {
	base := winTarget
	if i := strings.LastIndexAny(base, `\/`); i >= 0 {
		base = base[i+1:]
	}
	base = strings.ToLower(base)
	if strings.HasPrefix(base, "unins") || strings.HasPrefix(base, "uninstall") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(filepath.Base(link)), "uninstall")
}

// newTargets returns the sorted, distinct targets of shortcuts that are new
// or that point somewhere else than before.
func newTargets(before, after map[string]string) []string {
	var out []string
	for p, target := range after {
		if old, ok := before[p]; ok && old == target {
			continue
		}
		if !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	slices.Sort(out)
	return out
}

// Options changes how Run installs.
type Options struct {
	// RunInstaller runs the setup in Wine even for Inno Setup installers.
	RunInstaller bool
	// LookPath finds innoextract. nil means exec.LookPath.
	LookPath func(string) (string, error)
	// Exe is the Windows path of the program to register. When it is set,
	// it wins over the program that was found, and the file must exist.
	Exe string
}

// Run installs setup (an .exe or .msi) into the prefix name and registers the
// installed program as the app name. The prefix lock is held for the whole
// installation. An Inno Setup (GOG) installer is unpacked with innoextract
// instead of run in Wine, unless opts.RunInstaller is set. choose is called
// when the program is not clear: with the sorted options if there are
// several, with nil if there is none (the answer is then a Windows path that
// must exist).
func Run(ctx context.Context, d launch.Deps, setup, name string, choose func(opts []string) (string, error), opts Options) (apps.App, error) {
	if err := prefix.ValidName(name); err != nil {
		return apps.App{}, err
	}
	setup, err := filepath.Abs(setup)
	if err != nil {
		return apps.App{}, err
	}
	if _, err := os.Stat(setup); err != nil {
		return apps.App{}, err
	}
	logFile, err := launch.OpenLog(d, name)
	if err != nil {
		return apps.App{}, err
	}
	defer logFile.Close()
	app, err := run(ctx, d, setup, name, choose, opts, logFile)
	return app, ui.WithLog(err, logFile.Name())
}

func run(ctx context.Context, d launch.Deps, setup, name string, choose func(opts []string) (string, error), o Options, logFile *os.File) (apps.App, error) {
	// Check for innoextract before Prepare, so that no prefix is made when
	// it is missing.
	tool, err := innoTool(ctx, setup, o, logFile)
	if err != nil {
		return apps.App{}, err
	}
	st, rt, release, err := launch.Prepare(ctx, d, name, "", "app", logFile)
	if err != nil {
		return apps.App{}, err
	}
	defer release()
	prefixDir := d.Layout.Prefix(name)
	var out io.Writer = io.Discard
	if d.Out != nil {
		out = d.Out
	}

	var app apps.App
	register := func(winPath string, opts []string) error {
		switch {
		case o.Exe != "":
			// An explicit program wins over the one that was found.
			if _, err := apps.WinToUnix(prefixDir, o.Exe); err != nil {
				return err
			}
			winPath = o.Exe
		case winPath == "":
			var err error
			if winPath, err = pick(prefixDir, opts, choose); err != nil {
				return err
			}
		}
		app = apps.App{Name: name, Prefix: name, WinPath: winPath}
		return d.Apps.Put(app)
	}
	if tool != "" {
		if _, err := io.WriteString(out, ui.MsgInstallUnpacking(setup, name)+"\n"+ui.MsgRunLog(logFile.Name())+"\n"); err != nil {
			return apps.App{}, err
		}
		// On an error, unpackInno takes the game files back out.
		err = unpackInno(ctx, tool, setup, prefixDir, name, logFile, register)
	} else {
		w := wine.Env{Runtime: rt, Prefix: prefixDir, Log: logFile}
		if st.WoW64New {
			w.Arch = "wow64"
		}
		var opts []string
		if opts, err = runSetup(ctx, w, setup, name, out, logFile.Name()); err == nil {
			err = register("", opts)
		}
	}
	if err != nil {
		return apps.App{}, err
	}
	return app, nil
}

// runSetup runs setup in Wine and returns the targets of the new shortcuts.
func runSetup(ctx context.Context, w wine.Env, setup, name string, out io.Writer, logPath string) ([]string, error) {
	before, err := Shortcuts(w.Prefix)
	if err != nil {
		return nil, err
	}
	argv := []string{setup}
	if strings.EqualFold(filepath.Ext(setup), ".msi") {
		argv = []string{"msiexec", "/i", wine.ZPath(setup)}
	}
	cmd := w.Command(ctx, argv...)
	cmd.Dir = filepath.Dir(setup)
	if _, err := io.WriteString(out, ui.MsgInstallRunning(setup, name)+"\n"+ui.MsgRunLog(logPath)+"\n"); err != nil {
		return nil, err
	}
	if err := wine.InstallerResult(cmd.Run()); err != nil {
		return nil, ui.ErrPrefixStep("setup", err)
	}
	// Installers may start helper processes that outlive the setup.
	if err := w.Server(ctx, "-w").Run(); err != nil {
		return nil, ui.ErrPrefixStep("wineserver -w", err)
	}
	after, err := Shortcuts(w.Prefix)
	if err != nil {
		return nil, err
	}
	return newTargets(before, after), nil
}

// pick returns the program to register. One option is taken without a
// question. With none, choose gets nil and its answer must exist.
func pick(prefixDir string, opts []string, choose func(opts []string) (string, error)) (string, error) {
	switch len(opts) {
	case 1:
		return opts[0], nil
	case 0:
		winPath, err := choose(nil)
		if err != nil {
			return "", err
		}
		if _, err := apps.WinToUnix(prefixDir, winPath); err != nil {
			return "", err
		}
		return winPath, nil
	default:
		return choose(opts)
	}
}

// SetExe registers winPath as the program of the app name. The prefix name
// must exist and the file must be there.
func SetExe(d launch.Deps, name, winPath string) error {
	if err := prefix.ValidName(name); err != nil {
		return err
	}
	if !d.Prefixes.Exists(name) {
		return ui.ErrPrefixMissing(name)
	}
	if _, err := apps.WinToUnix(d.Layout.Prefix(name), winPath); err != nil {
		return err
	}
	return d.Apps.Put(apps.App{Name: name, Prefix: name, WinPath: winPath})
}
