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

	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
)

func regEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// RegFile renders registry values as a REGEDIT4 file with CRLF line endings.
// It fails on values that could break the file format.
// Values of the same key are written together, in order of first appearance.
func RegFile(vals []fixes.RegValue) (string, error) {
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
