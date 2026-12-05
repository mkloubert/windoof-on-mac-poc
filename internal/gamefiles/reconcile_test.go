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

package gamefiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func sha(content string) string {
	s := sha256.Sum256([]byte(content))
	return hex.EncodeToString(s[:])
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// setup is a game folder with ddraw.dll="steam", windoof's files and a
// ledger dir inside a prefix.
type setup struct {
	game, prefix, dir string
	want              []Want
}

func newSetup(t *testing.T, gameRel string) setup {
	t.Helper()
	base := t.TempDir()
	s := setup{
		game:   filepath.Join(base, "library", "steamapps", "common", filepath.FromSlash(gameRel)),
		prefix: filepath.Join(base, "prefix"),
	}
	s.dir = Dir(s.prefix, 2229850)
	comp := filepath.Join(base, "components", "cnc-ddraw-ra2", "1")
	write(t, filepath.Join(s.game, "ddraw.dll"), "steam")
	write(t, filepath.Join(comp, "ddraw.dll"), "fork")
	write(t, filepath.Join(comp, "ddraw.ini"), "ini")
	s.want = []Want{
		{To: "ddraw.dll", Src: filepath.Join(comp, "ddraw.dll"), Component: "a@1"},
		{To: "ddraw.ini", Src: filepath.Join(comp, "ddraw.ini"), Component: "a@1"},
	}
	return s
}

func (s setup) reconcile(t *testing.T, buildID string, want []Want) Result {
	t.Helper()
	r, err := Reconcile(s.game, "/lib", buildID, s.dir, want)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	return r
}

func (s setup) ledger(t *testing.T) Ledger {
	t.Helper()
	l, err := LoadLedger(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestReconcileFirstPlacementBacksUpOriginal(t *testing.T) {
	s := newSetup(t, "Game")
	r := s.reconcile(t, "1", s.want)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.ini")); got != "ini" {
		t.Errorf("ddraw.ini = %q", got)
	}
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
		t.Errorf("backup = %q", got)
	}
	if exists(filepath.Join(s.dir, "orig", "ddraw.ini")) {
		t.Error("ddraw.ini has a backup but had no original")
	}
	l := s.ledger(t)
	if l.Files["ddraw.dll"].OriginalSHA256 != sha("steam") || l.Files["ddraw.dll"].SHA256 != sha("fork") {
		t.Errorf("dll entry = %+v", l.Files["ddraw.dll"])
	}
	if l.Files["ddraw.ini"].OriginalSHA256 != "" || l.Files["ddraw.ini"].Component != "a@1" {
		t.Errorf("ini entry = %+v", l.Files["ddraw.ini"])
	}
	if l.BuildID != "1" || l.Library != "/lib" {
		t.Errorf("ledger = %+v", l)
	}
	if !reflect.DeepEqual(r.Placed, []string{"ddraw.dll", "ddraw.ini"}) {
		t.Errorf("Placed = %v", r.Placed)
	}
}

func TestReconcileNoChangeWhenInPlace(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	r := s.reconcile(t, "1", s.want)
	if !reflect.DeepEqual(r, Result{}) {
		t.Errorf("Result = %+v", r)
	}
	if read(t, filepath.Join(s.game, "ddraw.dll")) != "fork" || read(t, filepath.Join(s.game, "ddraw.ini")) != "ini" {
		t.Error("files changed")
	}
}

func TestReconcileVerifyKeepsBackup(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	write(t, filepath.Join(s.game, "ddraw.dll"), "steam")
	r := s.reconcile(t, "1", s.want)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
		t.Errorf("backup = %q", got)
	}
	if !reflect.DeepEqual(r.Placed, []string{"ddraw.dll"}) {
		t.Errorf("Placed = %v", r.Placed)
	}
}

func TestReconcileGameUpdateTakesNewOriginal(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	write(t, filepath.Join(s.game, "ddraw.dll"), "steam2")
	s.reconcile(t, "2", s.want)
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam2" {
		t.Errorf("backup = %q", got)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
	l := s.ledger(t)
	if l.BuildID != "2" || l.Files["ddraw.dll"].OriginalSHA256 != sha("steam2") {
		t.Errorf("ledger = %+v", l)
	}
}

func TestReconcileUserChangeLeftAlone(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	ini := filepath.Join(s.game, "ddraw.ini")
	write(t, ini, "mine")
	r := s.reconcile(t, "1", s.want)
	if got := read(t, ini); got != "mine" {
		t.Errorf("ddraw.ini = %q", got)
	}
	if !reflect.DeepEqual(r.UserChanged, []string{"ddraw.ini"}) {
		t.Errorf("UserChanged = %v", r.UserChanged)
	}
	if !s.ledger(t).Files["ddraw.ini"].UserChanged {
		t.Error("entry not marked as changed by the user")
	}
	if err := os.Remove(ini); err != nil {
		t.Fatal(err)
	}
	r = s.reconcile(t, "1", s.want)
	if got := read(t, ini); got != "ini" {
		t.Errorf("ddraw.ini = %q", got)
	}
	if s.ledger(t).Files["ddraw.ini"].UserChanged {
		t.Error("UserChanged not cleared")
	}
	if !reflect.DeepEqual(r.Placed, []string{"ddraw.ini"}) {
		t.Errorf("Placed = %v", r.Placed)
	}
}

func TestReconcileUserChangeClearedWhenBack(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	ini := filepath.Join(s.game, "ddraw.ini")
	write(t, ini, "mine")
	s.reconcile(t, "1", s.want)
	write(t, ini, "ini")
	r := s.reconcile(t, "1", s.want)
	if !reflect.DeepEqual(r, Result{}) {
		t.Errorf("Result = %+v", r)
	}
	if s.ledger(t).Files["ddraw.ini"].UserChanged {
		t.Error("UserChanged not cleared")
	}
}

func TestReconcileNotWantedRestoresOriginal(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	r := s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if exists(filepath.Join(s.game, "ddraw.ini")) {
		t.Error("ddraw.ini not removed")
	}
	if l := s.ledger(t); len(l.Files) != 0 {
		t.Errorf("ledger = %+v", l)
	}
	if entries, _ := os.ReadDir(filepath.Join(s.dir, "orig")); len(entries) != 0 {
		t.Errorf("orig not empty: %v", entries)
	}
	if exists(s.dir) {
		t.Error("ledger dir left behind")
	}
	if !reflect.DeepEqual(r.Restored, []string{"ddraw.dll"}) || !reflect.DeepEqual(r.Removed, []string{"ddraw.ini"}) {
		t.Errorf("Result = %+v", r)
	}
}

func TestReconcileNotWantedLeavesChangedFile(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	ini := filepath.Join(s.game, "ddraw.ini")
	write(t, ini, "mine")
	s.reconcile(t, "1", nil)
	if got := read(t, ini); got != "mine" {
		t.Errorf("ddraw.ini = %q", got)
	}
	if _, ok := s.ledger(t).Files["ddraw.ini"]; ok {
		t.Error("ledger entry not dropped")
	}
}

func TestReconcileNewComponentVersion(t *testing.T) {
	s := newSetup(t, "Game")
	base := t.TempDir()
	v1 := filepath.Join(base, "1", "ddraw.dll")
	v2 := filepath.Join(base, "2", "ddraw.dll")
	write(t, v1, "v1")
	write(t, v2, "v2")
	s.reconcile(t, "1", []Want{{To: "ddraw.dll", Src: v1, Component: "a@1"}})
	r := s.reconcile(t, "1", []Want{{To: "ddraw.dll", Src: v2, Component: "a@2"}})
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "v2" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
		t.Errorf("backup = %q", got)
	}
	e := s.ledger(t).Files["ddraw.dll"]
	if e.Component != "a@2" || e.SHA256 != sha("v2") || e.OriginalSHA256 != sha("steam") {
		t.Errorf("entry = %+v", e)
	}
	if len(r.UserChanged) != 0 || !reflect.DeepEqual(r.Placed, []string{"ddraw.dll"}) {
		t.Errorf("Result = %+v", r)
	}
}

func TestReconcilePathWithSpacesAndUnicode(t *testing.T) {
	s := newSetup(t, "Command & Conquer Red Alert II/Übung")
	s.want = append(s.want, Want{To: "Sub Ördner/ddraw.ini", Src: s.want[1].Src, Component: "a@1"})
	s.reconcile(t, "1", s.want)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if got := read(t, filepath.Join(s.game, "Sub Ördner", "ddraw.ini")); got != "ini" {
		t.Errorf("sub ini = %q", got)
	}
	s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if exists(filepath.Join(s.game, "Sub Ördner", "ddraw.ini")) {
		t.Error("sub ini not removed")
	}
	if exists(s.dir) {
		t.Error("ledger dir left behind")
	}
}

// Leftover temp files of a stopped run are removed from the folders of the
// targets and from the ledger and backup folders. Nothing else is touched.
func TestReconcileRemovesLeftoverTemp(t *testing.T) {
	s := newSetup(t, "Game")
	sub := Want{To: "Sub Ördner/a.ini", Src: s.want[1].Src, Component: "a@1"}
	want := append(append([]Want{}, s.want...), sub)
	s.reconcile(t, "1", want)

	stray := []string{
		filepath.Join(s.game, tempPrefix+"1"),
		filepath.Join(s.game, "Sub Ördner", tempPrefix+"2"),
		filepath.Join(s.dir, tempPrefix+"3"),
		filepath.Join(s.dir, "orig", tempPrefix+"4"),
	}
	for _, p := range stray {
		write(t, p, "junk")
	}
	outside := filepath.Join(t.TempDir(), "keep.txt")
	write(t, outside, "keep")
	link := filepath.Join(s.game, tempPrefix+"link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	keep := []string{
		filepath.Join(s.game, "Other", tempPrefix+"5"),
		filepath.Join(s.game, tempPrefix+"dir", "x"),
		filepath.Join(s.game, "readme.txt"),
	}
	for _, p := range keep {
		write(t, p, "keep")
	}

	s.reconcile(t, "1", want)
	for _, p := range stray {
		if exists(p) {
			t.Errorf("temp file left: %s", p)
		}
	}
	for _, p := range keep {
		if !exists(p) {
			t.Errorf("removed: %s", p)
		}
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("symlink removed: %v", err)
	}
	if got := read(t, outside); got != "keep" {
		t.Errorf("symlink target = %q", got)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileRefusesSymlinkTarget(t *testing.T) {
	s := newSetup(t, "Game")
	outside := filepath.Join(t.TempDir(), "real.dll")
	write(t, outside, "real")
	link := filepath.Join(s.game, "ddraw.dll")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, s.want); err == nil {
		t.Fatal("no error for a symlink target")
	}
	if target, err := os.Readlink(link); err != nil || target != outside {
		t.Errorf("symlink changed: %q %v", target, err)
	}
	if got := read(t, outside); got != "real" {
		t.Errorf("symlink target = %q", got)
	}
	if exists(filepath.Join(s.game, "ddraw.ini")) {
		t.Error("ddraw.ini placed despite the error")
	}
	if l := s.ledger(t); len(l.Files) != 0 {
		t.Errorf("ledger changed: %+v", l)
	}
}

func TestReconcileRefusesEscapingParent(t *testing.T) {
	s := newSetup(t, "Game")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.game, "sub")); err != nil {
		t.Fatal(err)
	}
	want := []Want{{To: "sub/ddraw.dll", Src: s.want[0].Src, Component: "a@1"}}
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, want); err == nil {
		t.Fatal("no error for a parent outside the game folder")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("written outside: %v", entries)
	}
	if l := s.ledger(t); len(l.Files) != 0 {
		t.Errorf("ledger changed: %+v", l)
	}
}

func TestReconcileRefusesEscapingMissingParent(t *testing.T) {
	s := newSetup(t, "Game")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.game, "sub")); err != nil {
		t.Fatal(err)
	}
	// ddraw.dll comes first and is fine; the bad path must stop the call
	// before anything changes.
	want := []Want{s.want[0], {To: "sub/new/ddraw.dll", Src: s.want[0].Src, Component: "a@1"}}
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, want); err == nil {
		t.Fatal("no error for a missing parent below a symlink that leads out")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Errorf("written outside: %v", entries)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileSymlinkedGameDirInside(t *testing.T) {
	// A game folder reached through a symlink is fine: the resolved
	// folder is the root.
	s := newSetup(t, "Game")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(s.game, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Reconcile(link, "/lib", "1", s.dir, s.want); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileInterruptedRunRecovers(t *testing.T) {
	// windoof's file was placed and backed up, but the ledger was not saved.
	s := newSetup(t, "Game")
	write(t, filepath.Join(s.dir, "orig", "ddraw.dll"), "steam")
	write(t, filepath.Join(s.game, "ddraw.dll"), "fork")
	s.reconcile(t, "1", s.want)
	if e := s.ledger(t).Files["ddraw.dll"]; e.OriginalSHA256 != sha("steam") {
		t.Errorf("entry = %+v", e)
	}
	s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileRefusesDirectoryTarget(t *testing.T) {
	s := newSetup(t, "Game")
	dll := filepath.Join(s.game, "ddraw.dll")
	if err := os.Remove(dll); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dll, "inside.txt"), "x")
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, s.want); err == nil {
		t.Fatal("no error for a directory target")
	}
	if got := read(t, filepath.Join(dll, "inside.txt")); got != "x" {
		t.Errorf("directory content = %q", got)
	}
	if exists(filepath.Join(s.game, "ddraw.ini")) {
		t.Error("ddraw.ini placed despite the error")
	}
	if exists(s.dir) {
		t.Error("ledger dir created despite the error")
	}
}

func TestReconcileRefusesBadPaths(t *testing.T) {
	s := newSetup(t, "Game")
	for _, to := range []string{"", "/abs.dll", "../up.dll", "a/../b.dll", "./a.dll", "a//b.dll", `a\b.dll`} {
		want := []Want{{To: to, Src: s.want[0].Src, Component: "a@1"}}
		if _, err := Reconcile(s.game, "/lib", "1", s.dir, want); err == nil {
			t.Errorf("no error for %q", to)
		}
	}
	dup := []Want{s.want[0], s.want[0]}
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, dup); err == nil {
		t.Error("no error for a duplicate path")
	}
	// macOS file systems ignore case.
	dupCase := []Want{s.want[0], {To: "DDraw.DLL", Src: s.want[1].Src, Component: "a@1"}}
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, dupCase); err == nil {
		t.Error("no error for a duplicate path that differs only in case")
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileSameAsOriginalIsKept(t *testing.T) {
	// The game ships a file equal to windoof's: dropping the component
	// must not delete the game's own file.
	s := newSetup(t, "Game")
	write(t, filepath.Join(s.game, "ddraw.ini"), "ini")
	s.reconcile(t, "1", s.want)
	s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.ini")); got != "ini" {
		t.Errorf("ddraw.ini = %q", got)
	}
}

func writeLedgerDir(t *testing.T, prefix string, appid int, library string) string {
	t.Helper()
	dir := Dir(prefix, appid)
	if err := saveLedger(dir, Ledger{Library: library, BuildID: "1", Files: map[string]Entry{"x.dll": {Component: "a@1", SHA256: sha("x")}}}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "orig", "x.dll"), "orig")
	return dir
}

func TestCleanupDropsUninstalledReadable(t *testing.T) {
	prefix := t.TempDir()
	gone := writeLedgerDir(t, prefix, 10, "/X")
	kept := writeLedgerDir(t, prefix, 20, "/X")
	var asked []string
	err := Cleanup(prefix, map[int]bool{20: true}, func(lib string) bool {
		asked = append(asked, lib)
		return lib == "/X"
	})
	if err != nil {
		t.Fatal(err)
	}
	if exists(gone) {
		t.Error("dir of the uninstalled game not removed")
	}
	if !exists(kept) {
		t.Error("dir of the installed game removed")
	}
	if !reflect.DeepEqual(asked, []string{"/X"}) {
		t.Errorf("readable asked for %v", asked)
	}
}

func TestCleanupKeepsUnreadableLibrary(t *testing.T) {
	prefix := t.TempDir()
	dir := writeLedgerDir(t, prefix, 10, "/X")
	if err := Cleanup(prefix, map[int]bool{}, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if !exists(dir) {
		t.Error("dir removed although the library cannot be read")
	}
}

func TestCleanupSkipsOtherNames(t *testing.T) {
	prefix := t.TempDir()
	other := filepath.Join(prefix, rootName, "notes")
	write(t, filepath.Join(other, "a.txt"), "x")
	outside := t.TempDir()
	write(t, filepath.Join(outside, "keep.txt"), "x")
	if err := os.Symlink(outside, filepath.Join(prefix, rootName, "30")); err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(prefix, map[int]bool{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(other, "a.txt")) {
		t.Error("folder with a non-AppID name removed")
	}
	if !exists(filepath.Join(outside, "keep.txt")) {
		t.Error("symlinked folder followed")
	}
}

// The ledger's own library decides: its appmanifest must be gone.
func TestCleanupChecksOwnLibraryManifest(t *testing.T) {
	prefix := t.TempDir()
	lib := t.TempDir()
	write(t, filepath.Join(lib, "steamapps", "appmanifest_10.acf"), "x")
	keep := writeLedgerDir(t, prefix, 10, lib)
	drop := writeLedgerDir(t, prefix, 20, lib)
	readable := func(l string) bool { return l == lib }
	// Neither game is in the scan (for example the library is no longer
	// listed by Steam), but the library can still be read.
	if err := Cleanup(prefix, map[int]bool{}, readable); err != nil {
		t.Fatal(err)
	}
	if !exists(keep) {
		t.Error("dir removed although its library still has the manifest")
	}
	if exists(drop) {
		t.Error("dir of a game whose manifest is gone from its library not removed")
	}
}

// A game moved to another library: the ledger's library is still readable
// and its manifest is gone, so the ledger goes, unless the scan still
// lists the game.
func TestCleanupGameMovedToOtherLibrary(t *testing.T) {
	prefix := t.TempDir()
	oldLib, newLib := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(oldLib, "steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(newLib, "steamapps", "appmanifest_10.acf"), "x")
	dir := writeLedgerDir(t, prefix, 10, oldLib)
	readable := func(string) bool { return true }
	if err := Cleanup(prefix, map[int]bool{10: true}, readable); err != nil {
		t.Fatal(err)
	}
	if !exists(dir) {
		t.Fatal("dir removed although the scan lists the game")
	}
	if err := Cleanup(prefix, map[int]bool{}, readable); err != nil {
		t.Fatal(err)
	}
	if exists(dir) {
		t.Error("dir not removed")
	}
}

func TestCleanupMissingRoot(t *testing.T) {
	if err := Cleanup(t.TempDir(), nil, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
}

func TestLoadLedgerMissing(t *testing.T) {
	l, err := LoadLedger(filepath.Join(t.TempDir(), "none"))
	if err != nil || len(l.Files) != 0 || l.Files == nil {
		t.Fatalf("LoadLedger = %+v, %v", l, err)
	}
}

// failSaveAt stops a Reconcile call at its n-th stop point. Every ledger
// save has two: just before it (odd n) and just after it (even n).
func failSaveAt(t *testing.T, n int) {
	t.Helper()
	calls := 0
	saveHook = func(bool) error {
		calls++
		if calls == n {
			return errors.New("save failed")
		}
		return nil
	}
	t.Cleanup(func() { saveHook = nil })
}

func TestReconcileSaveFailureThenNotWanted(t *testing.T) {
	// A failed ledger save at any point of the first placement must leave
	// a state from which dropping the files gives the original back and
	// leaves no file of windoof behind.
	for n := 1; n <= 6; n++ {
		s := newSetup(t, "Game")
		failSaveAt(t, n)
		_, err := Reconcile(s.game, "/lib", "1", s.dir, s.want)
		saveHook = nil
		if err == nil {
			t.Fatalf("save %d: no error", n)
		}
		s.reconcile(t, "1", nil)
		dll := filepath.Join(s.game, "ddraw.dll")
		if got := read(t, dll); got != "steam" {
			if b, err := os.ReadFile(filepath.Join(s.dir, "orig", "ddraw.dll")); err != nil || string(b) != "steam" {
				t.Errorf("save %d: ddraw.dll = %q and the original is lost", n, got)
			}
		}
		if exists(filepath.Join(s.game, "ddraw.ini")) {
			t.Errorf("save %d: ddraw.ini left behind", n)
		}
	}
}

func TestReconcileSaveFailureThenWantedThenNotWanted(t *testing.T) {
	// After a failed save the next pass completes the placement, and the
	// file without an original (ddraw.ini) can still be removed later.
	for n := 1; n <= 6; n++ {
		s := newSetup(t, "Game")
		failSaveAt(t, n)
		_, err := Reconcile(s.game, "/lib", "1", s.dir, s.want)
		saveHook = nil
		if err == nil {
			t.Fatalf("save %d: no error", n)
		}
		s.reconcile(t, "1", s.want)
		if read(t, filepath.Join(s.game, "ddraw.dll")) != "fork" || read(t, filepath.Join(s.game, "ddraw.ini")) != "ini" {
			t.Errorf("save %d: files not placed", n)
		}
		if e := s.ledger(t).Files["ddraw.ini"]; e.OriginalSHA256 != "" {
			t.Errorf("save %d: windoof's ini taken as original: %+v", n, e)
		}
		s.reconcile(t, "1", nil)
		if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
			t.Errorf("save %d: ddraw.dll = %q", n, got)
		}
		if exists(filepath.Join(s.game, "ddraw.ini")) {
			t.Errorf("save %d: ddraw.ini not removed", n)
		}
		if exists(s.dir) {
			t.Errorf("save %d: ledger dir left behind", n)
		}
	}
}

func TestReconcileNeverDeletesLeftoverBackup(t *testing.T) {
	// A backup without a ledger entry (a run that stopped early, written by
	// an older order of steps) must survive an empty ledger.
	s := newSetup(t, "Game")
	write(t, filepath.Join(s.dir, "orig", "ddraw.dll"), "steam")
	write(t, filepath.Join(s.game, "ddraw.dll"), "fork")
	s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
		t.Errorf("backup = %q", got)
	}
	if exists(filepath.Join(s.dir, ledgerFile)) {
		t.Error("empty ledger file left")
	}
}

func TestReconcileMissingFileWithBackupIsAdopted(t *testing.T) {
	// No ledger entry, the game file is missing, but a backup is there:
	// it is kept as the original and comes back when the file is dropped.
	s := newSetup(t, "Game")
	write(t, filepath.Join(s.dir, "orig", "ddraw.dll"), "steam")
	if err := os.Remove(filepath.Join(s.game, "ddraw.dll")); err != nil {
		t.Fatal(err)
	}
	s.reconcile(t, "1", s.want[:1])
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
		t.Errorf("ddraw.dll = %q", got)
	}
	s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
}

func TestReconcileNotWantedMissingFileRestoresOriginal(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	if err := os.Remove(filepath.Join(s.game, "ddraw.dll")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(s.game, "ddraw.ini")); err != nil {
		t.Fatal(err)
	}
	r := s.reconcile(t, "1", nil)
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "steam" {
		t.Errorf("ddraw.dll = %q", got)
	}
	if exists(filepath.Join(s.game, "ddraw.ini")) {
		t.Error("ddraw.ini came back but had no original")
	}
	if !reflect.DeepEqual(r.Restored, []string{"ddraw.dll"}) || len(r.Removed) != 0 {
		t.Errorf("Result = %+v", r)
	}
	if exists(s.dir) {
		t.Error("ledger dir left behind")
	}
}

func TestReconcileNotWantedMissingFileBadBackup(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	if err := os.Remove(filepath.Join(s.game, "ddraw.dll")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(s.dir, "orig", "ddraw.dll"), "other")
	if _, err := Reconcile(s.game, "/lib", "1", s.dir, nil); err == nil {
		t.Fatal("no error for a changed backup")
	}
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "other" {
		t.Errorf("backup = %q", got)
	}
	if _, ok := s.ledger(t).Files["ddraw.dll"]; !ok {
		t.Error("entry dropped")
	}
}

func TestStoreRootSymlinkRefused(t *testing.T) {
	prefix := t.TempDir()
	outside := t.TempDir()
	dir := filepath.Join(outside, "10")
	if err := saveLedger(dir, Ledger{Library: "/X", Files: map[string]Entry{}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(prefix, rootName)); err != nil {
		t.Fatal(err)
	}
	if err := Cleanup(prefix, map[int]bool{}, func(string) bool { return true }); err == nil {
		t.Error("Cleanup: no error for a symlinked root")
	}
	if err := removeLedgerDir(Dir(prefix, 10)); err == nil {
		t.Error("removeLedgerDir: no error for a symlinked root")
	}
	game := filepath.Join(t.TempDir(), "Game")
	write(t, filepath.Join(game, "a.txt"), "x")
	if _, err := Reconcile(game, "/X", "1", Dir(prefix, 10), nil); err == nil {
		t.Error("Reconcile: no error for a symlinked root")
	}
	if !exists(filepath.Join(dir, ledgerFile)) {
		t.Error("folder behind the symlink changed")
	}
}

func TestStoreRootNotFolderRefused(t *testing.T) {
	prefix := t.TempDir()
	write(t, filepath.Join(prefix, rootName), "file")
	if err := Cleanup(prefix, map[int]bool{}, func(string) bool { return true }); err == nil {
		t.Error("Cleanup: no error when the root is a file")
	}
	if got := read(t, filepath.Join(prefix, rootName)); got != "file" {
		t.Errorf("root = %q", got)
	}
}

// crashLoop runs a scenario once for every stop point of its crashing
// step (before and after each ledger save): prepare builds the state, step
// is the Reconcile call that stops at point n, and check runs the next
// passes and checks the result.
func crashLoop(t *testing.T, prepare func(s setup), step func(s setup) error, check func(t *testing.T, s setup)) {
	t.Helper()
	for n := 1; n <= 40; n++ {
		s := newSetup(t, "Game")
		prepare(s)
		failSaveAt(t, n)
		err := step(s)
		saveHook = nil
		if err == nil {
			if n == 1 {
				t.Fatal("step saved nothing")
			}
			return
		}
		t.Run(fmt.Sprintf("stop point %d", n), func(t *testing.T) {
			checkBackups(t, s)
			check(t, s)
		})
	}
	t.Fatal("step did not finish")
}

// checkBackups checks the rules that every stop point must keep: when the
// ledger names an original, a backup is there; and while the game holds
// windoof's bytes, that backup is the recorded original.
func checkBackups(t *testing.T, s setup) {
	t.Helper()
	for to, e := range s.ledger(t).Files {
		if e.OriginalSHA256 == "" {
			continue
		}
		if !exists(filepath.Join(s.dir, "orig", filepath.FromSlash(to))) {
			t.Errorf("%s: the ledger names an original but the backup is gone", to)
			continue
		}
		cur, err := hashFile(filepath.Join(s.game, filepath.FromSlash(to)))
		if err != nil || !e.mine(cur) {
			continue
		}
		if b, err := hashFile(filepath.Join(s.dir, "orig", filepath.FromSlash(to))); err != nil || b != e.OriginalSHA256 {
			t.Errorf("%s: game holds windoof's file but the backup of the original is gone or changed", to)
		}
	}
}

// dropAndCheck drops all files and checks that the game has its original
// ddraw.dll back and no ddraw.ini, and that nothing is left in dir.
func dropAndCheck(t *testing.T, s setup, buildID, original string) {
	t.Helper()
	r, err := Reconcile(s.game, "/lib", buildID, s.dir, nil)
	if err != nil {
		t.Fatalf("drop: %v", err)
	}
	if len(r.UserChanged) != 0 {
		t.Errorf("drop: UserChanged = %v", r.UserChanged)
	}
	if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != original {
		t.Errorf("ddraw.dll = %q, want %q", got, original)
	}
	if exists(filepath.Join(s.game, "ddraw.ini")) {
		t.Error("ddraw.ini left behind")
	}
}

func TestCrashDuringDrop(t *testing.T) {
	prepare := func(s setup) {
		if _, err := Reconcile(s.game, "/lib", "1", s.dir, s.want); err != nil {
			t.Fatal(err)
		}
	}
	drop := func(s setup) error { _, err := Reconcile(s.game, "/lib", "1", s.dir, nil); return err }
	crashLoop(t, prepare, drop, func(t *testing.T, s setup) {
		dropAndCheck(t, s, "1", "steam")
	})
	crashLoop(t, prepare, drop, func(t *testing.T, s setup) {
		// Wanted again: windoof's file goes in over a backed up original.
		r, err := Reconcile(s.game, "/lib", "1", s.dir, s.want)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.UserChanged) != 0 {
			t.Errorf("UserChanged = %v", r.UserChanged)
		}
		if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
			t.Errorf("backup = %q", got)
		}
		dropAndCheck(t, s, "1", "steam")
	})
}

func TestCrashDuringNewComponentVersion(t *testing.T) {
	base := t.TempDir()
	v1 := filepath.Join(base, "1", "ddraw.dll")
	v2 := filepath.Join(base, "2", "ddraw.dll")
	write(t, v1, "v1")
	write(t, v2, "v2")
	ini := filepath.Join(base, "1", "ddraw.ini")
	write(t, ini, "ini")
	w1 := []Want{{To: "ddraw.dll", Src: v1, Component: "a@1"}, {To: "ddraw.ini", Src: ini, Component: "a@1"}}
	w2 := []Want{{To: "ddraw.dll", Src: v2, Component: "a@2"}, {To: "ddraw.ini", Src: ini, Component: "a@2"}}
	prepare := func(s setup) {
		if _, err := Reconcile(s.game, "/lib", "1", s.dir, w1); err != nil {
			t.Fatal(err)
		}
	}
	replace := func(s setup) error { _, err := Reconcile(s.game, "/lib", "1", s.dir, w2); return err }
	crashLoop(t, prepare, replace, func(t *testing.T, s setup) {
		dropAndCheck(t, s, "1", "steam")
	})
	for _, build := range []string{"1", "2"} {
		crashLoop(t, prepare, replace, func(t *testing.T, s setup) {
			r, err := Reconcile(s.game, "/lib", build, s.dir, w2)
			if err != nil {
				t.Fatal(err)
			}
			if len(r.UserChanged) != 0 {
				t.Errorf("build %s: windoof's own file marked as changed: %v", build, r.UserChanged)
			}
			if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "v2" {
				t.Errorf("build %s: ddraw.dll = %q", build, got)
			}
			if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
				t.Errorf("build %s: backup = %q", build, got)
			}
			dropAndCheck(t, s, build, "steam")
		})
	}
}

func TestCrashDuringFirstPlacement(t *testing.T) {
	place := func(s setup) error { _, err := Reconcile(s.game, "/lib", "1", s.dir, s.want); return err }
	crashLoop(t, func(setup) {}, place, func(t *testing.T, s setup) {
		dropAndCheck(t, s, "1", "steam")
	})
	crashLoop(t, func(setup) {}, place, func(t *testing.T, s setup) {
		// A user edit after the stop must not look like a game update.
		_, recorded := s.ledger(t).Files["ddraw.ini"]
		ini := filepath.Join(s.game, "ddraw.ini")
		write(t, ini, "mine")
		r := s.reconcile(t, "1", s.want)
		if recorded {
			if got := read(t, ini); got != "mine" {
				t.Errorf("user edit overwritten: ddraw.ini = %q", got)
			}
			if !reflect.DeepEqual(r.UserChanged, []string{"ddraw.ini"}) {
				t.Errorf("UserChanged = %v", r.UserChanged)
			}
		}
	})
}

func TestCrashDuringGameUpdate(t *testing.T) {
	prepare := func(s setup) {
		if _, err := Reconcile(s.game, "/lib", "1", s.dir, s.want); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(s.game, "ddraw.dll"), "steam2")
	}
	update := func(s setup) error { _, err := Reconcile(s.game, "/lib", "2", s.dir, s.want); return err }
	crashLoop(t, prepare, update, func(t *testing.T, s setup) {
		dropAndCheck(t, s, "2", "steam2")
	})
	crashLoop(t, prepare, update, func(t *testing.T, s setup) {
		s.reconcile(t, "2", s.want)
		if got := read(t, filepath.Join(s.game, "ddraw.dll")); got != "fork" {
			t.Errorf("ddraw.dll = %q", got)
		}
		dropAndCheck(t, s, "2", "steam2")
	})
}

func TestReconcileVerifyWithLostBackupBacksUpAgain(t *testing.T) {
	s := newSetup(t, "Game")
	s.reconcile(t, "1", s.want)
	if err := os.Remove(filepath.Join(s.dir, "orig", "ddraw.dll")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(s.game, "ddraw.dll"), "steam")
	s.reconcile(t, "1", s.want)
	if got := read(t, filepath.Join(s.dir, "orig", "ddraw.dll")); got != "steam" {
		t.Errorf("backup = %q", got)
	}
	dropAndCheck(t, s, "1", "steam")
}
