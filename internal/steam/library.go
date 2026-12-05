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

package steam

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// App is one Steam app found in a library.
type App struct {
	AppID      int
	Name       string
	InstallDir string
	Library    string
	Installed  bool
	// StateFlags is the raw StateFlags value of the manifest. 4 alone
	// means fully installed with no update or check pending.
	StateFlags int
	BuildID    string
}

// FullyInstalled reports whether Steam is done with the app: it is
// installed and Steam does not update, download or check it now.
func (a App) FullyInstalled() bool { return a.StateFlags == 4 }

// Dir returns the folder of the installed files.
func (a App) Dir() string {
	return filepath.Join(a.Library, "steamapps", "common", a.InstallDir)
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Libraries returns steamDir and the extra library folders from
// steamapps/libraryfolders.vdf. winToUnix turns a Windows path into a path
// inside the prefix. Duplicates and missing folders are left out.
func Libraries(steamDir string, winToUnix func(string) (string, error)) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = filepath.Clean(p)
		if seen[p] || !isDir(p) {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	add(steamDir)

	file := filepath.Join(steamDir, "steamapps", "libraryfolders.vdf")
	f, err := os.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return out, ui.ErrSteamFile(file, err)
	}
	defer f.Close()
	root, err := ParseText(f)
	if err != nil {
		return out, ui.ErrSteamFile(file, err)
	}
	folders, ok := root.Get("libraryfolders")
	if !ok {
		return out, nil
	}
	var errs []error
	for _, c := range folders.Children {
		if _, err := strconv.Atoi(c.Key); err != nil {
			continue
		}
		win := c.Value // old format
		if len(c.Children) > 0 {
			p, _ := c.Get("path")
			win = p.Value
		}
		if win == "" || winToUnix == nil {
			continue
		}
		unix, err := winToUnix(win)
		if err != nil {
			errs = append(errs, ui.ErrSteamFile(file, err))
			continue
		}
		add(unix)
	}
	return out, errors.Join(errs...)
}

// ScanApps reads every appmanifest in the libraries. Broken manifests are
// skipped and returned as one joined error.
func ScanApps(libraries []string) ([]App, error) {
	var apps []App
	var errs []error
	for _, lib := range libraries {
		files, _ := filepath.Glob(filepath.Join(lib, "steamapps", "appmanifest_*.acf"))
		for _, file := range files {
			a, err := readManifest(file, lib)
			if err != nil {
				errs = append(errs, ui.ErrSteamFile(file, err))
				continue
			}
			apps = append(apps, a)
		}
	}
	sort.SliceStable(apps, func(i, j int) bool {
		if apps[i].Name != apps[j].Name {
			return apps[i].Name < apps[j].Name
		}
		return apps[i].AppID < apps[j].AppID
	})
	return apps, errors.Join(errs...)
}

func readManifest(file, lib string) (App, error) {
	f, err := os.Open(file)
	if err != nil {
		return App{}, err
	}
	defer f.Close()
	root, err := ParseText(f)
	if err != nil {
		return App{}, err
	}
	st, ok := root.Get("AppState")
	if !ok {
		return App{}, ui.ErrSteamManifestField("AppState")
	}
	str := func(key string) string {
		v, _ := st.Get(key)
		return v.Value
	}
	id, err := strconv.Atoi(str("appid"))
	if err != nil || id <= 0 {
		return App{}, ui.ErrSteamManifestField("appid")
	}
	flags, _ := strconv.Atoi(str("StateFlags"))
	return App{
		AppID:      id,
		Name:       str("name"),
		InstallDir: str("installdir"),
		Library:    lib,
		Installed:  flags&4 != 0,
		StateFlags: flags,
		BuildID:    str("buildid"),
	}, nil
}

// LibraryReadable reports whether the steamapps folder of lib can be read.
func LibraryReadable(lib string) bool {
	_, err := os.ReadDir(filepath.Join(lib, "steamapps"))
	return err == nil
}

// Match finds apps by AppID (if query is a number) or by a case-insensitive
// part of the name.
func Match(apps []App, query string) []App {
	var out []App
	if id, err := strconv.Atoi(strings.TrimSpace(query)); err == nil {
		for _, a := range apps {
			if a.AppID == id {
				out = append(out, a)
			}
		}
		return out
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	for _, a := range apps {
		if strings.Contains(strings.ToLower(a.Name), q) {
			out = append(out, a)
		}
	}
	return out
}
