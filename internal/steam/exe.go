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
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	maxScanDepth   = 4      // folders below the game folder
	maxScanEntries = 50_000 // files and folders the scan looks at
)

// Exe names (lowercase) that are never the game.
var (
	skipExePrefixes = []string{"unins", "unitycrashhandler", "crashreport", "vc_redist", "dxsetup"}
	skipExeParts    = []string{"setup", "redist"}
)

// GameExe returns the unix path of the game exe and its arguments. It reads
// the launch entries from appinfoPath first (or from its shard file, see
// appinfoFile). If that gives no usable exe, it takes the largest PE file
// in app.Dir() (at most four folders deep) that is not a helper program.
// The path is always inside app.Dir(), also after symlinks are resolved.
func GameExe(app App, appinfoPath string) (string, string, error) {
	dir, realDir, err := appDir(app)
	if err != nil {
		return "", "", ui.ErrSteamGameExe(app.AppID, err)
	}
	var infoErr error
	if appinfoPath != "" {
		var l []Launch
		l, infoErr = launchesFromFile(appinfoPath, app.AppID)
		if infoErr == nil {
			// Try the entries in rank order. A missing or unsafe exe moves on
			// to the next entry.
			var errs []error
			for _, e := range rankWindows(l) {
				p, err := exeInDir(realDir, dir, e.Executable)
				if err == nil {
					return p, e.Arguments, nil
				}
				errs = append(errs, err)
			}
			infoErr = errors.Join(errs...)
		}
	}
	p, err := scanExe(dir, realDir)
	if err != nil {
		return "", "", ui.ErrSteamGameExe(app.AppID, errors.Join(err, infoErr))
	}
	return p, "", nil
}

// appinfoShard returns the shard index of appid. Steam (version 42) splits
// appinfo.vdf into 256 files. See the SteamAppInfo README.
func appinfoShard(appid uint32) uint32 {
	h := appid
	h ^= h >> 16
	h *= 0x85EBCA6B
	h ^= h >> 13
	h *= 0xC2B2AE35
	h ^= h >> 16
	return h & 0xFF
}

// appinfoFile opens appinfoPath. If it does not exist, it opens the shard
// file appinfo/appinfo_XX.vdf next to it. Only regular files are opened, so
// a FIFO or a device never blocks the open.
func appinfoFile(appinfoPath string, appid int) (*os.File, error) {
	err := regularFile(appinfoPath)
	if err == nil {
		return os.Open(appinfoPath)
	}
	if !errors.Is(err, fs.ErrNotExist) || appid <= 0 || appid > 0xFFFFFFFF {
		return nil, err
	}
	shard := appinfoShard(uint32(appid))
	dir := filepath.Join(filepath.Dir(appinfoPath), "appinfo")
	for _, name := range []string{fmt.Sprintf("appinfo_%02x.vdf", shard), fmt.Sprintf("appinfo_%02X.vdf", shard)} {
		p := filepath.Join(dir, name)
		if e := regularFile(p); e == nil {
			return os.Open(p)
		}
	}
	return nil, err
}

// regularFile returns nil if p is a regular file (after symlinks).
func regularFile(p string) error {
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%w: %s", ErrAppinfoFormat, p)
	}
	return nil
}

func launchesFromFile(appinfoPath string, appid int) ([]Launch, error) {
	f, err := appinfoFile(appinfoPath, appid)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, ErrAppinfoFormat
	}
	return ReadLaunches(f, st.Size(), appid)
}

// unsafeRel reports whether a relative path from a Steam file (with / or \)
// could leave its base folder.
func unsafeRel(p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.TrimSpace(p) == "" || path.IsAbs(p) || strings.ContainsRune(p, 0) {
		return true
	}
	if len(p) >= 2 && p[1] == ':' {
		return true // drive letter
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// inside reports whether p is below base (not base itself).
func inside(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// appDir checks app.Dir(). It returns the folder and the real folder. The
// real folder must be realLib/steamapps/common/<installdir>, where realLib
// is the library with all symlinks resolved. So no symlink on the way from
// the library to the game folder can lead somewhere else.
func appDir(app App) (dir, realDir string, err error) {
	if app.Library == "" || unsafeRel(app.InstallDir) {
		return "", "", fmt.Errorf("%w: %q", ui.ErrSteamUnsafePath, app.InstallDir)
	}
	lib := filepath.Clean(app.Library)
	dir = app.Dir()
	if !inside(filepath.Join(lib, "steamapps", "common"), dir) {
		return "", "", fmt.Errorf("%w: %s", ui.ErrSteamUnsafePath, dir)
	}
	realLib, err := filepath.EvalSymlinks(lib)
	if err != nil {
		return "", "", err
	}
	realDir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", "", err
	}
	want := filepath.Join(realLib, "steamapps", "common", app.InstallDir)
	if realDir != want {
		return "", "", fmt.Errorf("%w: %s", ui.ErrSteamUnsafePath, realDir)
	}
	return dir, realDir, nil
}

// exeInDir joins a Windows style relative exe path to dir and checks that
// the file exists and its real path stays inside realDir.
func exeInDir(realDir, dir, exe string) (string, error) {
	if unsafeRel(exe) {
		return "", fmt.Errorf("%w: %q", ui.ErrSteamUnsafePath, exe)
	}
	p := filepath.Join(dir, filepath.FromSlash(strings.ReplaceAll(exe, `\`, "/")))
	if !inside(dir, p) {
		return "", fmt.Errorf("%w: %q", ui.ErrSteamUnsafePath, exe)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	if !inside(realDir, real) {
		return "", fmt.Errorf("%w: %s", ui.ErrSteamUnsafePath, real)
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%w: %s", ui.ErrSteamUnsafePath, p)
	}
	return p, nil
}

func helperExe(name string) bool {
	n := strings.ToLower(name)
	for _, s := range skipExePrefixes {
		if strings.HasPrefix(n, s) {
			return true
		}
	}
	for _, s := range skipExeParts {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// scanExe returns the largest PE exe in dir that is not a helper. It walks
// real (dir with symlinks resolved) and does not follow symlinks below it.
func scanExe(dir, real string) (string, error) {
	type cand struct {
		rel  string
		size int64
	}
	var list []cand
	seen := 0
	err := filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == real {
				return err
			}
			return nil // skip folders we cannot read
		}
		seen++
		if seen > maxScanEntries {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(real, p)
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if rel != "." && len(strings.Split(rel, string(filepath.Separator))) > maxScanDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(p), ".exe") || helperExe(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		list = append(list, cand{rel, info.Size()})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].size > list[j].size })
	for _, c := range list {
		if _, err := peinfo.Read(filepath.Join(real, c.rel)); err == nil {
			return filepath.Join(dir, c.rel), nil
		}
	}
	return "", ui.ErrSteamNoExe
}
