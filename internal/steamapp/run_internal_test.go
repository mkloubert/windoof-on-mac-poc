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

package steamapp

import (
	"slices"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	cases := map[string][]string{
		"":                            nil,
		"  ":                          nil,
		"-a -b":                       {"-a", "-b"},
		`-dir "C:\Games\My Game™" -x`: {"-dir", `C:\Games\My Game™`, "-x"},
		`""`:                          {""},
		"\t-a\t\t-b ":                 {"-a", "-b"},
		`-x "open`:                    {"-x", "open"},
	}
	for in, want := range cases {
		if got := splitArgs(in); !slices.Equal(got, want) {
			t.Errorf("splitArgs(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestActiveUser(t *testing.T) {
	cases := map[string]bool{
		"": false,
		"HKEY_CURRENT_USER\\Software\\Valve\\Steam\\ActiveProcess\r\n    ActiveUser    REG_DWORD    0x1a2b\r\n\r\n": true,
		"    ActiveUser    REG_DWORD    0x0\r\n":     false,
		"    activeuser    reg_dword    0X10\n":      true,
		"    ActiveUser    REG_SZ    1\n":            false,
		"    ActiveUser    REG_DWORD    0xzz\n":      false,
		"    ActiveUser    REG_DWORD    0x1ffffffff": false,
		"Error: unable to find the value\n":          false,
	}
	for in, want := range cases {
		if got := activeUser(in); got != want {
			t.Errorf("activeUser(%q) = %v, want %v", in, got, want)
		}
	}
}
