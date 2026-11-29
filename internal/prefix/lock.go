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
	"errors"
	"os"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Lock takes an exclusive lock for a prefix and blocks until it has it.
// The returned function releases the lock.
func (m Manager) Lock(name string) (func(), error) {
	return paths.LockFile(m.Layout.Prefix(name) + ".lock")
}

func (m Manager) runningFile(name string) string { return m.Layout.Prefix(name) + ".running" }

// MarkRunning takes a shared lock that says a program runs in the prefix.
// Several programs can hold it at the same time. The returned function
// releases it.
func (m Manager) MarkRunning(name string) (func(), error) {
	return paths.LockFileShared(m.runningFile(name))
}

// RunningFile takes the shared "running" lock like MarkRunning, but returns
// the open lock file. Give it to a child process (for example Steam started
// in the background) and close it here: the lock then lasts as long as the
// child keeps the file open.
func (m Manager) RunningFile(name string) (*os.File, error) {
	return paths.SharedLockFile(m.runningFile(name))
}

// LockIdle makes sure that no program runs in the prefix and keeps it so
// until the returned function is called. It does not wait: if a program
// runs, it fails with ui.ErrPrefixRunning.
func (m Manager) LockIdle(name string) (func(), error) {
	unlock, err := paths.TryLockFile(m.runningFile(name))
	if errors.Is(err, paths.ErrLocked) {
		return nil, ui.ErrPrefixRunningNamed(name)
	}
	return unlock, err
}
