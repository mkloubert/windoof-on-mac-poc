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

package paths_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
)

func TestDefaultHonorsEnv(t *testing.T) {
	t.Setenv("WINDOOF_HOME", "/tmp/wd")
	l, err := paths.Default()
	if err != nil {
		t.Fatal(err)
	}
	if l.Prefix("x") != "/tmp/wd/prefixes/x" {
		t.Fatal(l.Prefix("x"))
	}
	if l.Component("dxmt", "0.80") != "/tmp/wd/components/dxmt/0.80" {
		t.Fatal(l.Component("dxmt", "0.80"))
	}
	if l.Overlays() != "/tmp/wd/runtimes/.overlays" {
		t.Fatal(l.Overlays())
	}
	for got, want := range map[string]string{
		l.Config():      "/tmp/wd/config.toml",
		l.IndexDir():    "/tmp/wd/index",
		l.LocalFixes():  "/tmp/wd/fixes/local",
		l.Runtime("r1"): "/tmp/wd/runtimes/r1",
		l.Apps():        "/tmp/wd/apps.json",
		l.Cache():       "/tmp/wd/cache",
		l.Logs("p"):     "/tmp/wd/logs/p",
	} {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestDefaultDarwinPath(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin only")
	}
	t.Setenv("WINDOOF_HOME", "")
	l, err := paths.Default()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(l.Root, "Library/Application Support/windoof") {
		t.Fatal(l.Root)
	}
}
