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

package testutil_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
)

func TestFakeRuntimeLogRoundTrip(t *testing.T) {
	rt := testutil.FakeRuntime(t, t.TempDir())
	log := filepath.Join(t.TempDir(), "log")
	pfx := filepath.Join(t.TempDir(), "pfx")
	args := []string{"C:\\Program Files\\a b.exe", `say "hi" \\ there`, "it's", "", "tab\there"}
	cmd := exec.Command(rt.Wine(), args...)
	cmd.Env = append(os.Environ(), "FAKEWINE_LOG="+log, "WINEPREFIX="+pfx, "WINEDLLOVERRIDES=d3d11=n,b;x=\"")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command(rt.Wineserver(), "-w")
	cmd.Env = append(os.Environ(), "FAKEWINE_LOG="+log)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	calls := testutil.ReadWineLog(t, log)
	if len(calls) != 2 {
		t.Fatalf("got %d calls", len(calls))
	}
	if !reflect.DeepEqual(calls[0].Argv, args) {
		t.Fatalf("argv = %q, want %q", calls[0].Argv, args)
	}
	if calls[0].Env["WINEPREFIX"] != pfx || calls[0].Env["WINEDLLOVERRIDES"] != "d3d11=n,b;x=\"" {
		t.Fatalf("env = %v", calls[0].Env)
	}
	if _, ok := calls[1].Env["WINEPREFIX"]; ok {
		t.Fatal("unset variable was logged")
	}
}

func TestFakeRuntimeWinebootAndExit(t *testing.T) {
	rt := testutil.FakeRuntime(t, t.TempDir())
	pfx := filepath.Join(t.TempDir(), "pfx")
	cmd := exec.Command(rt.Wine(), "wineboot", "--init")
	cmd.Env = append(os.Environ(), "WINEPREFIX="+pfx)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"drive_c/windows/system32", "drive_c/windows/syswow64", "system.reg"} {
		if _, err := os.Stat(filepath.Join(pfx, p)); err != nil {
			t.Fatal(err)
		}
	}
	cmd = exec.Command(rt.Wine(), "x")
	cmd.Env = append(os.Environ(), "FAKEWINE_EXIT=3")
	if err := cmd.Run(); err == nil || err.(*exec.ExitError).ExitCode() != 3 {
		t.Fatalf("want exit 3, got %v", err)
	}
}

func TestFakeRuntimeOnRunHook(t *testing.T) {
	rt := testutil.FakeRuntime(t, t.TempDir())
	out := filepath.Join(t.TempDir(), "hook.txt")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(rt.Wine(), args...)
		cmd.Env = append(os.Environ(), "FAKEWINE_ON_RUN=printf '%s|' \"$@\" >> \""+out+"\"")
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	run("wineboot", "--init") // no .exe argument: hook does not run
	if _, err := os.Stat(out); err == nil {
		t.Fatal("hook ran without an .exe argument")
	}
	run("/tmp/Setup.EXE", "a b")
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "/tmp/Setup.EXE|a b|" {
		t.Fatalf("hook output %q", got)
	}
}
