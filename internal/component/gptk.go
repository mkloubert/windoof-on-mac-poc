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

package component

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// SearchGPTK looks for Game Porting Toolkit trees in the usual places and
// returns directories that can be passed to ImportGPTK.
func SearchGPTK() []string {
	var out []string
	vols, _ := filepath.Glob("/Volumes/*/redist/lib/external/D3DMetal.framework")
	for _, v := range vols {
		out = append(out, strings.TrimSuffix(v, "/redist/lib/external/D3DMetal.framework"))
	}
	app := "/Applications/Game Porting Toolkit.app/Contents/Resources/wine"
	if _, err := os.Stat(filepath.Join(app, "lib", "external", "D3DMetal.framework")); err == nil {
		out = append(out, app)
	}
	return out
}

// PlutilVersion reads CFBundleShortVersionString of a framework with plutil.
func PlutilVersion(frameworkDir string) (string, error) {
	plist := filepath.Join(frameworkDir, "Resources", "Info.plist")
	out, err := exec.Command("plutil", "-extract", "CFBundleShortVersionString", "raw", plist).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// MountDMG mounts a disk image read-only and returns the mount point and a
// function that detaches it again.
func MountDMG(dmg string) (mountpoint string, detach func() error, err error) {
	mountpoint, err = os.MkdirTemp("", "windoof-gptk-")
	if err != nil {
		return "", nil, err
	}
	cmd := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mountpoint, dmg)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(mountpoint)
		return "", nil, ui.ErrGPTKMount(dmg, commandError(err, out))
	}
	detach = func() error {
		err := exec.Command("hdiutil", "detach", mountpoint).Run()
		os.Remove(mountpoint)
		return err
	}
	return mountpoint, detach, nil
}

func commandError(err error, out []byte) error {
	if msg := strings.TrimSpace(string(out)); msg != "" {
		return fmt.Errorf("%w: %s", err, msg)
	}
	return err
}
