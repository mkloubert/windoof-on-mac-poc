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

package steam_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLibrariesSecondDisk(t *testing.T) {
	root := t.TempDir()
	steamDir := filepath.Join(root, "c", "Program Files (x86)", "Steam")
	second := filepath.Join(root, "d", "SteamLibrary")
	if err := os.MkdirAll(second, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(steamDir, "steamapps", "libraryfolders.vdf"), `"libraryfolders"
{
	"0" { "path" "C:\\Program Files (x86)\\Steam" "apps" { "32360" "123" } }
	"1" { "path" "D:\\SteamLibrary" }
	"2" { "path" "D:\\SteamLibrary" }
	"3" { "path" "E:\\Gone" }
}
`)
	conv := func(win string) (string, error) {
		switch win {
		case `C:\Program Files (x86)\Steam`:
			return steamDir, nil
		case `D:\SteamLibrary`:
			return second, nil
		case `E:\Gone`:
			return filepath.Join(root, "e", "Gone"), nil
		}
		return "", fmt.Errorf("bad %s", win)
	}
	libs, err := steam.Libraries(steamDir, conv)
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 2 || libs[0] != steamDir || libs[1] != second {
		t.Fatalf("libs: %v", libs)
	}
}

func TestLibrariesOldFormatAndNoFile(t *testing.T) {
	root := t.TempDir()
	steamDir := filepath.Join(root, "Steam")
	second := filepath.Join(root, "Lib")
	os.MkdirAll(second, 0o755)
	libs, err := steam.Libraries(steamDir, nil)
	if err != nil || len(libs) != 0 {
		t.Fatalf("missing steam dir: %v %v", libs, err)
	}
	write(t, filepath.Join(steamDir, "steamapps", "libraryfolders.vdf"), `"LibraryFolders"
{
	"TimeNextStatsReport"	"1"
	"1"	"D:\\Lib"
}
`)
	conv := func(string) (string, error) { return second, nil }
	libs, err = steam.Libraries(steamDir, conv)
	if err != nil || len(libs) != 2 || libs[1] != second {
		t.Fatalf("old format: %v %v", libs, err)
	}
}

func manifest(id int, name, dir string, flags int) string {
	return fmt.Sprintf("\"AppState\"\n{\n\t\"appid\"\t\"%d\"\n\t\"name\"\t\"%s\"\n\t\"StateFlags\"\t\"%d\"\n\t\"installdir\"\t\"%s\"\n}\n", id, name, flags, dir)
}

func TestScanAppsInstalledFlag(t *testing.T) {
	lib := t.TempDir()
	sa := filepath.Join(lib, "steamapps")
	for i, f := range []int{4, 6, 1030, 2} {
		id := 100 + i
		write(t, filepath.Join(sa, fmt.Sprintf("appmanifest_%d.acf", id)), manifest(id, fmt.Sprintf("Game %d", i), "G", f))
	}
	write(t, filepath.Join(sa, "appmanifest_999.acf"), `"AppState" { "appid" `)
	apps, err := steam.ScanApps([]string{lib})
	if err == nil {
		t.Fatal("expected a joined error for the broken manifest")
	}
	if len(apps) != 4 {
		t.Fatalf("apps: %v", apps)
	}
	want := []bool{true, true, true, false}
	flags := []int{4, 6, 1030, 2}
	for i, a := range apps {
		if a.Installed != want[i] || a.StateFlags != flags[i] || a.AppID != 100+i || a.Library != lib {
			t.Fatalf("app %d: %+v", i, a)
		}
	}
	if got := apps[0].Dir(); got != filepath.Join(lib, "steamapps", "common", "G") {
		t.Fatalf("dir: %s", got)
	}
}

func TestMatchUnicode(t *testing.T) {
	apps := []steam.App{
		{AppID: 32360, Name: "The Secret of Monkey Island™ Special Edition"},
		{AppID: 5, Name: "Other"},
	}
	for _, q := range []string{"Monkey", "monkey island™", "32360"} {
		got := steam.Match(apps, q)
		if len(got) != 1 || got[0].AppID != 32360 {
			t.Fatalf("%q: %v", q, got)
		}
	}
	if len(steam.Match(apps, "zzz")) != 0 || len(steam.Match(apps, "77")) != 0 {
		t.Fatal("unexpected match")
	}
}

func TestScanAppsBuildID(t *testing.T) {
	lib := t.TempDir()
	sa := filepath.Join(lib, "steamapps")
	write(t, filepath.Join(sa, "appmanifest_100.acf"), "\"AppState\"\n{\n\t\"appid\"\t\"100\"\n\t\"name\"\t\"With\"\n\t\"buildid\"\t\"12345\"\n\t\"installdir\"\t\"A\"\n}\n")
	write(t, filepath.Join(sa, "appmanifest_101.acf"), manifest(101, "Without", "B", 4))
	apps, err := steam.ScanApps([]string{lib})
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 2 {
		t.Fatalf("apps: %v", apps)
	}
	for _, a := range apps {
		want := ""
		if a.AppID == 100 {
			want = "12345"
		}
		if a.BuildID != want {
			t.Fatalf("app %d: build id %q, want %q", a.AppID, a.BuildID, want)
		}
	}
}

func TestLibraryReadable(t *testing.T) {
	lib := t.TempDir()
	if err := os.MkdirAll(filepath.Join(lib, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !steam.LibraryReadable(lib) {
		t.Fatal("existing library should be readable")
	}
	if steam.LibraryReadable(filepath.Join(lib, "missing")) {
		t.Fatal("missing library should not be readable")
	}
}
