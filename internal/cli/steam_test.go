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

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/macapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func TestSteamCommandsRegistered(t *testing.T) {
	root := NewRoot("test")
	cmd, _, err := root.Find([]string{"steam"})
	if err != nil || cmd.Name() != "steam" {
		t.Fatalf("steam: %v, %v", cmd, err)
	}
	var names []string
	for _, c := range cmd.Commands() {
		names = append(names, c.Name())
	}
	for _, want := range []string{"setup", "open", "list", "run", "sync", "stop"} {
		if !slices.Contains(names, want) {
			t.Errorf("no command steam %s in %v", want, names)
		}
	}
}

func TestRmSteamWarns(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "other")
	if err := os.MkdirAll(f.d.Layout.Prefix("steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Prefixes.Save(prefix.State{Name: "steam", Kind: prefix.KindSteam, RuntimeID: f.d.Global.DefaultRuntime, WoW64New: true}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	done, err := removePrefix(context.Background(), f.d, "steam", false, strings.NewReader("n\n"), &out)
	if err != nil || done || !f.d.Prefixes.Exists("steam") {
		t.Fatalf("declined: done %v err %v", done, err)
	}
	if !strings.Contains(out.String(), ui.MsgRemoveSteamWarning("steam")) {
		t.Errorf("no Steam warning in %q", out.String())
	}
	out.Reset()
	if _, err := removePrefix(context.Background(), f.d, "other", false, strings.NewReader("n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), ui.MsgRemoveSteamWarning("other")) || !strings.Contains(out.String(), ui.PromptConfirmRemove("other")) {
		t.Errorf("other prefix: %q", out.String())
	}
	// -y still works for the Steam prefix.
	done, err = removePrefix(context.Background(), f.d, "steam", true, strings.NewReader(""), &out)
	if err != nil || !done || f.d.Prefixes.Exists("steam") {
		t.Errorf("yes: done %v err %v", done, err)
	}
}

func TestWriteSteamList(t *testing.T) {
	games := []steamapp.GameStatus{
		{App: steam.App{AppID: 32360, Name: "The Secret of Monkey Island™ Special Edition"}, FixID: "monkey-island-se", FixRev: 2, Applied: 2},
		{App: steam.App{AppID: 400, Name: "Portal"}, NeedsRun: true, FixID: "portal", FixRev: 3, Applied: 1, Held: 3},
		{App: steam.App{AppID: 500, Name: "Shooter"}, Anticheat: "eac"},
		{App: steam.App{AppID: 600, Name: "Metal"}, FixID: "metal", FixRev: 1, D3DMetal: true},
		{App: steam.App{AppID: 700, Name: "Red Alert"}, FixID: "ra2", FixRev: 1, Applied: 1, Anticheat: "eac", GameFilesNote: ui.NoteSteamGameFilesUserChanged},
	}
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	changes := []prefix.SteamChange{{AppID: 400, FixID: "portal", From: 1, To: 2, At: at}}
	var out bytes.Buffer
	if err := writeSteamList(&out, games, changes); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	lines := strings.Split(s, "\n")
	if !strings.HasPrefix(lines[0], "APPID") || !strings.Contains(lines[0], "START") || !strings.Contains(lines[0], "NOTE") {
		t.Errorf("header %q", lines[0])
	}
	for _, want := range []string{
		"32360", "The Secret of Monkey Island™ Special Edition", ui.MsgSteamListFix("monkey-island-se", 2, 2),
		ui.MsgSteamListFix("portal", 1, 3), ui.MsgSteamNoteHeld(3), ui.MsgSteamListFix("metal", 0, 1), ui.MsgSteamNoteD3DMetal,
		ui.MsgSteamStartSteam, ui.MsgSteamStartRun, ui.MsgSteamNoteAnticheat("eac"),
		ui.MsgSteamChangesHeader, ui.MsgSteamChange(at, 400, "portal", 1, 2),
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "400") && !strings.Contains(l, ui.MsgSteamStartRun) {
			t.Errorf("portal line %q", l)
		}
		if strings.HasPrefix(l, "700") && !strings.Contains(l, ui.MsgSteamNoteAnticheat("eac")+"; "+ui.NoteSteamGameFilesUserChanged) {
			t.Errorf("red alert line %q", l)
		}
		if strings.HasPrefix(l, "32360") && strings.Contains(l, ui.MsgSteamStartRun) {
			t.Errorf("monkey line %q", l)
		}
	}

	out.Reset()
	if err := writeSteamList(&out, nil, nil); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != ui.MsgSteamListEmpty {
		t.Errorf("empty: %q", out.String())
	}
}

func TestSteamRunPassesExitCode(t *testing.T) {
	if err := steamExit(3, nil); err != (ExitError{Code: 3}) {
		t.Errorf("err %v", err)
	}
	if err := steamExit(0, nil); err != nil {
		t.Errorf("err %v", err)
	}
}

func addSteamPrefix(t *testing.T, f *cliFixture) {
	t.Helper()
	if err := os.MkdirAll(f.d.Layout.Prefix("steam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Prefixes.Save(prefix.State{Name: "steam", Kind: prefix.KindSteam, RuntimeID: f.d.Global.DefaultRuntime, WoW64New: true}); err != nil {
		t.Fatal(err)
	}
}

func TestRmSteamRemovesOwnApp(t *testing.T) {
	f := newCLIFixture(t)
	addSteamPrefix(t, f)
	dir, err := steamAppDir()
	if err != nil {
		t.Fatal(err)
	}
	app, err := macapp.Write(dir, steamAppName, "/w", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if done, err := removePrefix(context.Background(), f.d, "steam", true, strings.NewReader(""), &out); err != nil || !done {
		t.Fatalf("done %v err %v", done, err)
	}
	if _, err := os.Lstat(app); !os.IsNotExist(err) {
		t.Errorf("app still there: %v", err)
	}
	if !strings.Contains(out.String(), ui.MsgSteamAppRemoved(app)) {
		t.Errorf("out %q", out.String())
	}
}

func TestRmSteamKeepsForeignApp(t *testing.T) {
	f := newCLIFixture(t)
	addSteamPrefix(t, f)
	dir, err := steamAppDir()
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, steamAppName+".app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if done, err := removePrefix(context.Background(), f.d, "steam", true, strings.NewReader(""), &out); err != nil || !done {
		t.Fatalf("done %v err %v", done, err)
	}
	if _, err := os.Stat(app); err != nil {
		t.Errorf("foreign app removed: %v", err)
	}
	if !strings.Contains(out.String(), ui.MsgSteamAppForeignKept(app)) {
		t.Errorf("out %q", out.String())
	}
	// Another prefix never touches the app.
	f.addPrefix(t, "other")
	out.Reset()
	if _, err := removePrefix(context.Background(), f.d, "other", true, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("other prefix: %q", out.String())
	}
}

func TestSteamAppEnv(t *testing.T) {
	t.Setenv("WINDOOF_HOME", "")
	if env := steamAppEnv(); env != nil {
		t.Errorf("env %v", env)
	}
	home := filepath.Join(t.TempDir(), "my data ä")
	t.Setenv("WINDOOF_HOME", home)
	if env := steamAppEnv(); env["WINDOOF_HOME"] != home || len(env) != 1 {
		t.Errorf("env %v", env)
	}
}

func TestSteamStopNeedsNoIndex(t *testing.T) {
	f := newCLIFixture(t)
	addSteamPrefix(t, f)
	exe := steamExePath(f.d)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	noIndex(t, f.d.Layout.Root)
	_, errOut, err := runRoot(t, "steam", "stop")
	if err != nil || !strings.Contains(errOut, ui.MsgSteamNotRunning()) {
		t.Errorf("stop: stderr %q, err %v", errOut, err)
	}
	// It also stops a running Steam with the installed runtime only.
	running, err := f.d.Prefixes.MarkRunning("steam")
	if err != nil {
		t.Fatal(err)
	}
	defer running()
	_, errOut, err = runRoot(t, "steam", "stop")
	if err != nil || !strings.Contains(errOut, ui.MsgSteamStopping()) {
		t.Errorf("stop running: stderr %q, err %v", errOut, err)
	}
}
