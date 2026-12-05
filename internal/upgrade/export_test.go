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

package upgrade

import (
	"testing"
	"time"
)

// SetServerWait sets how long the upgrade waits for Wine programs after
// wineboot, until the test ends.
func SetServerWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := serverWait
	serverWait = d
	t.Cleanup(func() { serverWait = old })
}
