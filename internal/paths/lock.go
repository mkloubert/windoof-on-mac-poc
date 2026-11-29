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

package paths

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// ErrLocked is returned by TryLockFile if another holder has the lock.
var ErrLocked = ui.ErrLocked

// LockShared takes the exclusive lock of the shared data (runtimes,
// components, overlays and the index) and blocks until it has it. The
// returned function releases the lock. The lock must not be taken twice by
// the same process: that would block forever.
func (l Layout) LockShared() (func(), error) {
	return LockFile(filepath.Join(l.Root, ".install.lock"))
}

// LockFile takes an exclusive lock on path and blocks until it has it.
func LockFile(path string) (func(), error) { return flock(path, unix.LOCK_EX) }

// LockFileShared takes a shared lock on path and blocks until it has it.
func LockFileShared(path string) (func(), error) { return flock(path, unix.LOCK_SH) }

// SharedLockFile takes a shared lock on path, blocks until it has it, and
// returns the open file. The lock is held until every copy of the file is
// closed, so a child process that gets the file keeps the lock after this
// process ends. Never unlock it with flock: that would end the lock for the
// child, too.
func SharedLockFile(path string) (*os.File, error) { return lockedFile(path, unix.LOCK_SH) }

// TryLockFile takes an exclusive lock on path without waiting. If someone
// else holds a lock on path, it returns ErrLocked.
func TryLockFile(path string) (func(), error) {
	unlock, err := flock(path, unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return nil, ErrLocked
	}
	return unlock, err
}

// lockedFile opens path (it is created if needed) and locks it with how.
func lockedFile(path string, how int) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), how)
		if err != unix.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func flock(path string, how int) (func(), error) {
	f, err := lockedFile(path, how)
	if err != nil {
		return nil, err
	}
	return func() {
		unix.Flock(int(f.Fd()), unix.LOCK_UN)
		f.Close()
	}, nil
}
