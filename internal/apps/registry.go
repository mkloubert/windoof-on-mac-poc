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

// Package apps keeps the app register: installed programs by name.
package apps

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// App is one entry of the register.
type App struct {
	Name    string `json:"name"`
	Prefix  string `json:"prefix"`
	WinPath string `json:"win_path"` // for example C:\Games\W3\w3.exe
}

// Registry stores the apps in one JSON file. Writes are atomic, and a lock
// file next to it keeps parallel changes from losing each other.
type Registry struct{ Path string }

// lock serializes changes. It has its own lock file, so that it never waits
// for the lock of the shared data.
func (r Registry) lock() (func(), error) { return paths.LockFile(r.Path + ".lock") }

func (r Registry) load() ([]App, error) {
	data, err := os.ReadFile(r.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []App
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, ui.ErrAppsFile(r.Path, err)
	}
	return list, nil
}

func (r Registry) save(list []App) error {
	slices.SortFunc(list, func(a, b App) int { return strings.Compare(a.Name, b.Name) })
	if list == nil {
		list = []App{}
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(r.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".apps-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), r.Path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Get returns the app with the given name.
func (r Registry) Get(name string) (App, bool, error) {
	list, err := r.load()
	if err != nil {
		return App{}, false, err
	}
	for _, a := range list {
		if a.Name == name {
			return a, true, nil
		}
	}
	return App{}, false, nil
}

// Put adds the app or replaces the entry with the same name.
func (r Registry) Put(a App) error {
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.load()
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(x App) bool { return x.Name == a.Name })
	return r.save(append(list, a))
}

// Remove deletes the app with the given name. An unknown name is no error.
func (r Registry) Remove(name string) error {
	return r.removeIf(func(a App) bool { return a.Name == name })
}

// RemoveByPrefix deletes all apps that live in the given prefix.
func (r Registry) RemoveByPrefix(prefix string) error {
	return r.removeIf(func(a App) bool { return a.Prefix == prefix })
}

func (r Registry) removeIf(del func(App) bool) error {
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	list, err := r.load()
	if err != nil {
		return err
	}
	n := len(list)
	list = slices.DeleteFunc(list, del)
	if len(list) == n {
		return nil
	}
	return r.save(list)
}

// List returns all apps sorted by name.
func (r Registry) List() ([]App, error) {
	list, err := r.load()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b App) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}
