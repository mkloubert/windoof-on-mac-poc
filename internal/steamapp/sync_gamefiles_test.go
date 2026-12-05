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

package steamapp_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/gamefiles"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	ra2ID   = 2229850
	ra2Name = "Command & Conquer™ Red Alert™ 2 and Yuri's Revenge™"
	ra2Dir  = "Red Alert 2 Ä"

	steamDDraw   = "steam ddraw"
	windoofDDraw = "windoof ddraw"
)

// addGameFilesComponent adds the component name@1 with ddraw.dll and
// ddraw.ini as game files to the index. With missing set, the server
// answers 404 for its archive.
func (f *fixture) addGameFilesComponent(name string, missing bool) {
	f.t.Helper()
	data := tarGz(f.t, map[string]string{"cnc/ddraw.dll": windoofDDraw, "cnc/ddraw.ini": "[ddraw]\n"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if missing {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	f.t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	f.idx.Components = append(f.idx.Components, index.ComponentManifest{
		Name: name, Version: "1", URL: srv.URL + "/" + name + ".tar.gz", SHA256: hex.EncodeToString(sum[:]),
		Root: "cnc", Source: "url",
		GameFiles: []index.FileMap{{From: "ddraw.dll", To: "ddraw.dll"}, {From: "ddraw.ini", To: "ddraw.ini"}},
	})
}

// gameFix is a fix for appid. With comp set, it places the game files of
// comp@1.
func gameFix(id string, appid, rev int, comp string) string {
	s := fmt.Sprintf(`id = %q
revision = %d
[match]
steam_appid = %d
[[registry]]
key = 'HKEY_CURRENT_USER\Software\Test\%s'
name = "Rev"
type = "REG_DWORD"
value = "%d"
`, id, rev, appid, id, rev)
	if comp != "" {
		s += fmt.Sprintf("[game_files]\ncomponents = [{ name = %q, version = \"1\" }]\n", comp)
	}
	return s
}

// addGame adds an installed game without an exe and with Steam's own
// ddraw.dll in its folder. It returns the game folder.
func (f *fixture) addGame(appid int, name, dir string) string {
	f.t.Helper()
	lib := f.s.SteamDir()
	addApp(f.t, lib, appid, name, dir, 4, "")
	game := filepath.Join(lib, "steamapps", "common", dir)
	mustWrite(f.t, filepath.Join(game, "ddraw.dll"), []byte(steamDDraw))
	return game
}

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) poll() []steamapp.GameStatus {
	f.t.Helper()
	got, err := f.s.Poll(context.Background())
	if err != nil {
		f.t.Fatalf("poll: %v", err)
	}
	return got
}

func TestSyncPlacesGameFiles(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("cncddraw", false)
	game := f.addGame(ra2ID, ra2Name, ra2Dir)
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "cncddraw"))
	f.out.Reset()

	f.sync()
	if got := readString(t, filepath.Join(game, "ddraw.dll")); got != windoofDDraw {
		t.Errorf("ddraw.dll %q", got)
	}
	if got := readString(t, filepath.Join(game, "ddraw.ini")); got != "[ddraw]\n" {
		t.Errorf("ddraw.ini %q", got)
	}
	dir := gamefiles.Dir(f.s.D.Layout.Prefix("steam"), ra2ID)
	if got := readString(t, filepath.Join(dir, "orig", "ddraw.dll")); got != steamDDraw {
		t.Errorf("backup %q", got)
	}
	if !strings.Contains(f.out.String(), ui.MsgSteamGameFilesPlaced(ra2ID, ra2Name, 2)) {
		t.Errorf("no placed line in %q", f.out.String())
	}

	// Nothing changed: the watcher prints nothing.
	f.out.Reset()
	f.poll()
	if s := f.out.String(); s != "" {
		t.Errorf("poll output %q", s)
	}
}

func TestPollRestoresAfterVerify(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("cncddraw", false)
	game := f.addGame(ra2ID, ra2Name, ra2Dir)
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "cncddraw"))
	f.sync()

	// Steam "verify" puts its original back.
	mustWrite(t, filepath.Join(game, "ddraw.dll"), []byte(steamDDraw))
	f.out.Reset()
	f.poll()
	if got := readString(t, filepath.Join(game, "ddraw.dll")); got != windoofDDraw {
		t.Errorf("ddraw.dll %q", got)
	}
	if !strings.Contains(f.out.String(), ui.MsgSteamGameFilesPlaced(ra2ID, ra2Name, 1)) {
		t.Errorf("no placed line in %q", f.out.String())
	}
}

func TestSyncHeldRevisionAfterRollbackRestoresOriginal(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("cncddraw", false)
	game := f.addGame(ra2ID, ra2Name, ra2Dir)
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, ""))
	f.sync()
	if got := readString(t, filepath.Join(game, "ddraw.dll")); got != steamDDraw {
		t.Fatalf("rev 1 changed ddraw.dll: %q", got)
	}

	f.writeFix("ra2", gameFix("ra2", ra2ID, 2, "cncddraw"))
	f.sync()
	if got := readString(t, filepath.Join(game, "ddraw.dll")); got != windoofDDraw {
		t.Fatalf("rev 2 ddraw.dll %q", got)
	}

	if err := f.s.D.Prefixes.Rollback("steam"); err != nil {
		t.Fatal(err)
	}
	f.out.Reset()
	got := f.sync()
	if s := readString(t, filepath.Join(game, "ddraw.dll")); s != steamDDraw {
		t.Errorf("after rollback ddraw.dll %q", s)
	}
	if _, err := os.Stat(filepath.Join(game, "ddraw.ini")); !os.IsNotExist(err) {
		t.Errorf("ddraw.ini still there: %v", err)
	}
	if !strings.Contains(f.out.String(), ui.MsgSteamGameFilesRestored(ra2ID, ra2Name, 2)) {
		t.Errorf("no restored line in %q", f.out.String())
	}
	if len(got) != 1 || got[0].Held != 2 || got[0].GameFilesNote != "" {
		t.Errorf("statuses %+v", got)
	}
}

func TestSyncGameFilesComponentMissingOtherGamesContinue(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("broken", true)
	f.addGameFilesComponent("cncddraw", false)
	gameA := f.addGame(ra2ID, ra2Name, ra2Dir)
	gameB := f.addGame(400, "Portal", "Portal")
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "broken"))
	f.writeFix("portal", gameFix("portal", 400, 1, "cncddraw"))
	f.out.Reset()

	f.sync()
	if got := readString(t, filepath.Join(gameA, "ddraw.dll")); got != steamDDraw {
		t.Errorf("game A ddraw.dll %q", got)
	}
	if _, err := os.Stat(filepath.Join(gameA, "ddraw.ini")); !os.IsNotExist(err) {
		t.Errorf("game A ddraw.ini: %v", err)
	}
	if _, err := os.Stat(gamefiles.Dir(f.s.D.Layout.Prefix("steam"), ra2ID)); !os.IsNotExist(err) {
		t.Errorf("game A ledger: %v", err)
	}
	if got := readString(t, filepath.Join(gameB, "ddraw.dll")); got != windoofDDraw {
		t.Errorf("game B ddraw.dll %q", got)
	}
	if n := f.regsWith(`Software\Test\portal`); n != 1 {
		t.Errorf("game B fix imports: %d", n)
	}
	logs, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Logs("steam"), "*.log"))
	var all string
	for _, l := range logs {
		all += readString(t, l)
	}
	if !strings.Contains(all, ra2Name) || !strings.Contains(all, "broken") {
		t.Errorf("no error for game A in the log:\n%s", all)
	}

	// The watcher does not try the download again and writes no new log.
	f.poll()
	if again, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Logs("steam"), "*.log")); len(again) != len(logs) {
		t.Errorf("poll wrote a log: %d -> %d", len(logs), len(again))
	}
}

func TestListShowsUserChangedNote(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("cncddraw", false)
	game := f.addGame(ra2ID, ra2Name, ra2Dir)
	f.addGame(400, "Portal", "Portal")
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "cncddraw"))
	f.sync()

	// The user changes the file; sync leaves it alone and marks it.
	mustWrite(t, filepath.Join(game, "ddraw.dll"), []byte("user ddraw"))
	f.sync()
	if got := readString(t, filepath.Join(game, "ddraw.dll")); got != "user ddraw" {
		t.Fatalf("user file changed: %q", got)
	}

	// Portal has a record, but sync has not placed its files yet.
	st := f.state()
	st.SteamGameComponents[400] = []string{"cncddraw@1"}
	if err := f.s.D.Prefixes.Save(st); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	notes := map[int]string{}
	for _, g := range got {
		notes[g.App.AppID] = g.GameFilesNote
	}
	if notes[ra2ID] != ui.NoteSteamGameFilesUserChanged {
		t.Errorf("ra2 note %q", notes[ra2ID])
	}
	if notes[400] != ui.NoteSteamGameFilesPending {
		t.Errorf("portal note %q", notes[400])
	}
	// List writes nothing.
	if _, err := os.Stat(gamefiles.Dir(f.s.D.Layout.Prefix("steam"), 400)); !os.IsNotExist(err) {
		t.Errorf("list made a ledger: %v", err)
	}
}

// setFlags rewrites the StateFlags of the app manifest of appid.
func (f *fixture) setFlags(appid int, name, dir string, flags int) {
	f.t.Helper()
	addApp(f.t, f.s.SteamDir(), appid, name, dir, flags, "")
}

// While Steam updates or verifies a game (StateFlags is not exactly 4),
// sync leaves its game files and its ledger alone.
func TestSyncSkipsGameFilesWhileSteamUpdates(t *testing.T) {
	for _, flags := range []int{6, 1030} {
		t.Run(fmt.Sprint(flags), func(t *testing.T) {
			f := newFixture(t)
			f.setup()
			f.addGameFilesComponent("cncddraw", false)
			game := f.addGame(ra2ID, ra2Name, ra2Dir)
			f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "cncddraw"))
			dir := gamefiles.Dir(f.s.D.Layout.Prefix("steam"), ra2ID)

			// First pass during an update: nothing is placed.
			f.setFlags(ra2ID, ra2Name, ra2Dir, flags)
			f.sync()
			if got := readString(t, filepath.Join(game, "ddraw.dll")); got != steamDDraw {
				t.Fatalf("placed during update: %q", got)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("ledger made during update: %v", err)
			}

			// Fully installed: placed.
			f.setFlags(ra2ID, ra2Name, ra2Dir, 4)
			f.sync()
			if got := readString(t, filepath.Join(game, "ddraw.dll")); got != windoofDDraw {
				t.Fatalf("not placed: %q", got)
			}
			ledger := readString(t, filepath.Join(dir, "ledger.json"))

			// Steam updates again and puts its file back: no restore,
			// ledger unchanged.
			f.setFlags(ra2ID, ra2Name, ra2Dir, flags)
			mustWrite(t, filepath.Join(game, "ddraw.dll"), []byte(steamDDraw))
			f.sync()
			f.poll()
			if got := readString(t, filepath.Join(game, "ddraw.dll")); got != steamDDraw {
				t.Errorf("touched during update: %q", got)
			}
			if got := readString(t, filepath.Join(dir, "ledger.json")); got != ledger {
				t.Errorf("ledger changed:\n%s\n%s", ledger, got)
			}

			// Done: windoof's file goes back in.
			f.setFlags(ra2ID, ra2Name, ra2Dir, 4)
			f.sync()
			if got := readString(t, filepath.Join(game, "ddraw.dll")); got != windoofDDraw {
				t.Errorf("not placed after update: %q", got)
			}
		})
	}
}

// A manifest whose installdir is not one safe folder name is skipped with
// an error in the log.
func TestSyncGameFilesUnsafeInstallDir(t *testing.T) {
	f := newFixture(t)
	f.setup()
	f.addGameFilesComponent("cncddraw", false)
	lib := f.s.SteamDir()
	addApp(t, lib, ra2ID, ra2Name, "..", 4, "")
	f.writeFix("ra2", gameFix("ra2", ra2ID, 1, "cncddraw"))
	f.sync()
	if _, err := os.Stat(filepath.Join(lib, "steamapps", "ddraw.dll")); !os.IsNotExist(err) {
		t.Errorf("placed outside common: %v", err)
	}
	if _, err := os.Stat(gamefiles.Dir(f.s.D.Layout.Prefix("steam"), ra2ID)); !os.IsNotExist(err) {
		t.Errorf("ledger made: %v", err)
	}
	logs, _ := filepath.Glob(filepath.Join(f.s.D.Layout.Logs("steam"), "*.log"))
	var all string
	for _, l := range logs {
		all += readString(t, l)
	}
	if !strings.Contains(all, ui.ErrSteamInstallDir("..").Error()) {
		t.Errorf("no error in the log:\n%s", all)
	}
}
