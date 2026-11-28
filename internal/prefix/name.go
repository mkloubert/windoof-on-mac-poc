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

// Package prefix manages Wine prefixes: names, state, locking, creation.
package prefix

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidName checks a prefix name.
func ValidName(n string) error {
	if !validName.MatchString(n) {
		return ui.ErrPrefixName(n)
	}
	return nil
}

// hashKey is the spelling of a folder that the name hash uses. macOS file
// systems ignore case and Unicode normalization, and a folder can be reached
// through symlinks: all such spellings give the same key.
func hashKey(abs string) string {
	p := abs
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		p = real
	}
	return strings.ToLower(norm.NFC.String(p))
}

// AutoName returns the prefix name for the folder of a program. The name is
// the folder name in ASCII plus a short hash of the full path, so two
// folders with the same name get different prefixes. Different spellings of
// the same folder (case, Unicode normalization, symlinks) give the same name.
func AutoName(exeDir string) string {
	abs := exeDir
	if a, err := filepath.Abs(exeDir); err == nil {
		abs = a
	}
	abs = filepath.Clean(abs)
	var b strings.Builder
	dash := true // trims leading dashes
	for _, r := range norm.NFD.String(strings.ToLower(filepath.Base(abs))) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	base := b.String()
	if len(base) > 32 {
		base = base[:32]
	}
	base = strings.Trim(base, "-")
	if base == "" {
		base = "app"
	}
	sum := sha256.Sum256([]byte(hashKey(abs)))
	return base + "-" + hex.EncodeToString(sum[:])[:6]
}
