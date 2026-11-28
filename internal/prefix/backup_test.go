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

package prefix_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func newManager(t *testing.T, now time.Time) (prefix.Manager, prefix.State) {
	t.Helper()
	layout := paths.Layout{Root: t.TempDir()}
	m := prefix.Manager{Layout: layout, Now: func() time.Time { return now }}
	st := prefix.State{Name: "p", Components: map[string]string{"dxvk": "1"}}
	if err := os.MkdirAll(layout.Prefix("p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(st); err != nil {
		t.Fatal(err)
	}
	return m, st
}

func TestBackupSameSecondGetsSuffix(t *testing.T) {
	m, st := newManager(t, time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC))
	var dirs []string
	for range 3 {
		d, err := m.Backup(st, nil)
		if err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, filepath.Base(d))
	}
	want := []string{"20261128-100000", "20261128-100000-2", "20261128-100000-3"}
	for i := range want {
		if dirs[i] != want[i] {
			t.Errorf("dirs %v, want %v", dirs, want)
		}
	}
}

func TestRollbackPicksNewestAndDeletesAbsentFiles(t *testing.T) {
	m, st := newManager(t, time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC))
	pdir := m.Layout.Prefix("p")
	mustWrite(t, filepath.Join(pdir, "user.reg"), "v1")
	if _, err := m.Backup(st, []string{"drive_c/windows/system32/a.dll"}); err != nil {
		t.Fatal(err)
	}
	// Second backup in the same second, taken later: user.reg is v2 then.
	mustWrite(t, filepath.Join(pdir, "user.reg"), "v2")
	if _, err := m.Backup(st, []string{"drive_c/windows/system32/a.dll"}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(pdir, "user.reg"), "v3")
	mustWrite(t, filepath.Join(pdir, "drive_c/windows/system32/a.dll"), "new file")
	if err := m.Rollback("p"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(pdir, "user.reg")); string(b) != "v2" {
		t.Errorf("user.reg %q, want v2", b)
	}
	if fileExists(filepath.Join(pdir, "drive_c/windows/system32/a.dll")) {
		t.Error("a.dll did not exist at backup time and must be deleted")
	}
	// The older backup is still there.
	if err := m.Rollback("p"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(pdir, "user.reg")); string(b) != "v1" {
		t.Errorf("user.reg %q, want v1", b)
	}
	if err := m.Rollback("p"); !errors.Is(err, ui.ErrNoBackup) {
		t.Errorf("err %v, want ErrNoBackup", err)
	}
}

func TestBackupRejectsEscapingPaths(t *testing.T) {
	m, st := newManager(t, time.Now())
	for _, bad := range []string{"../x", "/etc/passwd", ""} {
		if _, err := m.Backup(st, []string{bad}); err == nil {
			t.Errorf("want error for %q", bad)
		}
	}
}
