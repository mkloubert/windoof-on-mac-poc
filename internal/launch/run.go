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

// Package launch starts Windows programs: it resolves the target, prepares
// the prefix, picks the graphics backend and runs the program under Wine.
package launch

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

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/backend"
	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

const (
	overrideFile = "windoof.toml"
	keepLogs     = 10
	pathSpec     = "path:"
	sourceGPTK   = "user-gptk"
)

// Deps holds everything a command needs to work with prefixes.
type Deps struct {
	Layout       paths.Layout
	Global       config.Global
	Index        *index.Index
	Runtimes     runtime.Store
	Components   component.Store
	Prefixes     prefix.Manager
	DepInstaller prefix.DepInstaller
	Apps         apps.Registry
	Out          io.Writer // status output
	Now          func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) out() io.Writer {
	if d.Out != nil {
		return d.Out
	}
	return io.Discard
}

// Request describes one `windoof run`.
type Request struct {
	Target      string         // path of a .exe/.msi/.bat/.cmd, or an app name
	Gfx         config.Backend // empty: not set on the command line
	PrefixName  string         // empty: automatic
	RuntimeSpec string         // empty: not set on the command line
	Args        []string
	Verbose     bool // also copy the program output to Stdout/Stderr
	Stdout      io.Writer
	Stderr      io.Writer
}

type target struct {
	path     string // absolute Unix path of the program
	prefix   string
	kind     string // "auto" or "app"
	override string // path of the windoof.toml for this target
}

var runnable = []string{".exe", ".msi", ".bat", ".cmd"}

func resolve(d Deps, r Request) (target, error) {
	if slices.Contains(runnable, strings.ToLower(filepath.Ext(r.Target))) {
		if fi, err := os.Stat(r.Target); err == nil && !fi.IsDir() {
			abs, err := filepath.Abs(r.Target)
			if err != nil {
				return target{}, err
			}
			name := r.PrefixName
			if name == "" {
				name = prefix.AutoName(filepath.Dir(abs))
			}
			if err := prefix.ValidName(name); err != nil {
				return target{}, err
			}
			return target{path: abs, prefix: name, kind: "auto", override: filepath.Join(filepath.Dir(abs), overrideFile)}, nil
		}
	}
	a, ok, err := d.Apps.Get(r.Target)
	if err != nil {
		return target{}, err
	}
	if !ok {
		return target{}, ui.ErrTargetNotFoundNamed(r.Target)
	}
	name := a.Prefix
	if r.PrefixName != "" {
		name = r.PrefixName
	}
	if err := prefix.ValidName(name); err != nil {
		return target{}, err
	}
	p, err := apps.WinToUnix(d.Layout.Prefix(name), a.WinPath)
	if err != nil {
		return target{}, err
	}
	return target{path: p, prefix: name, kind: "app", override: filepath.Join(d.Layout.Prefix(name), overrideFile)}, nil
}

// sameRuntime reports whether a runtime spec names the runtime with the given ID.
func sameRuntime(spec, id string) bool {
	if dir, ok := strings.CutPrefix(spec, pathSpec); ok {
		return pathSpec+filepath.Clean(dir) == id
	}
	return spec == id
}

// LoadRuntime returns the runtime with the given ID, which can be a path:
// runtime. It does not download anything for IDs that are not installed.
func LoadRuntime(ctx context.Context, d Deps, id string) (runtime.Runtime, error) {
	return loadRuntime(ctx, d, id)
}

func loadRuntime(ctx context.Context, d Deps, id string) (runtime.Runtime, error) {
	// path: runtimes have no runtime.json; they are resolved again.
	if strings.HasPrefix(id, pathSpec) {
		return d.Runtimes.Ensure(ctx, id)
	}
	return d.Runtimes.Load(id)
}

// EnsureRuntime returns the runtime with the given ID and installs the same
// runtime again if it was removed (path: runtimes are resolved again). It is
// for existing prefixes, which keep their runtime ID: an empty ID is an error
// and never selects the default runtime.
func EnsureRuntime(ctx context.Context, d Deps, id string) (runtime.Runtime, error) {
	if id == "" {
		return runtime.Runtime{}, ui.ErrRuntimeUnknown(id)
	}
	return d.Runtimes.Ensure(ctx, id)
}

// pinDefaults returns the component versions a new prefix starts with: the
// index default of every downloadable component and the installed D3DMetal.
func pinDefaults(ctx context.Context, d Deps) (map[string]string, error) {
	pinned := map[string]string{}
	if d.Index == nil {
		return pinned, nil
	}
	for _, c := range d.Index.Components {
		switch {
		case c.Source == sourceGPTK:
			if !d.Components.Available(c.Name, "") {
				continue
			}
			inst, err := d.Components.Ensure(ctx, c.Name, "")
			if err != nil {
				return nil, err
			}
			pinned[c.Name] = inst.Manifest.Version
		case c.Default:
			pinned[c.Name] = c.Version
		}
	}
	return pinned, nil
}

// Prepare makes sure the prefix exists and returns its state and runtime.
// A new prefix is created with the runtime rtSpec (empty: the default). For
// an existing prefix, a rtSpec that names another runtime fails with
// ui.ErrRuntimeFrozen. Prepare holds the prefix lock; the caller must call
// the returned function to release it. The output of the Wine steps goes to
// log (nil: nowhere).
func Prepare(ctx context.Context, d Deps, prefixName, rtSpec string, kind string, log io.Writer) (prefix.State, runtime.Runtime, func(), error) {
	return prepare(ctx, d, prefixName, rtSpec, rtSpec, kind, log)
}

// PrepareCreate is Prepare for a prefix whose runtime must not be checked:
// create (empty: the default) is used only when the prefix is new, and an
// existing prefix keeps its runtime.
func PrepareCreate(ctx context.Context, d Deps, prefixName, create string, kind string, log io.Writer) (prefix.State, runtime.Runtime, func(), error) {
	return prepare(ctx, d, prefixName, "", create, kind, log)
}

// prepare is Prepare with two specs: want is checked against an existing
// prefix, create is used for a new one.
func prepare(ctx context.Context, d Deps, name, want, create, kind string, log io.Writer) (prefix.State, runtime.Runtime, func(), error) {
	if err := prefix.ValidName(name); err != nil {
		return prefix.State{}, runtime.Runtime{}, nil, err
	}
	d.Prefixes.Log = log // d is a copy
	unlock, err := d.Prefixes.Lock(name)
	if err != nil {
		return prefix.State{}, runtime.Runtime{}, nil, err
	}
	st, rt, err := ensurePrefix(ctx, d, name, want, create, kind)
	if err != nil {
		unlock()
		return prefix.State{}, runtime.Runtime{}, nil, err
	}
	return st, rt, unlock, nil
}

func ensurePrefix(ctx context.Context, d Deps, name, want, create, kind string) (prefix.State, runtime.Runtime, error) {
	if d.Prefixes.Exists(name) {
		st, err := d.Prefixes.Load(name)
		if err != nil {
			return prefix.State{}, runtime.Runtime{}, err
		}
		if want != "" && !sameRuntime(want, st.RuntimeID) {
			return prefix.State{}, runtime.Runtime{}, ui.ErrRuntimeFrozenFor(name, st.RuntimeID, want)
		}
		rt, err := EnsureRuntime(ctx, d, st.RuntimeID)
		return st, rt, err
	}
	rt, err := d.Runtimes.Ensure(ctx, create)
	if err != nil {
		return prefix.State{}, runtime.Runtime{}, err
	}
	pinned, err := pinDefaults(ctx, d)
	if err != nil {
		return prefix.State{}, runtime.Runtime{}, err
	}
	st, err := d.Prefixes.Create(ctx, name, kind, rt, pinned)
	return st, rt, err
}

// FileSHA returns the SHA-256 of the file at path as lower-case hex.
func FileSHA(path string) (string, error) { return fileSHA(path) }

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

// Run starts the program of r and waits until it ends. It returns the exit
// code of the program.
//
// The prefix lock is held while the prefix is created and the components and
// fixes are put in place. It is released before the program starts, so that
// `windoof kill` or a second program in the same prefix is not blocked for the
// whole session.
func Run(ctx context.Context, d Deps, r Request) (int, error) {
	tg, err := resolve(d, r)
	if err != nil {
		return 0, err
	}
	sum, err := fileSHA(tg.path)
	if err != nil {
		return 0, err
	}
	info, err := peinfo.Read(tg.path)
	if err != nil || info.Arch == "" {
		info.Arch = peinfo.Unknown
	}
	var db *fixes.DB
	if d.Index != nil {
		db = d.Index.Fixes
	}
	entry, hasFix := db.Lookup(fixes.Query{SHA256: sum, ExeName: filepath.Base(tg.path), Product: info.Product})

	override, err := config.LoadSettings(tg.override)
	if err != nil {
		return 0, err
	}
	auto := config.Auto
	var fix, cli config.Settings
	if hasFix {
		fix = entry.Stateless()
	}
	if r.Gfx != "" {
		g := r.Gfx
		cli.Gfx = &g
	}
	if r.RuntimeSpec != "" {
		spec := r.RuntimeSpec
		cli.Runtime = &spec
	}
	if len(r.Args) > 0 {
		cli.Args = r.Args
	}
	s := config.Merge(config.Settings{Gfx: &auto}, d.Global.Defaults, fix, override, cli)
	// The user's own files may also change the prefix (deps, windows_version).
	user := config.Merge(d.Global.Defaults, override)
	var create string
	if s.Runtime != nil {
		create = *s.Runtime
	}

	// The log is opened first, so that it also gets the output of the
	// prefix creation, the fixes and the deps.
	logFile, err := OpenLog(d, tg.prefix)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()

	// Only a --runtime on the command line counts as a wish to change the
	// runtime of an existing prefix; settings files only affect new ones.
	st, rt, release, err := prepare(ctx, d, tg.prefix, r.RuntimeSpec, create, tg.kind, logFile)
	if err != nil {
		return 0, ui.WithLog(err, logFile.Name())
	}
	cmd, err := setup(ctx, d, r, &st, rt, tg, s, user, entry, hasFix, info, logFile)
	if err != nil {
		release()
		return 0, ui.WithLog(err, logFile.Name())
	}
	// Mark the prefix as running before the prefix lock is released, so
	// that an upgrade cannot start in between.
	running, err := d.Prefixes.MarkRunning(st.Name)
	release()
	if err != nil {
		return 0, err
	}
	defer running()

	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}

// setup runs with the prefix lock held. It puts the backend and fixes in
// place, saves the state and returns the command that starts the program.
func setup(ctx context.Context, d Deps, r Request, st *prefix.State, rt runtime.Runtime, tg target,
	s, user config.Settings, entry fixes.Entry, hasFix bool, info peinfo.Info, logFile *os.File) (*exec.Cmd, error) {
	prefixDir := d.Layout.Prefix(st.Name)
	var choice backend.Choice
	var backendLabel string // for the status output
	var names []string
	var filters map[string]index.ProfileFilter // nil: no profile
	if st.UsesProfile() {
		// A profile prefix (Steam) does not choose a backend: it always uses
		// the pinned components of its profile.
		var err error
		if filters, err = pinnedProfile(d, st); err != nil {
			return nil, err
		}
		names = st.ProfileComponents
		if len(names) == 0 {
			// Older state files have no ordered list.
			names = slices.Sorted(maps.Keys(filters))
		}
		backendLabel = ui.MsgRunProfile(st.Profile)
		choice.Reason = ui.MsgRunProfileReason()
	} else {
		avail := func(c string) bool { return st.Components[c] != "" || d.Components.Available(c, "") }
		var err error
		if choice, err = backend.Choose(*s.Gfx, tg.path, rt.Caps, avail); err != nil {
			return nil, err
		}
		names = backend.Components(choice.Backend)
		backendLabel = string(choice.Backend)
	}
	runRT, overrides, extra, err := installComponents(ctx, d, st, rt, names, filters)
	if err != nil {
		return nil, err
	}
	maps.Copy(overrides, s.DLLOverrides)
	maps.Copy(extra, s.Env)
	w := wine.Env{Runtime: runRT, Prefix: prefixDir, Overrides: overrides, Extra: extra, Log: logFile}
	if st.WoW64New {
		w.Arch = "wow64"
	}

	if st.Kind == prefix.KindSteam {
		// One Windows version for the whole Steam prefix would change it
		// for Steam and all games. Sync sets it per game instead.
		warn := false
		if hasFix && entry.Settings.WindowsVersion != nil {
			entry.Settings.WindowsVersion, warn = nil, true
		}
		if v := user.WindowsVersion; v != nil {
			warn = warn || *v != st.WindowsVersion
			user.WindowsVersion = nil
		}
		if warn {
			fmt.Fprintln(d.out(), ui.MsgRunSteamWindowsVersion)
		}
	}
	var pending bool
	if hasFix {
		pending, err = prefix.ApplyStateful(ctx, st, entry, w, d.DepInstaller)
		if err != nil {
			// Keep what was installed before the failure.
			return nil, errors.Join(err, d.Prefixes.Save(*st))
		}
	}
	if err := prefix.ApplyUserSettings(ctx, st, user, w, d.DepInstaller); err != nil {
		return nil, errors.Join(err, d.Prefixes.Save(*st))
	}

	st.LastUsed = d.now()
	st.LastExe = tg.path
	if err := d.Prefixes.Save(*st); err != nil {
		return nil, err
	}

	fixCount := 0
	if hasFix {
		fixCount = 1
	}
	out := d.out()
	fmt.Fprintln(out, ui.MsgRunRuntime(rt.ID))
	fmt.Fprintln(out, ui.MsgRunPrefix(st.Name))
	fmt.Fprintln(out, ui.MsgRunDetected(string(info.Arch), choice.Reason))
	fmt.Fprintln(out, ui.MsgRunBackend(backendLabel))
	fmt.Fprintln(out, ui.MsgRunFixes(fixCount))
	fmt.Fprintln(out, ui.MsgRunLog(logFile.Name()))
	if pending {
		fmt.Fprintln(out, ui.MsgFixUpdateAvailable(st.Name))
	}

	var argv []string
	switch strings.ToLower(filepath.Ext(tg.path)) {
	case ".msi":
		argv = []string{"msiexec", "/i", wine.ZPath(tg.path)}
	case ".bat", ".cmd":
		argv = []string{"cmd", "/c", wine.ZPath(tg.path)}
	default:
		argv = []string{tg.path}
	}
	cmd := w.Command(ctx, append(argv, s.Args...)...)
	cmd.Dir = filepath.Dir(tg.path)
	cmd.Stdout, cmd.Stderr = io.Writer(logFile), io.Writer(logFile)
	if r.Verbose {
		if r.Stdout != nil {
			cmd.Stdout = io.MultiWriter(logFile, r.Stdout)
		}
		if r.Stderr != nil {
			cmd.Stderr = io.MultiWriter(logFile, r.Stderr)
		}
	}
	return cmd, nil
}

// installComponents ensures the components names (pinned versions, the
// index default if none is pinned yet), builds the runtime overlay, undoes
// the prefix DLLs of the other components of st and installs the prefix DLLs
// of these. filters limits the DLLs and overrides per component (nil: all).
// It returns the runtime to run with, the DLL overrides and the extra env.
// The caller holds the prefix lock and saves st.
func installComponents(ctx context.Context, d Deps, st *prefix.State, rt runtime.Runtime, names []string,
	filters map[string]index.ProfileFilter) (runtime.Runtime, map[string]string, map[string]string, error) {
	prefixDir := d.Layout.Prefix(st.Name)
	if st.Components == nil {
		st.Components = map[string]string{}
	}
	var comps []component.Installed
	for _, name := range names {
		// An empty version installs the index default, which is pinned now.
		c, err := d.Components.Ensure(ctx, name, st.Components[name])
		if err != nil {
			return runtime.Runtime{}, nil, nil, err
		}
		st.Components[name] = c.Manifest.Version
		comps = append(comps, c)
	}
	runRT, err := component.Overlay(d.Layout, rt, comps)
	if err != nil {
		return runtime.Runtime{}, nil, nil, err
	}
	// Undo the prefix DLLs of components this run does not use (for example
	// DXVK's d3d9.dll after switching to wined3d), so they do not stay active.
	used := map[string]bool{}
	for _, c := range comps {
		used[c.Manifest.Name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(st.Components)) {
		if used[name] {
			continue
		}
		// All local versions: after `windoof upgrade` the prefix may still
		// hold the DLLs of an older version than the one pinned now.
		for _, old := range d.Components.InstalledVersions(name) {
			// The base runtime, not the overlay: system32 then matches
			// what Wine itself puts there for the plain runtime.
			if _, err := component.RestorePrefixDLLs(prefixDir, rt.Dir, old); err != nil {
				return runtime.Runtime{}, nil, nil, err
			}
		}
	}
	overrides := map[string]string{}
	extra := map[string]string{}
	for _, c := range comps {
		// nil lists (no profile, or no filter) mean all DLLs and overrides.
		f := filters[c.Manifest.Name]
		// On every run: DXMT and DXVK write the same DLL names. The
		// prefix_from_runtime files come from the base runtime rt.Dir,
		// the same folder RestorePrefixDLLs compares against.
		if _, err := component.InstallPrefixDLLs(prefixDir, rt.Dir, c, f.PrefixDLLs); err != nil {
			return runtime.Runtime{}, nil, nil, err
		}
		for _, dll := range c.Manifest.Overrides {
			if f.Overrides == nil || slices.Contains(f.Overrides, dll) {
				overrides[dll] = "n,b"
			}
		}
		maps.Copy(extra, component.ExpandEnv(c))
	}
	return runRT, overrides, extra, nil
}

// ProfileEnv puts the components of the pinned profile of st in place, like
// a run does, and returns the Wine environment for the prefix. If no profile
// is pinned yet, it pins the profile of the index. The output of the Wine
// commands goes to log. The caller holds the prefix lock and saves st.
func ProfileEnv(ctx context.Context, d Deps, st *prefix.State, rt runtime.Runtime, log io.Writer) (wine.Env, error) {
	filters, err := pinnedProfile(d, st)
	if err != nil {
		return wine.Env{}, err
	}
	names := st.ProfileComponents
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(filters))
	}
	runRT, overrides, extra, err := installComponents(ctx, d, st, rt, names, filters)
	if err != nil {
		return wine.Env{}, err
	}
	w := wine.Env{Runtime: runRT, Prefix: d.Layout.Prefix(st.Name), Overrides: overrides, Extra: extra, Log: log}
	if st.WoW64New {
		w.Arch = "wow64"
	}
	return w, nil
}

// steamProfile is the profile a steam prefix uses when none is pinned yet.
const steamProfile = "steam"

// pinnedProfile returns the pinned profile filters of st, one per component.
// If none are pinned yet, it pins the profile of the index now (the caller
// saves the state). An index that changed or dropped the profile later does
// not change a pinned one.
func pinnedProfile(d Deps, st *prefix.State) (map[string]index.ProfileFilter, error) {
	if len(st.ProfileFilters) > 0 {
		return st.ProfileFilters, nil
	}
	name := st.Profile
	if name == "" {
		name = steamProfile
	}
	var p index.ProfileManifest
	ok := false
	if d.Index != nil {
		p, ok = d.Index.Profile(name)
	}
	if !ok {
		return nil, ui.ErrProfileUnknown(name)
	}
	st.PinProfile(p)
	return st.ProfileFilters, nil
}

// OpenLog opens a new log file in logs/<name>/ of the data directory. All
// commands that run Wine in a prefix write there.
func OpenLog(d Deps, name string) (*os.File, error) {
	return openLog(d.Layout.Logs(name), d.now())
}

// openLog opens a new log file named after the start time and removes all
// but the newest log files.
func openLog(dir string, now time.Time) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, now.Format("20060102-150405")+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	logs, err := filepath.Glob(filepath.Join(dir, "*.log"))
	if err != nil {
		f.Close()
		return nil, err
	}
	slices.Sort(logs)
	for len(logs) > keepLogs {
		os.Remove(logs[0])
		logs = logs[1:]
	}
	return f, nil
}
