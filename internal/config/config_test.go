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

package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
)

func TestMergeOrder(t *testing.T) {
	dxvk, dxmt := config.DXVK, config.DXMT
	got := config.Merge(
		config.Settings{Gfx: &dxvk, Env: map[string]string{"A": "1", "B": "1"}, Deps: []string{"vcrun2022"}},
		config.Settings{Gfx: &dxmt, Env: map[string]string{"B": "2"}, Deps: []string{"d3dx9", "vcrun2022"}, Args: []string{"-w"}},
		config.Settings{Args: []string{}},
	)
	if *got.Gfx != dxmt {
		t.Errorf("Gfx = %v", *got.Gfx)
	}
	if !reflect.DeepEqual(got.Env, map[string]string{"A": "1", "B": "2"}) {
		t.Errorf("Env = %v", got.Env)
	}
	if !reflect.DeepEqual(got.Deps, []string{"vcrun2022", "d3dx9"}) {
		t.Errorf("Deps = %v", got.Deps)
	}
	if got.Args == nil || len(got.Args) != 0 {
		t.Errorf("Args = %#v, want non-nil empty", got.Args)
	}
}

func TestParseBackend(t *testing.T) {
	if b, err := config.ParseBackend("dxmt"); err != nil || b != config.DXMT {
		t.Errorf("got %v, %v", b, err)
	}
	if _, err := config.ParseBackend("nope"); err == nil {
		t.Error("want error")
	}
}

func TestGlobalRoundTripAndMissing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.toml")
	g, err := config.LoadGlobal(p)
	if err != nil || !reflect.DeepEqual(g, config.Global{}) {
		t.Fatalf("missing file: %v %v", g, err)
	}
	gfx := config.DXVK
	in := config.Global{DefaultRuntime: "wine-10", IndexURL: "https://x/y", Defaults: config.Settings{Gfx: &gfx, Env: map[string]string{"A": "1"}}}
	if err := config.SaveGlobal(p, in); err != nil {
		t.Fatal(err)
	}
	out, err := config.LoadGlobal(p)
	if err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip: %+v %v", out, err)
	}
}

func TestLoadSettings(t *testing.T) {
	s, err := config.LoadSettings(filepath.Join(t.TempDir(), "windoof.toml"))
	if err != nil || !reflect.DeepEqual(s, config.Settings{}) {
		t.Fatalf("%v %v", s, err)
	}
}

func TestLoadRejectsUnknownGfx(t *testing.T) {
	dir := t.TempDir()
	toml := filepath.Join(dir, "windoof.toml")
	os.WriteFile(toml, []byte("gfx = \"metal\"\n"), 0o644)
	if _, err := config.LoadSettings(toml); err == nil || !strings.Contains(err.Error(), "metal") || !strings.Contains(err.Error(), toml) {
		t.Errorf("windoof.toml: err %v", err)
	}
	global := filepath.Join(dir, "config.toml")
	os.WriteFile(global, []byte("[defaults]\ngfx = \"metal\"\n"), 0o644)
	if _, err := config.LoadGlobal(global); err == nil || !strings.Contains(err.Error(), "metal") {
		t.Errorf("config.toml: err %v", err)
	}
	os.WriteFile(toml, []byte("gfx = \"dxvk\"\n"), 0o644)
	if s, err := config.LoadSettings(toml); err != nil || *s.Gfx != config.DXVK {
		t.Errorf("valid gfx: %v %v", s, err)
	}
}
