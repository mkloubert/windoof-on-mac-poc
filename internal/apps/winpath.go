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

package apps

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// WinToUnix maps a Windows path inside a prefix to an existing Unix path.
// C: is drive_c, Z: is the Unix root, other drives go through dosdevices.
// Each segment is matched exactly first, then without regard to case.
func WinToUnix(prefixDir, winPath string) (string, error) {
	if len(winPath) < 2 || winPath[1] != ':' {
		return "", ui.ErrWinPathInvalid(winPath)
	}
	drive := strings.ToLower(winPath[:1])
	var cur string
	switch {
	case drive == "c":
		cur = filepath.Join(prefixDir, "drive_c")
	case drive == "z":
		cur = "/"
	case drive >= "a" && drive <= "y":
		cur = filepath.Join(prefixDir, "dosdevices", drive+":")
	default:
		return "", ui.ErrWinPathInvalid(winPath)
	}
	rest := strings.ReplaceAll(winPath[2:], `\`, "/")
	for _, seg := range strings.Split(rest, "/") {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", ui.ErrWinPathInvalid(winPath)
		}
		next, err := matchSegment(cur, seg)
		if err != nil {
			return "", ui.ErrWinPathNotFound(winPath, err)
		}
		cur = next
	}
	if _, err := os.Stat(cur); err != nil {
		return "", ui.ErrWinPathNotFound(winPath, err)
	}
	return cur, nil
}

func matchSegment(dir, seg string) (string, error) {
	exact := filepath.Join(dir, seg)
	if _, err := os.Lstat(exact); err == nil {
		return exact, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), seg) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", fs.ErrNotExist
}
