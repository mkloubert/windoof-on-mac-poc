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

// Package gamefiles places verified files into a Steam game folder. It
// backs up the files of the game it replaces and puts them back when the
// files are no longer wanted. It only knows the file system; callers pass
// the game folder, the build ID and the wanted files.
package gamefiles

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

const (
	// rootName is the folder inside a prefix that holds one folder per AppID.
	rootName   = ".windoof-gamefiles"
	ledgerFile = "ledger.json"
	origDir    = "orig"
)

// Want is one file that should be in the game folder.
type Want struct {
	To        string // relative to the game folder, "/" separated
	Src       string // absolute path of windoof's file (component install dir)
	Component string // "name@version"
}

// Entry records one file that windoof placed.
type Entry struct {
	Component      string `json:"component"`
	SHA256         string `json:"sha256"`
	OriginalSHA256 string `json:"original_sha256"`
	// PrevSHA256 is windoof's file of the last version while a new version
	// is being placed. It is cleared once the new file is in place. A run
	// that stops in between still knows the old bytes as windoof's own.
	PrevSHA256  string `json:"prev_sha256,omitempty"`
	UserChanged bool   `json:"user_changed,omitempty"`
}

// mine reports whether sha is a file that windoof placed for this entry.
func (e Entry) mine(sha string) bool {
	return sha != "" && (sha == e.SHA256 || sha == e.PrevSHA256)
}

// Ledger records what windoof placed in one game folder.
type Ledger struct {
	Library string           `json:"library"`
	BuildID string           `json:"build_id"`
	Files   map[string]Entry `json:"files"` // key: Want.To
}

// Result lists what one Reconcile call did, by Want.To.
type Result struct{ Placed, Restored, Removed, UserChanged []string }

// Dir is the ledger and backup folder of an AppID:
// <prefix>/.windoof-gamefiles/<appid>.
func Dir(prefixDir string, appid int) string {
	return filepath.Join(prefixDir, rootName, strconv.Itoa(appid))
}

// LoadLedger reads <dir>/ledger.json. A missing file gives an empty ledger.
func LoadLedger(dir string) (Ledger, error) {
	l := Ledger{Files: map[string]Entry{}}
	data, err := os.ReadFile(filepath.Join(dir, ledgerFile))
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(data, &l); err != nil {
		return Ledger{Files: map[string]Entry{}}, err
	}
	if l.Files == nil {
		l.Files = map[string]Entry{}
	}
	return l, nil
}

// saveLedger writes <dir>/ledger.json atomically.
func saveLedger(dir string, l Ledger) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, ledgerFile), data)
}
