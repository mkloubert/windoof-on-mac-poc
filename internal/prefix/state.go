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

import "time"

// State is stored as prefix.json inside every prefix.
type State struct {
	Name           string            `json:"name"`
	Kind           string            `json:"kind"` // "auto" or "app"
	RuntimeID      string            `json:"runtime_id"`
	WoW64New       bool              `json:"wow64_new"`
	Components     map[string]string `json:"components"`
	AppliedFixes   map[string]int    `json:"applied_fixes"`
	Deps           []string          `json:"deps"`
	WindowsVersion string            `json:"windows_version,omitempty"` // last value set with winecfg -v
	Created        time.Time         `json:"created"`
	LastUsed       time.Time         `json:"last_used"`
	WindoofVersion string            `json:"windoof_version"`
	LastExe        string            `json:"last_exe"` // absolute path, set by launch.Run
}
