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

package doctor_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/doctor"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

type fakeSystem struct {
	version    string
	arm        bool
	rosetta    bool
	free       uint64
	quarantine map[string]bool
	cleared    []string
	inno       string
}

func (f *fakeSystem) MacOSVersion() (string, error) {
	if f.version == "" {
		return "", errors.New("only macOS")
	}
	return f.version, nil
}
func (f *fakeSystem) Innoextract() (string, bool)      { return f.inno, f.inno != "" }
func (f *fakeSystem) AppleSilicon() bool               { return f.arm }
func (f *fakeSystem) Rosetta() bool                    { return f.rosetta }
func (f *fakeSystem) FreeBytes(string) (uint64, error) { return f.free, nil }
func (f *fakeSystem) HasQuarantine(dir string) bool    { return f.quarantine[dir] }
func (f *fakeSystem) ClearQuarantine(dir string) error {
	f.cleared = append(f.cleared, dir)
	return nil
}

func goodSystem() *fakeSystem {
	return &fakeSystem{version: "26.1", arm: true, rosetta: true, free: 100 << 30, quarantine: map[string]bool{}}
}

type env struct {
	layout paths.Layout
	ix     *index.Index
	rts    wdruntime.Store
	comps  component.Store
}

func newEnv(t *testing.T, needsRosetta bool) env {
	t.Helper()
	layout := paths.Layout{Root: t.TempDir()}
	ix := &index.Index{
		Runtimes:   []index.RuntimeManifest{{ID: "rt1", Default: true, Caps: index.Capabilities{RequiresRosetta: needsRosetta}}},
		Components: []index.ComponentManifest{{Name: "d3dmetal", Version: "1.0", Source: "user-gptk"}},
	}
	return env{
		layout: layout, ix: ix,
		rts:   wdruntime.Store{Layout: layout, Index: ix},
		comps: component.Store{Layout: layout, Index: ix},
	}
}

func (e env) installRuntime(t *testing.T, id string) string {
	t.Helper()
	dir := e.layout.Runtime(id)
	writeJSON(t, filepath.Join(dir, "runtime.json"), index.RuntimeManifest{ID: id})
	return dir
}

func (e env) installGPTK(t *testing.T) string {
	t.Helper()
	dir := e.layout.Component("d3dmetal", "1.0")
	writeJSON(t, filepath.Join(dir, "component.json"), index.ComponentManifest{Name: "d3dmetal", Version: "1.0", Source: "user-gptk"})
	return dir
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(v)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func find(t *testing.T, cs []doctor.Check, name string) doctor.Check {
	t.Helper()
	for _, c := range cs {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no check %q in %v", name, cs)
	return doctor.Check{}
}

func TestDoctorOldMacOS(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.version = "15.6"
	got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameMacOS)
	if got.Level != doctor.Fail {
		t.Errorf("level %v, want Fail", got.Level)
	}
}

func TestDoctorNotMacOS(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.version = ""
	if got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameMacOS); got.Level != doctor.Fail {
		t.Errorf("level %v, want Fail", got.Level)
	}
}

func TestDoctorVersionCompare(t *testing.T) {
	e := newEnv(t, false)
	for v, want := range map[string]doctor.Level{"26.10": doctor.OK, "26.0": doctor.OK, "26": doctor.OK, "27.1.2": doctor.OK, "25.9": doctor.Fail, "9.99": doctor.Fail} {
		s := goodSystem()
		s.version = v
		got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameMacOS)
		if got.Level != want {
			t.Errorf("version %s: level %v, want %v", v, got.Level, want)
		}
	}
}

func TestDoctorAppleSilicon(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.arm = false
	if got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameAppleSilicon); got.Level != doctor.Fail {
		t.Errorf("level %v, want Fail", got.Level)
	}
}

func TestDoctorRosettaNeeded(t *testing.T) {
	e := newEnv(t, true)
	s := goodSystem()
	s.rosetta = false
	got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameRosetta)
	if got.Level != doctor.Fail {
		t.Errorf("level %v, want Fail", got.Level)
	}
	if !strings.Contains(got.Fix, "softwareupdate --install-rosetta --agree-to-license") {
		t.Errorf("fix %q", got.Fix)
	}
}

func TestDoctorRosettaNotNeeded(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.rosetta = false
	if got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameRosetta); got.Level != doctor.OK {
		t.Errorf("level %v, want OK", got.Level)
	}
}

func TestDoctorRosettaUnknownWithoutIndex(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.rosetta = false
	got := find(t, doctor.Run(s, e.layout, nil, e.rts, e.comps), doctor.NameRosetta)
	if got.Level != doctor.Warn {
		t.Errorf("level %v, want Warn", got.Level)
	}
	if !strings.Contains(got.Fix, "softwareupdate --install-rosetta --agree-to-license") {
		t.Errorf("fix %q", got.Fix)
	}
}

func TestDoctorRosettaUnknownButInstalled(t *testing.T) {
	e := newEnv(t, false)
	got := find(t, doctor.Run(goodSystem(), e.layout, nil, e.rts, e.comps), doctor.NameRosetta)
	if got.Level != doctor.OK || got.Detail != ui.DoctorRosettaOK {
		t.Errorf("got %v %q, want OK %q", got.Level, got.Detail, ui.DoctorRosettaOK)
	}
}

func TestDoctorNoRuntimeWarns(t *testing.T) {
	e := newEnv(t, false)
	if got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameRuntimes); got.Level != doctor.Warn {
		t.Errorf("level %v, want Warn", got.Level)
	}
	e.installRuntime(t, "rt1")
	if got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameRuntimes); got.Level != doctor.OK {
		t.Errorf("level %v, want OK", got.Level)
	}
}

func TestDoctorD3DMetalWarn(t *testing.T) {
	e := newEnv(t, false)
	got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameD3DMetal)
	if got.Level != doctor.Warn || got.Fix != "windoof setup-gptk" {
		t.Errorf("got %+v", got)
	}
	e.installGPTK(t)
	if got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameD3DMetal); got.Level != doctor.OK {
		t.Errorf("after import: level %v, want OK", got.Level)
	}
}

func TestDoctorClearsQuarantine(t *testing.T) {
	e := newEnv(t, false)
	rt := e.installRuntime(t, "rt1")
	gp := e.installGPTK(t)
	s := goodSystem()
	s.quarantine[rt] = true
	got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameQuarantine)
	if len(s.cleared) != 1 || s.cleared[0] != rt {
		t.Errorf("cleared %v, want only %s (not %s)", s.cleared, rt, gp)
	}
	if got.Level != doctor.OK || got.Detail == "" {
		t.Errorf("got %+v", got)
	}
}

func TestDoctorFreeSpace(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.free = 5 << 30
	if got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameDisk); got.Level != doctor.Warn {
		t.Errorf("level %v, want Warn", got.Level)
	}
}

func TestDoctorOrder(t *testing.T) {
	e := newEnv(t, false)
	var names []string
	for _, c := range doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps) {
		names = append(names, c.Name)
	}
	want := []string{doctor.NameMacOS, doctor.NameAppleSilicon, doctor.NameRosetta, doctor.NameRuntimes, doctor.NameD3DMetal, doctor.NameKosmicKrisp, doctor.NameInnoextract, doctor.NameQuarantine, doctor.NameDisk}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("order %v", names)
	}
}

func TestInnoextractFound(t *testing.T) {
	e := newEnv(t, false)
	s := goodSystem()
	s.inno = "innoextract 1.9"
	got := find(t, doctor.Run(s, e.layout, e.ix, e.rts, e.comps), doctor.NameInnoextract)
	if got.Level != doctor.OK || !strings.Contains(got.Detail, "1.9") {
		t.Errorf("got %+v", got)
	}
}

func TestInnoextractMissing(t *testing.T) {
	e := newEnv(t, false)
	got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameInnoextract)
	if got.Level != doctor.Warn || !strings.Contains(got.Fix, "brew install innoextract") {
		t.Errorf("got %+v", got)
	}
}

func (e env) withDXVK() env {
	e.ix.Runtimes[0].Caps.Backends = []config.Backend{config.DXVK}
	return e
}

func TestKosmicKrispNotUsed(t *testing.T) {
	e := newEnv(t, false)
	got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameKosmicKrisp)
	if got.Level != doctor.OK || got.Detail != ui.DoctorKosmicKrispNone {
		t.Errorf("got %+v", got)
	}
}

func TestKosmicKrispMissing(t *testing.T) {
	e := newEnv(t, false).withDXVK()
	got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameKosmicKrisp)
	if got.Level != doctor.Warn || got.Detail != ui.DoctorKosmicKrispWarn {
		t.Errorf("got %+v", got)
	}
}

func TestKosmicKrispAvailable(t *testing.T) {
	e := newEnv(t, false).withDXVK()
	e.ix.Components = append(e.ix.Components, index.ComponentManifest{Name: "kosmickrisp", Version: "1.0", Default: true})
	got := find(t, doctor.Run(goodSystem(), e.layout, e.ix, e.rts, e.comps), doctor.NameKosmicKrisp)
	if got.Level != doctor.OK || got.Detail != ui.DoctorKosmicKrispOK {
		t.Errorf("got %+v", got)
	}
}

func TestKosmicKrispNoIndex(t *testing.T) {
	e := newEnv(t, false)
	got := find(t, doctor.Run(goodSystem(), e.layout, nil, e.rts, e.comps), doctor.NameKosmicKrisp)
	if got.Level != doctor.OK || got.Detail != ui.DoctorKosmicKrispNone {
		t.Errorf("got %+v", got)
	}
}

func TestDoctorSteam(t *testing.T) {
	e := newEnv(t, false)
	dir := e.layout.Prefix("steam")
	sp := doctor.SteamPaths{
		Prefix: "steam",
		Exe:    filepath.Join(dir, "drive_c", "Program Files (x86)", "Steam", "steam.exe"),
		App:    filepath.Join(t.TempDir(), "Applications", "Steam (windoof).app"),
	}
	// Not set up: Steam is optional.
	got := doctor.CheckSteam(e.layout, sp)
	if got.Name != doctor.NameSteam || got.Level != doctor.OK || got.Detail != ui.DoctorSteamNone || got.Fix != "" {
		t.Errorf("not set up: %+v", got)
	}
	// A prefix "steam" of another kind.
	m := prefix.Manager{Layout: e.layout, Version: "test"}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(prefix.State{Name: "steam", Kind: "app"}); err != nil {
		t.Fatal(err)
	}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.Warn || got.Fix == ui.DoctorSteamFix {
		t.Errorf("other kind: %+v", got)
	}
	// The prefix is there, but steam.exe is not.
	if err := m.Save(prefix.State{Name: "steam", Kind: prefix.KindSteam}); err != nil {
		t.Fatal(err)
	}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.Warn || got.Detail != ui.DoctorSteamNoExe || got.Fix != ui.DoctorSteamFix {
		t.Errorf("no steam.exe: %+v", got)
	}
	// Installed, but the Mac app is missing.
	writeJSON(t, sp.Exe, "MZ")
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.Warn || got.Detail != ui.DoctorSteamNoApp || got.Fix != ui.DoctorSteamFix {
		t.Errorf("no app: %+v", got)
	}
	// Installed with the app.
	if err := os.MkdirAll(filepath.Join(sp.App, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.OK || got.Detail != ui.DoctorSteamOK(sp.App) || got.Fix != "" {
		t.Errorf("ok: %+v", got)
	}
}

func TestDoctorSteamBroken(t *testing.T) {
	e := newEnv(t, false)
	dir := e.layout.Prefix("steam")
	sp := doctor.SteamPaths{Prefix: "steam", Exe: filepath.Join(dir, "steam.exe"), App: filepath.Join(t.TempDir(), "Steam (windoof).app")}
	// A folder without prefix.json: the setup did not finish.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.Warn || got.Detail != ui.DoctorSteamNoState || got.Fix != ui.DoctorSteamFix {
		t.Errorf("no state: %+v", got)
	}
	// A prefix.json that cannot be read.
	if err := os.WriteFile(filepath.Join(dir, "prefix.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.Warn || !strings.HasPrefix(got.Detail, ui.DoctorSteamBroken(errors.New(""))) || got.Fix != ui.DoctorSteamFix {
		t.Errorf("broken: %+v", got)
	}
}

func TestDoctorSteamOutdatedProfile(t *testing.T) {
	e := newEnv(t, false)
	dir := e.layout.Prefix("steam")
	app := filepath.Join(t.TempDir(), "Steam (windoof).app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "steam.exe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := prefix.Manager{Layout: e.layout}
	if err := m.Save(prefix.State{Name: "steam", Kind: prefix.KindSteam, Profile: "steam", ProfileComponents: []string{"dxmt", "dxvk"}}); err != nil {
		t.Fatal(err)
	}
	ix := &index.Index{Profiles: []index.ProfileManifest{{Name: "steam", Components: []string{"dxmt", "dxvk", "steam-webhelper"}}}}
	sp := doctor.SteamPaths{Prefix: "steam", Exe: exe, App: app, Index: ix}
	got := doctor.CheckSteam(e.layout, sp)
	if got.Level != doctor.Warn || got.Detail != ui.DoctorSteamOutdated([]string{"steam-webhelper"}) || got.Fix != ui.DoctorSteamOutdatedFix {
		t.Errorf("outdated: %+v", got)
	}
	if !strings.Contains(got.Fix, "windoof upgrade steam") {
		t.Errorf("fix %q", got.Fix)
	}
	// Current profile, or no index: OK.
	ix.Profiles[0].Components = []string{"dxmt", "dxvk"}
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.OK {
		t.Errorf("current: %+v", got)
	}
	ix.Profiles[0].Components = append(ix.Profiles[0].Components, "steam-webhelper")
	sp.Index = nil
	if got := doctor.CheckSteam(e.layout, sp); got.Level != doctor.OK {
		t.Errorf("no index: %+v", got)
	}
}
