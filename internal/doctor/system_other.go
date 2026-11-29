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

//go:build !darwin

package doctor

import "github.com/mkloubert/windoof-on-mac-poc/internal/ui"

// Other is the System of a machine that is not a Mac. It reports a failure
// for the macOS check and does nothing else.
type Other struct{}

// NewSystem returns the System of this machine.
func NewSystem() System { return Other{} }

// MacOSVersion always fails: windoof runs only on macOS.
func (Other) MacOSVersion() (string, error) { return "", ui.ErrDoctorOnlyMacOS }

// AppleSilicon is always false.
func (Other) AppleSilicon() bool { return false }

// Rosetta is always false.
func (Other) Rosetta() bool { return false }

// FreeBytes is not known.
func (Other) FreeBytes(string) (uint64, error) { return 0, ui.ErrDoctorOnlyMacOS }

// HasQuarantine is always false.
func (Other) HasQuarantine(string) bool { return false }

// ClearQuarantine does nothing.
func (Other) ClearQuarantine(string) error { return nil }

// Innoextract looks for innoextract in PATH.
func (Other) Innoextract() (string, bool) { return findInnoextract() }
