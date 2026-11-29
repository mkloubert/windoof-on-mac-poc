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
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	backupDir      = ".windoof-backup"
	backupManifest = "backup.json"
	backupStamp    = "20060102-150405"
)

// backupFiles are always part of a backup, relative to the prefix.
var backupFiles = []string{stateFile, "system.reg", "user.reg", "userdef.reg"}

// backupEntry says whether a file was there when the backup was taken.
type backupEntry struct {
	Path    string `json:"path"` // relative to the prefix, with slashes
	Existed bool   `json:"existed"`
}

type backupList struct {
	Files []backupEntry `json:"files"`
}

func cleanRel(p string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(p))
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(clean, "/") || clean == "." ||
		clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean+"/", backupDir+"/") {
		return "", ui.ErrBackupPath(p)
	}
	return clean, nil
}

// Backup copies prefix.json, the registry files and every file in extra
// (paths relative to the prefix) into a new folder below
// <prefix>/.windoof-backup and returns the folder. Files that do not exist
// are noted in backup.json, so Rollback can delete them again. The caller
// holds the prefix lock.
func (m Manager) Backup(st State, extra []string) (string, error) {
	prefixDir := m.Layout.Prefix(st.Name)
	var rels []string
	for _, p := range append(slices.Clone(backupFiles), extra...) {
		rel, err := cleanRel(p)
		if err != nil {
			return "", err
		}
		if !slices.Contains(rels, rel) {
			rels = append(rels, rel)
		}
	}
	root := filepath.Join(prefixDir, backupDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	stamp := m.now().Format(backupStamp)
	dir := filepath.Join(root, stamp)
	for n := 2; ; n++ {
		err := os.Mkdir(dir, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		dir = filepath.Join(root, stamp+"-"+strconv.Itoa(n))
	}
	var list backupList
	for _, rel := range rels {
		src := filepath.Join(prefixDir, filepath.FromSlash(rel))
		fi, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) {
			list.Files = append(list.Files, backupEntry{Path: rel})
			continue
		}
		if err != nil {
			return "", err
		}
		if !fi.Mode().IsRegular() {
			return "", ui.ErrBackupPath(rel)
		}
		if err := copyBackupFile(src, filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			return "", err
		}
		list.Files = append(list.Files, backupEntry{Path: rel, Existed: true})
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return "", err
	}
	// The manifest is written last: a folder without it is not a usable backup.
	if err := os.WriteFile(filepath.Join(dir, backupManifest), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	return dir, nil
}

// copyBackupFile copies src to dst through a temporary file, so dst is never
// half written.
func copyBackupFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".windoof-copy-*")
	if err != nil {
		return err
	}
	_, cerr := io.Copy(tmp, in)
	if err := errors.Join(cerr, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// backupOrder compares backup folder names: by time stamp, then by the
// number after the dash (the base name counts as 1).
func backupOrder(a, b string) int {
	split := func(s string) (string, int) {
		stamp, n, ok := strings.Cut(s, "-")
		if !ok {
			return s, 1
		}
		rest, num, ok := strings.Cut(n, "-")
		if !ok {
			return s, 1
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			return s, 1
		}
		return stamp + "-" + rest, v
	}
	sa, na := split(a)
	sb, nb := split(b)
	if c := strings.Compare(sa, sb); c != 0 {
		return c
	}
	return na - nb
}

// Rollback restores the newest backup completely and deletes it. Files that
// were absent when the backup was taken are deleted. If there is no backup,
// it returns ui.ErrNoBackup. The caller holds the prefix lock.
//
// In the Steam prefix, a fix revision that the rollback undoes is recorded
// in State.SteamHeld, so sync applies only a newer revision of it.
func (m Manager) Rollback(name string) error {
	if err := ValidName(name); err != nil {
		return err
	}
	prefixDir := m.Layout.Prefix(name)
	root := filepath.Join(prefixDir, backupDir)
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, e.Name(), backupManifest)); err == nil {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ui.ErrNoBackup
	}
	slices.SortFunc(names, backupOrder)
	// The state before the rollback: in the Steam prefix, the fixes it undoes
	// are held back, so the next sync does not apply them again.
	before, beforeErr := m.Load(name)
	dir := filepath.Join(root, names[len(names)-1])
	data, err := os.ReadFile(filepath.Join(dir, backupManifest))
	if err != nil {
		return err
	}
	var list backupList
	if err := json.Unmarshal(data, &list); err != nil {
		return ui.ErrBackupBroken(dir, err)
	}
	// Check everything first, so a damaged backup changes nothing.
	for _, f := range list.Files {
		rel, err := cleanRel(f.Path)
		if err != nil {
			return ui.ErrBackupBroken(dir, err)
		}
		if f.Existed {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
				return ui.ErrBackupBroken(dir, err)
			}
		}
	}
	for _, f := range list.Files {
		dst := filepath.Join(prefixDir, filepath.FromSlash(f.Path))
		if !f.Existed {
			if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return ui.ErrBackupRemove(f.Path, err)
			}
			continue
		}
		if err := copyBackupFile(filepath.Join(dir, filepath.FromSlash(f.Path)), dst); err != nil {
			return err
		}
	}
	if beforeErr == nil && before.Kind == KindSteam {
		if restored, err := m.Load(name); err == nil && restored.holdUndone(before) {
			if err := m.Save(restored); err != nil {
				return err
			}
		}
	}
	return os.RemoveAll(dir)
}
