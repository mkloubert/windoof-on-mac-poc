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

package fixes

import (
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// ClientVersion is the windoof version. Only cmd/windoof sets it. "dev"
// (or empty) means a development build, which accepts every fix.
var ClientVersion = "dev"

// parseVersion parses "X.Y.Z" with plain numbers.
func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" {
			return v, false
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return v, false
			}
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// CheckMinWindoof checks the shape of a min_windoof value: "X.Y.Z" or empty.
func CheckMinWindoof(id, min string) error {
	if min == "" {
		return nil
	}
	if _, ok := parseVersion(min); !ok {
		return ui.ErrEntryMinWindoof(id, min)
	}
	return nil
}

// parseClient parses a client version: an optional leading "v", the core
// "X.Y.Z", then an optional "-pre-release" and an optional "+build" part.
// pre tells whether a pre-release part is there.
func parseClient(s string) (v [3]int, pre, ok bool) {
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		if i == len(s)-1 {
			return v, false, false
		}
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		if i == len(s)-1 {
			return v, false, false
		}
		s, pre = s[:i], true
	}
	v, ok = parseVersion(s)
	return v, pre, ok
}

// NeedsNewer tells if client is older than min. A dev build ("dev" or
// empty) never needs newer. A pre-release is older than its core version
// ("0.9.0-beta.1" < "0.9.0"); a "+build" part is ignored. Any other client
// version that does not parse needs newer, so the gate fails closed.
func NeedsNewer(min, client string) bool {
	if min == "" || client == "" || client == "dev" {
		return false
	}
	m, ok := parseVersion(min)
	if !ok {
		return false
	}
	c, pre, ok := parseClient(client)
	if !ok {
		return true
	}
	for i := range m {
		if c[i] != m[i] {
			return c[i] < m[i]
		}
	}
	return pre
}
