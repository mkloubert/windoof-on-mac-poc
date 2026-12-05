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

// Package index loads the signed windoof index (runtimes, components, deps, fixes).
package index

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Capabilities describes what a runtime can do.
type Capabilities struct {
	WineBase        string           `toml:"wine_base"`
	WoW64New        bool             `toml:"wow64_new"`
	Backends        []config.Backend `toml:"backends"`
	DXMTVersions    []string         `toml:"dxmt_versions"` // empty means all
	RequiresRosetta bool             `toml:"requires_rosetta"`
	MinMacOS        string           `toml:"min_macos"`
}

// Supports reports whether the runtime can use backend b. wined3d is built
// into Wine and therefore always supported.
func (c Capabilities) Supports(b config.Backend) bool {
	return b == config.WineD3D || slices.Contains(c.Backends, b)
}

// RuntimeManifest describes a downloadable Wine runtime.
type RuntimeManifest struct {
	ID            string
	URL           string
	SHA256        string
	Root          string
	WineBin       string `toml:"wine_bin"`
	WineserverBin string `toml:"wineserver_bin"`
	Arch          string
	Default       bool
	Caps          Capabilities `toml:"capabilities"`
}

// FileMap copies From (inside a component) to To (inside the runtime).
type FileMap struct{ From, To string }

// ComponentManifest describes a graphics layer component.
type ComponentManifest struct {
	Name, Version, URL, SHA256, Root string
	Source                           string // "url" or "user-gptk"
	Default                          bool
	PrefixDLLs                       map[string][]string `toml:"prefix_dlls"`
	RuntimeFiles                     []FileMap           `toml:"runtime_files"`
	// PrefixFromRuntime copies files of the base runtime into the prefix
	// on every run. From is relative to the runtime folder. To is
	// "x86_64/<name>.dll" (system32) or "i386/<name>.dll" (syswow64).
	// Profile filters do not apply to these files.
	PrefixFromRuntime []FileMap `toml:"prefix_from_runtime"`
	// GameFiles are copied into a game folder (for example a Steam
	// game) and never into the prefix. From is inside the component,
	// To is relative to the game folder. Such a component must not be
	// default.
	GameFiles []FileMap `toml:"game_files"`
	Env       map[string]string
	Overrides []string
}

// HasGameFiles reports whether the component lists game_files.
func (c ComponentManifest) HasGameFiles() bool { return len(c.GameFiles) > 0 }

// DepManifest describes one download of a dependency verb.
type DepManifest struct {
	Verb, URL, SHA256 string
	Kind              string // "exe" or "msi"
	Extract           bool
	// UnpackArgs, when set, makes a self-extracting installer unpack itself
	// first: it runs with these args ("{dir}" becomes the unpack folder as a
	// Windows path), then Run (relative to that folder) runs with Args.
	UnpackArgs []string `toml:"unpack_args"`
	Run        string
	Args       []string
}

// SteamManifest is the [steam] table: how Steam is installed and started.
type SteamManifest struct {
	SetupURL       string   `toml:"setup_url"`
	SetupSHA256    string   `toml:"setup_sha256"`
	SetupArgs      []string `toml:"setup_args"`
	WindowsVersion string   `toml:"windows_version"`
	// Args are the Steam start flags. They are read live from the index.
	Args     []string         `toml:"args"`
	Registry []fixes.RegValue `toml:"registry"`
	// Revision covers Registry and WindowsVersion, like the revision of a fix.
	Revision int `toml:"revision"`
}

// ProfileFilter limits the prefix DLLs (base names, for example "d3d9.dll")
// and overrides (for example "d3d9") of one component in a profile. A nil
// list means all of them.
type ProfileFilter struct {
	PrefixDLLs []string `json:"prefix_dlls"`
	Overrides  []string `json:"overrides"`
}

// ProfileManifest is one [[profile]]: a named set of graphics components
// that are used together, with optional filters per component. In TOML, the
// filter of a component is a table named after the component.
type ProfileManifest struct {
	Name       string
	Components []string
	Filters    map[string]ProfileFilter
}

// Index is the loaded index.
type Index struct {
	Version    int
	Runtimes   []RuntimeManifest   `toml:"runtime"`
	Components []ComponentManifest `toml:"component"`
	DepList    []DepManifest       `toml:"dep"`
	Steam      *SteamManifest      `toml:"steam"`
	Profiles   []ProfileManifest   `toml:"-"`
	Dir        string              `toml:"-"`
	Fixes      *fixes.DB           `toml:"-"`
}

// rawIndex is used to decode [[profile]], whose keys depend on the data.
type rawIndex struct {
	Profiles []map[string]any `toml:"profile"`
}

var (
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// nameRe is for values that become directory names. It allows no
	// slashes and no leading dot, so "." and ".." cannot match.
	nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
)

func checkSHA(what, sha string) error {
	if !sha256Re.MatchString(sha) {
		return ui.ErrIndexSHA(what, sha)
	}
	return nil
}

func checkName(what, v string) error {
	if !nameRe.MatchString(v) || v == "." || v == ".." {
		return ui.ErrIndexName(what, v)
	}
	return nil
}

// checkRel checks that a non-empty path is relative and has no ".." part.
func checkRel(what, p string) error {
	if p == "" {
		return nil
	}
	slash := filepath.ToSlash(p)
	if filepath.IsAbs(p) || strings.HasPrefix(slash, "/") || strings.HasPrefix(slash, `\`) ||
		slices.Contains(strings.Split(strings.ReplaceAll(slash, `\`, "/"), "/"), "..") {
		return ui.ErrIndexPath(what, p)
	}
	return nil
}

func checkRuntime(r RuntimeManifest) error {
	what := ui.IndexWhatRuntime(r.ID)
	if err := checkName(what, r.ID); err != nil {
		return err
	}
	if err := checkSHA(what, r.SHA256); err != nil {
		return err
	}
	for _, p := range []string{r.Root, r.WineBin, r.WineserverBin} {
		if err := checkRel(what, p); err != nil {
			return err
		}
	}
	return nil
}

func checkComponent(c ComponentManifest) error {
	what := ui.IndexWhatComponent(c.Name, c.Version)
	if err := checkName(what, c.Name); err != nil {
		return err
	}
	// The version of a user-gptk component is only known after the import.
	if c.Source != "user-gptk" || c.Version != "" {
		if err := checkName(what, c.Version); err != nil {
			return err
		}
	}
	if c.Source != "user-gptk" {
		if err := checkSHA(what, c.SHA256); err != nil {
			return err
		}
	}
	paths := []string{c.Root}
	for _, fm := range c.RuntimeFiles {
		paths = append(paths, fm.From, fm.To)
	}
	for _, list := range c.PrefixDLLs {
		paths = append(paths, list...)
	}
	for _, p := range paths {
		if err := checkRel(what, p); err != nil {
			return err
		}
	}
	for _, fm := range c.PrefixFromRuntime {
		if err := checkFromRuntime(what, c, fm); err != nil {
			return err
		}
	}
	return checkGameFiles(what, c)
}

// checkGameFiles checks the game_files of c: plain relative paths with
// "/" only, unique targets, and the component is not default.
func checkGameFiles(what string, c ComponentManifest) error {
	if c.Default && len(c.GameFiles) > 0 {
		return ui.ErrIndexGameFilesDefault(what)
	}
	seen := map[string]bool{}
	for _, fm := range c.GameFiles {
		for _, p := range []string{fm.From, fm.To} {
			if p == "" || strings.Contains(p, `\`) {
				return ui.ErrIndexPath(what, p)
			}
			if err := checkRel(what, p); err != nil {
				return err
			}
		}
		// macOS file systems ignore case: "DDraw.dll" and "ddraw.dll"
		// are the same file.
		to := strings.ToLower(path.Clean(fm.To))
		if to == "." || seen[to] {
			return ui.ErrIndexGameFilesDup(what, fm.To)
		}
		seen[to] = true
	}
	return nil
}

// checkFromRuntime checks one prefix_from_runtime entry of c: From is a
// plain relative path with "/" only, To is "<arch>/<name>.dll", and the
// base name of To is not also a prefix DLL of c for the same arch.
func checkFromRuntime(what string, c ComponentManifest, fm FileMap) error {
	if fm.From == "" || strings.Contains(fm.From, `\`) {
		return ui.ErrIndexPath(what, fm.From)
	}
	if err := checkRel(what, fm.From); err != nil {
		return err
	}
	arch, name, ok := strings.Cut(fm.To, "/")
	if !ok || (arch != "x86_64" && arch != "i386") || !nameRe.MatchString(name) ||
		len(name) <= len(".dll") || !strings.EqualFold(filepath.Ext(name), ".dll") {
		return ui.ErrIndexFromRuntimeTo(what, fm.To)
	}
	for _, rel := range c.PrefixDLLs[arch] {
		if strings.EqualFold(filepath.Base(rel), name) {
			return ui.ErrIndexFromRuntimeClash(what, fm.To)
		}
	}
	return nil
}

func checkDep(d DepManifest) error {
	what := ui.IndexWhatDep(d.Verb)
	if err := checkName(what, d.Verb); err != nil {
		return err
	}
	if err := checkSHA(what, d.SHA256); err != nil {
		return err
	}
	if len(d.UnpackArgs) > 0 {
		if d.Extract || d.Kind == "msi" || d.Run == "" || !slices.ContainsFunc(d.UnpackArgs, func(a string) bool { return strings.Contains(a, "{dir}") }) {
			return ui.ErrIndexDepUnpack(d.Verb)
		}
		if err := checkRel(what, d.Run); err != nil {
			return err
		}
	}
	return nil
}

func checkSteam(s SteamManifest) error {
	what := ui.IndexWhatSteam()
	if !strings.HasPrefix(s.SetupURL, "https://") {
		return ui.ErrIndexSteamURL(what, s.SetupURL)
	}
	if s.Revision < 0 {
		return ui.ErrIndexRevision(what, s.Revision)
	}
	if err := checkSHA(what, s.SetupSHA256); err != nil {
		return err
	}
	if !fixes.KnownWindowsVersion(s.WindowsVersion) {
		return ui.ErrIndexWindowsVersion(what, s.WindowsVersion)
	}
	for _, r := range s.Registry {
		if err := fixes.CheckRegValue(r); err != nil {
			return ui.ErrIndexFile(what, err)
		}
	}
	return nil
}

// stringList converts a decoded TOML array to a list of strings.
func stringList(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// parseProfile turns one decoded [[profile]] table into a manifest and
// checks it against the components of the index.
func parseProfile(raw map[string]any, comps []ComponentManifest) (ProfileManifest, error) {
	name, _ := raw["name"].(string)
	what := ui.IndexWhatProfile(name)
	if err := checkName(what, name); err != nil {
		return ProfileManifest{}, err
	}
	p := ProfileManifest{Name: name}
	list, ok := stringList(raw["components"])
	if !ok || len(list) == 0 {
		return ProfileManifest{}, ui.ErrIndexProfileEmpty(what)
	}
	for _, c := range list {
		if !slices.ContainsFunc(comps, func(m ComponentManifest) bool { return m.Name == c }) || slices.Contains(p.Components, c) {
			return ProfileManifest{}, ui.ErrIndexProfileComponent(what, c)
		}
		// A prefix pins the default version of every member.
		if !slices.ContainsFunc(comps, func(m ComponentManifest) bool { return m.Name == c && m.Default }) {
			return ProfileManifest{}, ui.ErrIndexProfileNoDefault(what, c)
		}
		p.Components = append(p.Components, c)
	}
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		if key == "name" || key == "components" {
			continue
		}
		table, ok := raw[key].(map[string]any)
		if !ok || !slices.Contains(p.Components, key) {
			return ProfileManifest{}, ui.ErrIndexProfileKey(what, key)
		}
		var f ProfileFilter
		for fk, fv := range table {
			l, ok := stringList(fv)
			if !ok {
				return ProfileManifest{}, ui.ErrIndexProfileFilter(what, key, fk)
			}
			switch fk {
			case "prefix_dlls":
				for _, dll := range l {
					// Base names only: no folders.
					if !nameRe.MatchString(dll) {
						return ProfileManifest{}, ui.ErrIndexProfileDLL(what, key, dll)
					}
				}
				f.PrefixDLLs = l
			case "overrides":
				f.Overrides = l
			default:
				return ProfileManifest{}, ui.ErrIndexProfileFilter(what, key, fk)
			}
		}
		if p.Filters == nil {
			p.Filters = map[string]ProfileFilter{}
		}
		p.Filters[key] = f
	}
	return p, nil
}

// keepValid removes the entries that check rejects and collects its errors.
func keepValid[T any](list []T, check func(T) error, errs *[]error) []T {
	return slices.DeleteFunc(list, func(v T) bool {
		if err := check(v); err != nil {
			*errs = append(*errs, err)
			return true
		}
		return false
	})
}

// Load reads dir/index.toml and the fixes in dir/fixes plus localFixesDir.
// Manifests with an invalid SHA-256, an unsafe name or an unsafe path are
// skipped and reported as errors.
func Load(dir, localFixesDir string) (*Index, []error) {
	idx, fatal, errs := load(dir, localFixesDir)
	if fatal != nil {
		errs = append([]error{fatal}, errs...)
	}
	return idx, errs
}

// load is Load with the fatal error (index.toml missing or unparseable)
// separated from the per-entry errors of skipped manifests and fixes.
func load(dir, localFixesDir string) (idx *Index, fatal error, errs []error) {
	idx = &Index{Dir: dir}
	path := filepath.Join(dir, "index.toml")
	data, err := os.ReadFile(path)
	var raw rawIndex
	if err == nil {
		err = toml.Unmarshal(data, idx)
	}
	if err == nil {
		err = toml.Unmarshal(data, &raw)
	}
	if err != nil {
		idx = &Index{Dir: dir}
		fatal = ui.ErrIndexFile(path, err)
	}

	idx.Runtimes = keepValid(idx.Runtimes, checkRuntime, &errs)
	idx.Components = keepValid(idx.Components, checkComponent, &errs)
	idx.DepList = keepValid(idx.DepList, checkDep, &errs)
	if idx.Steam != nil {
		if err := checkSteam(*idx.Steam); err != nil {
			errs = append(errs, err)
			idx.Steam = nil
		}
	}
	for _, rp := range raw.Profiles {
		p, err := parseProfile(rp, idx.Components)
		if err == nil {
			if _, dup := idx.Profile(p.Name); dup {
				err = ui.ErrIndexProfileDup(ui.IndexWhatProfile(p.Name))
			}
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		idx.Profiles = append(idx.Profiles, p)
	}

	db, ferrs := fixes.Load(filepath.Join(dir, "fixes"), localFixesDir)
	idx.Fixes = db
	errs = append(errs, ferrs...)
	errs = append(errs, db.Drop(idx.checkFixGameFiles)...)
	return idx, fatal, errs
}

// checkFixGameFiles checks the game_files components of a fix: each one is
// in the index with game_files, no component is named twice, and no two
// components place the same file (case is ignored, like on macOS).
func (i *Index) checkFixGameFiles(e fixes.Entry) error {
	refs := map[string]bool{}
	targets := map[string]bool{}
	for _, r := range e.GameFiles.Components {
		if refs[r.String()] {
			return ui.ErrGameFilesDupComponent(r.String())
		}
		refs[r.String()] = true
		c, ok := i.Component(r.Name, r.Version)
		if !ok || !c.HasGameFiles() {
			return ui.ErrGameFilesRef(r.String())
		}
		for _, fm := range c.GameFiles {
			to := strings.ToLower(path.Clean(fm.To))
			if targets[to] {
				return ui.ErrGameFileDup(fm.To)
			}
			targets[to] = true
		}
	}
	return nil
}

// Runtime returns the runtime with the given id.
func (i *Index) Runtime(id string) (RuntimeManifest, bool) {
	for _, r := range i.Runtimes {
		if r.ID == id {
			return r, true
		}
	}
	return RuntimeManifest{}, false
}

// DefaultRuntime returns the runtime marked default.
func (i *Index) DefaultRuntime() (RuntimeManifest, bool) {
	for _, r := range i.Runtimes {
		if r.Default {
			return r, true
		}
	}
	return RuntimeManifest{}, false
}

// Component returns a component; ver == "" selects the default entry.
func (i *Index) Component(name, ver string) (ComponentManifest, bool) {
	for _, c := range i.Components {
		if c.Name == name && ((ver == "" && c.Default) || (ver != "" && c.Version == ver)) {
			return c, true
		}
	}
	return ComponentManifest{}, false
}

// Profile returns the profile with the given name.
func (i *Index) Profile(name string) (ProfileManifest, bool) {
	for _, p := range i.Profiles {
		if p.Name == name {
			return p, true
		}
	}
	return ProfileManifest{}, false
}

// Deps returns all manifests of a verb in file order.
func (i *Index) Deps(verb string) []DepManifest {
	var out []DepManifest
	for _, d := range i.DepList {
		if d.Verb == verb {
			out = append(out, d)
		}
	}
	return out
}
