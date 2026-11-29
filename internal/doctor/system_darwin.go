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

//go:build darwin

package doctor

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const quarantineAttr = "com.apple.quarantine"

// Mac is the System of a real Mac.
type Mac struct{}

// NewSystem returns the System of this machine.
func NewSystem() System { return Mac{} }

// MacOSVersion runs sw_vers.
func (Mac) MacOSVersion() (string, error) {
	out, err := exec.Command("sw_vers", "-productVersion").Output()
	return strings.TrimSpace(string(out)), err
}

// AppleSilicon reports whether this is an arm64 Mac.
func (Mac) AppleSilicon() bool {
	out, err := exec.Command("sysctl", "-n", "hw.optional.arm64").Output()
	return err == nil && strings.TrimSpace(string(out)) == "1"
}

// Rosetta reports whether x86_64 programs can run.
func (Mac) Rosetta() bool {
	return exec.Command("arch", "-x86_64", "/usr/bin/true").Run() == nil
}

// FreeBytes returns the free space of the volume that holds path. If path
// does not exist yet, the nearest existing parent is used.
func (Mac) FreeBytes(path string) (uint64, error) {
	for {
		var st unix.Statfs_t
		err := unix.Statfs(path, &st)
		if err == nil {
			return st.Bavail * uint64(st.Bsize), nil
		}
		parent := filepath.Dir(path)
		if !errors.Is(err, unix.ENOENT) || parent == path {
			return 0, err
		}
		path = parent
	}
}

// HasQuarantine reports whether dir or anything below it carries the flag.
func (Mac) HasQuarantine(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if _, err := unix.Lgetxattr(p, quarantineAttr, nil); err == nil {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// ClearQuarantine removes the flag from dir and everything below it.
func (Mac) ClearQuarantine(dir string) error {
	return filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		err = unix.Lremovexattr(p, quarantineAttr)
		if err != nil && !errors.Is(err, unix.ENOATTR) && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}

// Innoextract looks for innoextract in PATH.
func (Mac) Innoextract() (string, bool) { return findInnoextract() }
