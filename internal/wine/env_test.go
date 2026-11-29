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

package wine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
)

func testRT() runtime.Runtime {
	return runtime.Runtime{ID: "r", Dir: "/rt", WineBin: "bin/wine", WineserverBin: "bin/wineserver"}
}

func has(env []string, entry string) bool { return slices.Contains(env, entry) }

func hasPrefix(env []string, p string) bool {
	for _, e := range env {
		if strings.HasPrefix(e, p) {
			return true
		}
	}
	return false
}

func TestEnvironOverridesSorted(t *testing.T) {
	e := Env{Runtime: testRT(), Prefix: "/p", Overrides: map[string]string{"dxgi": "n,b", "d3d11": "n,b"}}
	if env := e.Environ(nil); !has(env, "WINEDLLOVERRIDES=d3d11=n,b;dxgi=n,b") {
		t.Fatalf("got %v", env)
	}
}

func TestEnvironStripsInherited(t *testing.T) {
	base := []string{"PATH=/bin", "WINEPREFIX=/old", "DYLD_LIBRARY_PATH=x", "WINEDEBUG=err", "WINESERVER=/s",
		"VK_DRIVER_FILES=/a", "VK_ICD_FILENAMES=/b", "HOME=/h", "WINEDLLOVERRIDES=foo=n"}
	e := Env{Runtime: testRT(), Prefix: "/new", Arch: "wow64"}
	env := e.Environ(base)
	want := []string{"PATH=/bin", "HOME=/h", "WINEPREFIX=/new", "WINEARCH=wow64", "WINEDEBUG=" + DefaultDebug}
	for _, w := range want {
		if !has(env, w) {
			t.Errorf("missing %s in %v", w, env)
		}
	}
	for _, bad := range []string{"WINEPREFIX=/old", "DYLD_", "WINESERVER", "VK_", "WINEDEBUG=err", "WINEDLLOVERRIDES=foo"} {
		if hasPrefix(env, bad) {
			t.Errorf("%s not stripped: %v", bad, env)
		}
	}
	// base order is kept.
	if env[0] != "PATH=/bin" || env[1] != "HOME=/h" {
		t.Errorf("order: %v", env)
	}
}

func TestEnvironNoArch(t *testing.T) {
	env := Env{Runtime: testRT(), Prefix: "/p"}.Environ(nil)
	if hasPrefix(env, "WINEARCH=") {
		t.Errorf("WINEARCH set: %v", env)
	}
}

func TestEnvironDebug(t *testing.T) {
	// Default: errors are kept (they go to the log), fixme noise is hidden.
	if DefaultDebug != "fixme-all" {
		t.Errorf("DefaultDebug = %q", DefaultDebug)
	}
	if env := (Env{Runtime: testRT(), Prefix: "/p"}).Environ(nil); !has(env, "WINEDEBUG=fixme-all") {
		t.Errorf("got %v", env)
	}
	if env := (Env{Runtime: testRT(), Prefix: "/p", Debug: true}).Environ(nil); hasPrefix(env, "WINEDEBUG=") {
		t.Errorf("got %v", env)
	}
}

func TestEnvironVerboseSwitch(t *testing.T) {
	Verbose = true
	t.Cleanup(func() { Verbose = false })
	if env := (Env{Runtime: testRT(), Prefix: "/p"}).Environ(nil); hasPrefix(env, "WINEDEBUG=") {
		t.Errorf("verbose must not set WINEDEBUG: %v", env)
	}
}

func TestEnvironExtra(t *testing.T) {
	e := Env{Runtime: testRT(), Prefix: "/p", Extra: map[string]string{"ZED": "1", "ALPHA": "2", "WINEDEBUG": "+all"}}
	env := e.Environ([]string{"ALPHA=old"})
	if !has(env, "ALPHA=2") || !has(env, "ZED=1") || has(env, "ALPHA=old") {
		t.Fatalf("got %v", env)
	}
	if !has(env, "WINEDEBUG=+all") || has(env, "WINEDEBUG="+DefaultDebug) {
		t.Fatalf("extra must win: %v", env)
	}
	if slices.Index(env, "ALPHA=2") > slices.Index(env, "ZED=1") {
		t.Errorf("extra not sorted: %v", env)
	}
}

func TestCommandAndServer(t *testing.T) {
	e := Env{Runtime: testRT(), Prefix: "/p"}
	c := e.Command(context.Background(), "a.exe", "x y")
	if c.Path != "/rt/bin/wine" || len(c.Args) != 3 || c.Args[2] != "x y" || !has(c.Env, "WINEPREFIX=/p") {
		t.Fatalf("command: %+v", c)
	}
	s := e.Server(context.Background(), "-k")
	if s.Path != "/rt/bin/wineserver" || s.Args[1] != "-k" || !has(s.Env, "WINEPREFIX=/p") {
		t.Fatalf("server: %+v", s)
	}
}

func TestZPath(t *testing.T) {
	if got := ZPath("/a/b c/x.reg"); got != `Z:\a\b c\x.reg` {
		t.Errorf("got %q", got)
	}
}

func TestEnvironStripsVulkanSelection(t *testing.T) {
	base := []string{"CX_LIBVULKAN=/x", "CX_ACTIVE_GRAPHICS_BACKEND=vulkan", "VK_LOADER_DRIVERS_SELECT=*",
		"VK_LOADER_DEBUG=all", "VK_ADD_DRIVER_FILES=/y", "VK_INSTANCE_LAYERS=z", "HOME=/h",
		"VK_DRIVER_FILES=/d.json", "VK_ICD_FILENAMES=/i.json", "VK_ADD_IMPLICIT_LAYER_PATH=/l", "CX_FOO=bar",
		"MVK_CONFIG_LOG_LEVEL=2", "DXVK_HUD=fps"}
	env := Env{Runtime: testRT(), Prefix: "/p"}.Environ(base)
	for _, p := range []string{"CX_", "VK_"} {
		if hasPrefix(env, p) {
			t.Errorf("%s variable left in %v", p, env)
		}
	}
	for _, kv := range []string{"HOME=/h", "MVK_CONFIG_LOG_LEVEL=2", "DXVK_HUD=fps"} {
		if !has(env, kv) {
			t.Errorf("%s lost: %v", kv, env)
		}
	}
	env = Env{Runtime: testRT(), Prefix: "/p", Extra: map[string]string{"CX_LIBVULKAN": "/a b/lib"}}.Environ(base)
	n := 0
	for _, e := range env {
		if strings.HasPrefix(e, "CX_LIBVULKAN=") {
			n++
		}
	}
	if n != 1 || !has(env, "CX_LIBVULKAN=/a b/lib") {
		t.Errorf("got %v", env)
	}
}
