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

package prefix

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func regEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// RegFile renders registry values as a REGEDIT4 file with CRLF line endings.
// It fails on values that could break the file format.
// Values of the same key are written together, in order of first appearance.
func RegFile(vals []fixes.RegValue) (string, error) {
	return regFile(nil, vals)
}

// regFile is RegFile with keys to delete first (a "[-key]" line each, which
// also deletes the sub keys).
func regFile(deleteKeys []string, vals []fixes.RegValue) (string, error) {
	for _, k := range deleteKeys {
		if err := fixes.CheckRegShape(fixes.RegValue{Key: k}); err != nil || k == "" {
			return "", ui.ErrRegBadChars(k, "")
		}
	}
	for _, v := range vals {
		if err := fixes.CheckRegShape(v); err != nil {
			return "", err
		}
	}
	var keys []string
	byKey := map[string][]fixes.RegValue{}
	for _, v := range vals {
		if _, ok := byKey[v.Key]; !ok {
			keys = append(keys, v.Key)
		}
		byKey[v.Key] = append(byKey[v.Key], v)
	}
	var b strings.Builder
	b.WriteString("REGEDIT4\r\n")
	for _, k := range deleteKeys {
		fmt.Fprintf(&b, "\r\n[-%s]\r\n", k)
	}
	for _, k := range keys {
		fmt.Fprintf(&b, "\r\n[%s]\r\n", k)
		for _, v := range byKey[k] {
			name := `"` + regEscape(v.Name) + `"`
			if v.Name == "" {
				name = "@"
			}
			if v.Type == "REG_DWORD" {
				n, _ := strconv.ParseUint(v.Value, 0, 32)
				fmt.Fprintf(&b, "%s=dword:%08x\r\n", name, n)
			} else {
				fmt.Fprintf(&b, "%s=\"%s\"\r\n", name, regEscape(v.Value))
			}
		}
	}
	return b.String(), nil
}

// RegFileBytes renders vals like RegFile and returns the bytes of the file.
// A file with only ASCII text stays REGEDIT4. Other text (for example "™" in
// a program name) is written as UTF-16LE with a byte order mark and the
// version 5 header, because regedit reads a REGEDIT4 file in the ANSI code
// page.
func RegFileBytes(vals []fixes.RegValue) ([]byte, error) {
	return regFileBytes(nil, vals)
}

func regFileBytes(deleteKeys []string, vals []fixes.RegValue) ([]byte, error) {
	s, err := regFile(deleteKeys, vals)
	if err != nil {
		return nil, err
	}
	if !strings.ContainsFunc(s, func(r rune) bool { return r > 0x7f }) {
		return []byte(s), nil
	}
	s = "Windows Registry Editor Version 5.00" + strings.TrimPrefix(s, "REGEDIT4")
	u := utf16.Encode([]rune(s))
	out := make([]byte, 2, 2+2*len(u))
	out[0], out[1] = 0xff, 0xfe
	for _, c := range u {
		out = append(out, byte(c), byte(c>>8))
	}
	return out, nil
}
