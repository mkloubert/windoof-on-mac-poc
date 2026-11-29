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

// Package doctor checks the system for what windoof needs.
package doctor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Check names, in the order Run returns them.
const (
	NameMacOS        = ui.DoctorNameMacOS
	NameAppleSilicon = ui.DoctorNameAppleSilicon
	NameRosetta      = ui.DoctorNameRosetta
	NameRuntimes     = ui.DoctorNameRuntimes
	NameD3DMetal     = ui.DoctorNameD3DMetal
	NameKosmicKrisp  = ui.DoctorNameKosmicKrisp
	NameInnoextract  = ui.DoctorNameInnoextract
	NameQuarantine   = ui.DoctorNameQuarantine
	NameDisk         = ui.DoctorNameDisk
	NameSteam        = ui.DoctorNameSteam
)

const (
	minMacOS     = "26.0"
	minFreeBytes = 10 << 30
	d3dmetalName = "d3dmetal"
	kosmicName   = "kosmickrisp"
)

// System is what doctor asks the operating system. Tests replace it.
type System interface {
	MacOSVersion() (string, error)
	AppleSilicon() bool
	Rosetta() bool
	Innoextract() (version string, ok bool)
	FreeBytes(path string) (uint64, error)
	HasQuarantine(dir string) bool
	ClearQuarantine(dir string) error
}

// Level is the result of one check.
type Level int

const (
	OK Level = iota
	Warn
	Fail
)

// Check is the result of one check.
type Check struct {
	Name   string
	Level  Level
	Detail string
	Fix    string
}

// Run runs all checks. ix may be nil.
func Run(sys System, l paths.Layout, ix *index.Index, rts runtime.Store, comps component.Store) []Check {
	rtIDs, _ := rts.Installed()
	return []Check{
		checkMacOS(sys),
		checkAppleSilicon(sys),
		checkRosetta(sys, ix, rts),
		checkRuntimes(rtIDs),
		checkD3DMetal(comps),
		checkKosmicKrisp(ix, rts, comps),
		checkInnoextract(sys),
		checkQuarantine(sys, l, rtIDs),
		checkDisk(sys, l),
	}
}

func checkMacOS(sys System) Check {
	c := Check{Name: NameMacOS}
	v, err := sys.MacOSVersion()
	switch {
	case err != nil:
		c.Level, c.Detail = Fail, ui.DoctorMacOSUnknown(err)
	case compareVersions(v, minMacOS) < 0:
		c.Level, c.Detail = Fail, ui.DoctorMacOSTooOld(v)
	default:
		c.Detail = ui.DoctorMacOSOK(v)
	}
	return c
}

// compareVersions compares dot-separated numbers segment by segment, so
// 26.10 is newer than 26.5. A segment that is not a number counts as 0.
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		x, y := segment(as, i), segment(bs, i)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

func segment(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(parts[i]))
	return n
}

func checkAppleSilicon(sys System) Check {
	if sys.AppleSilicon() {
		return Check{Name: NameAppleSilicon, Detail: ui.DoctorAppleSiliconOK}
	}
	return Check{Name: NameAppleSilicon, Level: Fail, Detail: ui.DoctorAppleSiliconFail}
}

// defaultRuntimeCaps looks at the runtime a new prefix would use.
// known is false when that runtime cannot be found (for example when the
// index is not available yet).
func defaultRuntimeCaps(ix *index.Index, rts runtime.Store) (caps index.Capabilities, known bool) {
	id := rts.Global.DefaultRuntime
	if id != "" {
		if ix != nil {
			if m, ok := ix.Runtime(id); ok {
				return m.Caps, true
			}
		}
		if r, err := rts.Load(id); err == nil {
			return r.Caps, true
		}
		return index.Capabilities{}, false
	}
	if ix == nil {
		return index.Capabilities{}, false
	}
	m, ok := ix.DefaultRuntime()
	if !ok {
		return index.Capabilities{}, false
	}
	return m.Caps, true
}

func defaultRuntimeNeedsRosetta(ix *index.Index, rts runtime.Store) (needs, known bool) {
	caps, known := defaultRuntimeCaps(ix, rts)
	return caps.RequiresRosetta, known
}

func checkRosetta(sys System, ix *index.Index, rts runtime.Store) Check {
	c := Check{Name: NameRosetta}
	needs, known := defaultRuntimeNeedsRosetta(ix, rts)
	switch {
	case sys.Rosetta():
		c.Detail = ui.DoctorRosettaOK
	case !known:
		c.Level, c.Detail, c.Fix = Warn, ui.DoctorRosettaUnknown, ui.DoctorRosettaFix
	case !needs:
		c.Detail = ui.DoctorRosettaNotNeeded
	default:
		c.Level, c.Detail, c.Fix = Fail, ui.DoctorRosettaFail, ui.DoctorRosettaFix
	}
	return c
}

func checkRuntimes(ids []string) Check {
	if len(ids) == 0 {
		return Check{Name: NameRuntimes, Level: Warn, Detail: ui.DoctorRuntimesNone}
	}
	return Check{Name: NameRuntimes, Detail: ui.DoctorRuntimesOK(ids)}
}

func checkD3DMetal(comps component.Store) Check {
	if comps.Available(d3dmetalName, "") {
		return Check{Name: NameD3DMetal, Detail: ui.DoctorD3DMetalOK}
	}
	return Check{Name: NameD3DMetal, Level: Warn, Detail: ui.DoctorD3DMetalWarn, Fix: ui.DoctorD3DMetalFix}
}

// checkKosmicKrisp asks whether DXVK and Vulkan games can get KosmicKrisp at
// all. Available is true when the component is installed or the index lists
// a default build to download. If not, backend.Choose falls back to wined3d.
func checkKosmicKrisp(ix *index.Index, rts runtime.Store, comps component.Store) Check {
	caps, known := defaultRuntimeCaps(ix, rts)
	switch {
	case !known || !caps.Supports(config.DXVK):
		return Check{Name: NameKosmicKrisp, Detail: ui.DoctorKosmicKrispNone}
	case comps.Available(kosmicName, ""):
		return Check{Name: NameKosmicKrisp, Detail: ui.DoctorKosmicKrispOK}
	}
	return Check{Name: NameKosmicKrisp, Level: Warn, Detail: ui.DoctorKosmicKrispWarn}
}

func checkInnoextract(sys System) Check {
	if v, ok := sys.Innoextract(); ok {
		return Check{Name: NameInnoextract, Detail: ui.DoctorInnoextractOK(v)}
	}
	return Check{Name: NameInnoextract, Level: Warn, Detail: ui.DoctorInnoextractMissing, Fix: ui.DoctorInnoextractFix}
}

// findInnoextract looks for innoextract in PATH and returns the first line
// of `innoextract --version`.
func findInnoextract() (string, bool) {
	tool, err := exec.LookPath("innoextract")
	if err != nil {
		return "", false
	}
	b, _ := exec.Command(tool, "--version").Output()
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if line == "" {
		line = "innoextract"
	}
	return line, true
}

// installedDirs lists the directories of all installed runtimes and components.
func installedDirs(l paths.Layout, rtIDs []string) []string {
	var dirs []string
	for _, id := range rtIDs {
		dirs = append(dirs, l.Runtime(id))
	}
	compRoot := filepath.Dir(filepath.Dir(l.Component("x", "y")))
	names, _ := os.ReadDir(compRoot)
	for _, n := range names {
		if !n.IsDir() {
			continue
		}
		vers, _ := os.ReadDir(filepath.Join(compRoot, n.Name()))
		for _, v := range vers {
			if v.IsDir() {
				dirs = append(dirs, filepath.Join(compRoot, n.Name(), v.Name()))
			}
		}
	}
	return dirs
}

func checkQuarantine(sys System, l paths.Layout, rtIDs []string) Check {
	c := Check{Name: NameQuarantine, Detail: ui.DoctorQuarantineNone}
	cleared := 0
	for _, dir := range installedDirs(l, rtIDs) {
		if !sys.HasQuarantine(dir) {
			continue
		}
		if err := sys.ClearQuarantine(dir); err != nil {
			c.Level, c.Detail = Warn, ui.DoctorQuarantineFailed(dir, err)
			return c
		}
		cleared++
	}
	if cleared > 0 {
		c.Detail = ui.DoctorQuarantineCleared(cleared)
	}
	return c
}

func checkDisk(sys System, l paths.Layout) Check {
	free, err := sys.FreeBytes(l.Root)
	if err != nil {
		return Check{Name: NameDisk, Level: Warn, Detail: ui.DoctorDiskUnknown(err)}
	}
	text := fmt.Sprintf("%.1f GiB", float64(free)/(1<<30))
	if free < minFreeBytes {
		return Check{Name: NameDisk, Level: Warn, Detail: ui.DoctorDiskLow(text)}
	}
	return Check{Name: NameDisk, Detail: ui.DoctorDiskOK(text)}
}

// SteamPaths says where the parts of the Steam setup are.
type SteamPaths struct {
	Prefix string       // name of the Steam prefix
	Exe    string       // unix path of steam.exe in the prefix
	App    string       // path of the Mac app
	Index  *index.Index // the index from the local cache (nil: none)
}

// CheckSteam checks the Steam setup: the Steam prefix, steam.exe and the Mac
// app. Without a Steam prefix it is OK, because Steam is optional. It warns
// only about a setup that is broken or not complete. It only reads files.
func CheckSteam(l paths.Layout, sp SteamPaths) Check {
	c := Check{Name: NameSteam, Level: Warn, Fix: ui.DoctorSteamFix}
	m := prefix.Manager{Layout: l}
	if !m.Exists(sp.Prefix) {
		// Steam is optional: no prefix at all is fine. A folder without
		// prefix.json is a setup that did not finish.
		if fi, err := os.Lstat(l.Prefix(sp.Prefix)); err == nil && fi.IsDir() {
			c.Detail = ui.DoctorSteamNoState
			return c
		}
		return Check{Name: NameSteam, Detail: ui.DoctorSteamNone}
	}
	st, err := m.Load(sp.Prefix)
	if err != nil {
		c.Detail = ui.DoctorSteamBroken(err)
		return c
	}
	if st.Kind != prefix.KindSteam {
		c.Detail, c.Fix = ui.DoctorSteamKind(st.Kind), ui.DoctorSteamKindFix()
		return c
	}
	if fi, err := os.Stat(sp.Exe); err != nil || !fi.Mode().IsRegular() {
		c.Detail = ui.DoctorSteamNoExe
		return c
	}
	if fi, err := os.Stat(sp.App); err != nil || !fi.IsDir() {
		c.Detail = ui.DoctorSteamNoApp
		return c
	}
	if missing := st.MissingProfileComponents(sp.Index); len(missing) > 0 {
		c.Detail, c.Fix = ui.DoctorSteamOutdated(missing), ui.DoctorSteamOutdatedFix
		return c
	}
	return Check{Name: NameSteam, Detail: ui.DoctorSteamOK(sp.App)}
}
