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

package macapp

import (
	"fmt"
	"os/exec"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Sign signs the app ad hoc. The app is made locally, so it has no quarantine.
func Sign(appPath string) error {
	out, err := exec.Command("codesign", "-f", "-s", "-", appPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %v: %s", ui.ErrMacAppCodesign, err, out)
	}
	return nil
}
