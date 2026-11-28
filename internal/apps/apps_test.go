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

package apps_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
)

func mustWrite(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryPutGetList(t *testing.T) {
	r := apps.Registry{Path: filepath.Join(t.TempDir(), "sub", "apps.json")}
	if l, err := r.List(); err != nil || len(l) != 0 {
		t.Fatalf("empty list: %v %v", l, err)
	}
	if _, ok, err := r.Get("x"); ok || err != nil {
		t.Fatalf("get missing: %v %v", ok, err)
	}
	for _, a := range []apps.App{
		{Name: "w3", Prefix: "w3", WinPath: `C:\Games\W3\w3.exe`},
		{Name: "a", Prefix: "pa", WinPath: `C:\a.exe`},
		{Name: "w3", Prefix: "w3", WinPath: `C:\Games\W3\w3new.exe`},
	} {
		if err := r.Put(a); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := r.Get("w3")
	if err != nil || !ok || got.WinPath != `C:\Games\W3\w3new.exe` {
		t.Fatalf("get: %+v %v %v", got, ok, err)
	}
	l, err := r.List()
	if err != nil || len(l) != 2 || l[0].Name != "a" || l[1].Name != "w3" {
		t.Fatalf("list: %+v %v", l, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(r.Path), ".apps-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestRegistryRemove(t *testing.T) {
	r := apps.Registry{Path: filepath.Join(t.TempDir(), "apps.json")}
	for _, a := range []apps.App{{Name: "a", Prefix: "p"}, {Name: "b", Prefix: "p"}, {Name: "c", Prefix: "q"}} {
		if err := r.Put(a); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Remove("c"); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove("missing"); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveByPrefix("p"); err != nil {
		t.Fatal(err)
	}
	if l, err := r.List(); err != nil || len(l) != 0 {
		t.Fatalf("list: %+v %v", l, err)
	}
}

func TestWinToUnixCaseInsensitive(t *testing.T) {
	pfx := t.TempDir()
	want := filepath.Join(pfx, "drive_c", "Program Files", "Game", "GAME.EXE")
	mustWrite(t, want, "x")
	got, err := apps.WinToUnix(pfx, `C:\program files\game\game.exe`)
	if err != nil || got != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
}

func TestWinToUnixExactFirst(t *testing.T) {
	pfx := t.TempDir()
	mustWrite(t, filepath.Join(pfx, "drive_c", "game", "a.exe"), "x")
	want := filepath.Join(pfx, "drive_c", "Game", "a.exe")
	mustWrite(t, want, "y")
	got, err := apps.WinToUnix(pfx, `c:/Game/a.exe`)
	if err != nil || got != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
}

func TestWinToUnixZDrive(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "Mein Spiel", "Spiel.exe")
	mustWrite(t, want, "x")
	got, err := apps.WinToUnix(t.TempDir(), "Z:"+filepath.ToSlash(want))
	if err != nil || got != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
}

func TestWinToUnixErrors(t *testing.T) {
	pfx := t.TempDir()
	mustWrite(t, filepath.Join(pfx, "drive_c", "a.exe"), "x")
	if _, err := apps.WinToUnix(pfx, `C:\b.exe`); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	for _, p := range []string{`a.exe`, `C:\..\x`, `Q:\a.exe`, ``} {
		if _, err := apps.WinToUnix(pfx, p); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

func TestRegistryParallelPutsKeepAll(t *testing.T) {
	r := apps.Registry{Path: filepath.Join(t.TempDir(), "apps.json")}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Put(apps.App{Name: fmt.Sprintf("a%02d", i), Prefix: "p", WinPath: `C:\x.exe`}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if l, err := r.List(); err != nil || len(l) != 20 {
		t.Fatalf("got %d apps, err %v", len(l), err)
	}
}
