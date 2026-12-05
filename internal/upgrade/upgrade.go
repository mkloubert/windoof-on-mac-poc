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

// Package upgrade changes the frozen parts of a prefix on request: its
// runtime, its components and its stateful fixes.
package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

const gptkName = "d3dmetal"

// serverWait is how long the upgrade waits for the Wine programs that
// wineboot started (autostart programs such as Steam) before it stops them.
var serverWait = 20 * time.Second

// Options says what to upgrade. If nothing is set, everything is.
type Options struct {
	Runtime    string // runtime spec; empty: keep the runtime
	Components bool
	Fixes      bool
}

// prefixDLLPaths returns the files the pinned components write into the
// prefix, relative to the prefix. Components that are not available are
// skipped: nothing is known about their files.
func prefixDLLPaths(ctx context.Context, d launch.Deps, st prefix.State) ([]string, error) {
	var out []string
	for _, name := range sortedKeys(st.Components) {
		ver := st.Components[name]
		if !d.Components.Available(name, ver) {
			continue
		}
		c, err := d.Components.Ensure(ctx, name, ver)
		if err != nil {
			return nil, err
		}
		out = append(out, dllPaths(c)...)
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// newVersions returns the versions the pinned components move to, after
// making sure they are installed. Components the index does not know stay as
// they are. D3DMetal moves to the newest installed version.
func newVersions(ctx context.Context, d launch.Deps, st prefix.State) (map[string]string, error) {
	out := map[string]string{}
	if d.Index == nil {
		return out, nil
	}
	for _, name := range sortedKeys(st.Components) {
		if name == gptkName {
			if !d.Components.Available(name, "") {
				continue
			}
			c, err := d.Components.Ensure(ctx, name, "")
			if err != nil {
				return nil, err
			}
			out[name] = c.Manifest.Version
			continue
		}
		m, ok := d.Index.Component(name, "")
		if !ok {
			continue
		}
		if _, err := d.Components.Ensure(ctx, name, m.Version); err != nil {
			return nil, err
		}
		out[name] = m.Version
	}
	return out, nil
}

// Run upgrades the prefix name and returns a summary of the changes. It
// holds the prefix lock for the whole upgrade and refuses to start while a
// program runs in the prefix. Before it changes anything, it writes a backup
// that `Manager.Rollback` can restore. The output of the Wine steps goes to
// the log of the prefix.
//
// In the Steam prefix, `windoof steam sync` applies the fixes: an explicit
// Fixes is refused there, and the default upgrade skips them. Components
// also takes the graphics profile of the prefix again from the index.
func Run(ctx context.Context, d launch.Deps, name string, o Options) (string, error) {
	all := o.Runtime == "" && !o.Components && !o.Fixes
	if all {
		o.Components, o.Fixes = true, true
	}
	if err := prefix.ValidName(name); err != nil {
		return "", err
	}
	if !d.Prefixes.Exists(name) {
		return "", ui.ErrPrefixMissing(name)
	}
	unlock, err := d.Prefixes.Lock(name)
	if err != nil {
		return "", err
	}
	defer unlock()
	idle, err := d.Prefixes.LockIdle(name)
	if err != nil {
		return "", err
	}
	defer idle()
	st, err := d.Prefixes.Load(name)
	if err != nil {
		return "", err
	}
	steamFixes := false
	if st.Kind == prefix.KindSteam && o.Fixes {
		if !all {
			return "", ui.ErrUpgradeSteamFixes
		}
		o.Fixes, steamFixes = false, true
	}
	logFile, err := launch.OpenLog(d, name)
	if err != nil {
		return "", err
	}
	defer logFile.Close()
	sum, backedUp, err := run(ctx, d, st, o, logFile)
	if err == nil && steamFixes {
		sum += "\n" + ui.MsgUpgradeSteamFixes
	}
	if err != nil {
		err = ui.WithLog(err, logFile.Name())
		if backedUp {
			err = ui.ErrAfterBackup(err, name)
		}
	}
	return sum, err
}

// run does the upgrade. backedUp says whether the backup was written.
func run(ctx context.Context, d launch.Deps, st prefix.State, o Options, log io.Writer) (summary string, backedUp bool, err error) {
	name := st.Name

	// Get everything from the network first, so that a failed download
	// leaves neither a changed prefix nor a useless backup.
	var newRT runtime.Runtime
	if o.Runtime != "" {
		if newRT, err = d.Runtimes.Ensure(ctx, o.Runtime); err != nil {
			return "", backedUp, err
		}
	}
	var versions map[string]string
	if o.Components {
		if versions, err = newVersions(ctx, d, st); err != nil {
			return "", backedUp, err
		}
	}
	extra, err := prefixDLLPaths(ctx, d, st)
	if err != nil {
		return "", backedUp, err
	}
	if o.Components {
		// The new versions may write other file names.
		for _, comp := range sortedKeys(versions) {
			c, err := d.Components.Ensure(ctx, comp, versions[comp])
			if err != nil {
				return "", backedUp, err
			}
			extra = append(extra, dllPaths(c)...)
		}
	}

	prefixDir := d.Layout.Prefix(name)
	rt := newRT
	if o.Runtime == "" {
		// Installs the runtime of the prefix again if it was removed.
		if rt, err = launch.EnsureRuntime(ctx, d, st.RuntimeID); err != nil {
			return "", backedUp, err
		}
	}
	w := wine.Env{Runtime: rt, Prefix: prefixDir, Log: log}
	if st.WoW64New { // an existing prefix is not converted
		w.Arch = "wow64"
	}

	// Wine writes the registry files when it stops. Stop it first, so that
	// the backup holds the current files. The old runtime must stop it; if
	// it is missing or broken, no wineserver of it can run.
	oldW, canStop := w, true
	if o.Runtime != "" {
		old, err := launch.LoadRuntime(ctx, d, st.RuntimeID)
		oldW.Runtime, canStop = old, err == nil
	}
	if canStop {
		if err := stopServer(ctx, oldW); err != nil {
			return "", backedUp, err
		}
	}

	var sum []string
	backup, err := d.Prefixes.Backup(st, extra)
	if err != nil {
		return "", backedUp, err
	}
	backedUp = true
	sum = append(sum, ui.MsgUpgradeBackup(backup))

	if o.Runtime != "" {
		if err := wineboot(ctx, w); err != nil {
			return "", backedUp, err
		}
		sum = append(sum, ui.MsgUpgradeRuntime(st.RuntimeID, rt.ID))
		st.RuntimeID = rt.ID
	}
	if o.Components {
		if st.Components == nil {
			st.Components = map[string]string{}
		}
		for _, c := range sortedKeys(versions) {
			if old := st.Components[c]; old == versions[c] {
				sum = append(sum, ui.MsgUpgradeComponentSame(c, old))
			} else {
				sum = append(sum, ui.MsgUpgradeComponent(c, old, versions[c]))
			}
			st.Components[c] = versions[c]
		}
		if st.UsesProfile() && st.Profile != "" {
			line, err := repinProfile(d, &st, rt.Dir)
			if err != nil {
				return "", backedUp, errors.Join(err, d.Prefixes.Save(st))
			}
			sum = append(sum, line)
		}
	}
	if o.Fixes {
		line, err := reapplyFix(ctx, d, &st, w)
		if err != nil {
			// Keep the steps that are done.
			return "", backedUp, errors.Join(err, d.Prefixes.Save(st))
		}
		sum = append(sum, line)
	}
	if err := d.Prefixes.Save(st); err != nil {
		return "", backedUp, err
	}
	return strings.Join(sum, "\n"), backedUp, nil
}

// repinProfile takes the pinned profile of st again from the index: its
// components and filters. Prefix DLLs that the new filter of a component no
// longer uses are made Wine's own again (only files that are still the
// component's own bytes; see component.RestorePrefixDLLs). A profile the
// index no longer has stays pinned as it is. runtimeDir is the base runtime.
// It returns a line for the summary. The caller saves st.
func repinProfile(d launch.Deps, st *prefix.State, runtimeDir string) (string, error) {
	if d.Index == nil {
		// Nothing is known about the profile: it stays as it is.
		return ui.MsgUpgradeProfileNoIndex(st.Profile), nil
	}
	p, ok := d.Index.Profile(st.Profile)
	if !ok {
		return ui.MsgUpgradeProfileGone(st.Profile), nil
	}
	old := st.ProfileFilters
	st.PinProfile(p)
	prefixDir := d.Layout.Prefix(st.Name)
	for _, name := range slices.Sorted(maps.Keys(old)) {
		next, kept := st.ProfileFilters[name]
		if !kept {
			// The next run undoes all DLLs of a component it does not use.
			continue
		}
		for _, c := range d.Components.InstalledVersions(name) {
			dropped := droppedDLLs(c, old[name].PrefixDLLs, next.PrefixDLLs)
			if len(dropped) == 0 {
				continue
			}
			if _, err := component.RestorePrefixDLLsOnly(prefixDir, runtimeDir, c, dropped); err != nil {
				return "", err
			}
		}
	}
	return ui.MsgUpgradeProfile(st.Profile), nil
}

// droppedDLLs returns the base names of the prefix DLLs of c that the filter
// before used and the filter now does not. A nil filter means all DLLs.
func droppedDLLs(c component.Installed, before, now []string) []string {
	in := func(list []string, name string) bool {
		return list == nil || slices.ContainsFunc(list, func(n string) bool { return strings.EqualFold(n, name) })
	}
	out := []string{}
	for _, arch := range []string{"x86_64", "i386"} {
		for _, rel := range c.Manifest.PrefixDLLs[arch] {
			name := filepath.Base(rel)
			if in(before, name) && !in(now, name) && !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

func dllPaths(c component.Installed) []string {
	var out []string
	for arch, dir := range map[string]string{"x86_64": "drive_c/windows/system32", "i386": "drive_c/windows/syswow64"} {
		for _, rel := range c.Manifest.PrefixDLLs[arch] {
			out = append(out, dir+"/"+filepath.Base(rel))
		}
	}
	slices.Sort(out)
	return out
}

// stopServer runs "wineserver -k". A wineserver that is not running makes it
// exit with an error; that is not a failure here.
func stopServer(ctx context.Context, w wine.Env) error {
	err := w.Server(ctx, "-k").Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil
	}
	return err
}

// wineboot updates the prefix to the Wine version of w and waits until it is
// done. wineboot -u also starts the autostart programs of the prefix (the Run
// keys; Steam adds itself there), and they do not end by themselves. No other
// program can run now (the upgrade holds the prefix lock and the idle lock),
// so after serverWait the programs that are left are stopped.
func wineboot(ctx context.Context, w wine.Env) error {
	if err := w.Command(ctx, "wineboot", "-u").Run(); err != nil {
		return ui.ErrPrefixStep("wineboot -u", err)
	}
	wctx, cancel := context.WithTimeout(ctx, serverWait)
	defer cancel()
	srv := w.Server(wctx, "-w")
	// With a log that is not a file, Wait would also wait for the output
	// of children of the killed command.
	srv.WaitDelay = time.Second
	err := srv.Run()
	if ctx.Err() == nil && errors.Is(wctx.Err(), context.DeadlineExceeded) {
		if w.Log != nil {
			fmt.Fprintln(w.Log, ui.MsgUpgradeServerWaitTimeout(serverWait))
		}
		if err := stopServer(ctx, w); err != nil {
			return ui.ErrPrefixStep("wineserver -k", err)
		}
		return nil
	}
	if err != nil {
		return ui.ErrPrefixStep("wineserver -w", err)
	}
	return nil
}

// reapplyFix looks up the fix of the last program and applies it again. It
// returns a line for the summary.
func reapplyFix(ctx context.Context, d launch.Deps, st *prefix.State, w wine.Env) (string, error) {
	if st.LastExe == "" {
		return ui.MsgUpgradeFixesNoExe, nil
	}
	sum, err := fileSHA(st.LastExe)
	if errors.Is(err, os.ErrNotExist) {
		return ui.MsgUpgradeFixesNoExe, nil
	}
	if err != nil {
		return "", err
	}
	info, err := peinfo.Read(st.LastExe)
	if err != nil {
		info = peinfo.Info{}
	}
	if d.Index == nil {
		return ui.MsgUpgradeFixesNoMatch, nil
	}
	entry, ok := d.Index.Fixes.Lookup(fixes.Query{SHA256: sum, ExeName: filepath.Base(st.LastExe), Product: info.Product})
	if !ok {
		return ui.MsgUpgradeFixesNoMatch, nil
	}
	delete(st.AppliedFixes, entry.ID)
	if _, err := prefix.ApplyStateful(ctx, st, entry, w, d.DepInstaller); err != nil {
		return "", err
	}
	return ui.MsgUpgradeFix(entry.ID, entry.Revision), nil
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
