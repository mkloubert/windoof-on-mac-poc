# Steam Game Files Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `windoof steam sync` puts verified files from index components (`game_files`) into the folder of a Steam game, keeps them there when Steam repairs or updates the game, backs up and restores Steam's originals, and leaves files alone that the user changed.

**Architecture:** The index gets `game_files` on components and a `game_files` reference on fixes. `prefix.State` records which component versions the applied fix revision wants (rolled back with `prefix.json`). A new package `internal/gamefiles` owns the physical side: a ledger and backups in `<prefix>/.windoof-gamefiles/<appid>/` (not rolled back) and a `Reconcile` that compares wanted against placed. `steamapp` calls it on every sync and poll.

**Tech Stack:** Go, `github.com/pelletier/go-toml/v2` (as used by `internal/index`), standard library only in `internal/gamefiles`.

**Spec:** `docs/superpowers/specs/2026-12-05-steam-game-files-design.md`

## Global Constraints

- No git writes (CLAUDE.md rule 1). "Commit" steps below mean: leave the change in the working tree and list it in the task report.
- Every new `.go` file starts with `LICENSE-HEADER.txt` as `//` comments, then one blank line.
- All user-facing strings in `internal/ui/messages.go`; other packages wrap errors with `%w`.
- Simple English in code, comments, tests and docs.
- Only files the signed index lists with a SHA-256 (rule 6). The fix names a component; the files come from the component.
- Paths: `from`/`to` pass `checkRel`, no backslash, not empty. Every write/rename/remove in a game folder is checked against the resolved game folder (rule 9).
- Tests on Linux, fake runtime, temp dirs. `gofmt -l .` empty, `go vet ./...`, `go test -count=1 ./...`, `GOOS=darwin GOARCH=arm64 go build ./cmd/...` clean.
- Build env: `export PATH=$HOME/sdk/go/bin:$HOME/go/bin:$PATH GOFLAGS=-buildvcs=false`.

## Review Focus

1. Game folder path with spaces, `&` and umlauts (the real one is `Command & Conquer Red Alert II`): placement and restore must work. → Task 5, test `TestReconcilePathWithSpacesAndUnicode`.
2. Steam "verify" while the watcher runs: placing again must not overwrite the original's backup with windoof's file. → Task 5, test `TestReconcileVerifyKeepsBackup`.
3. Interrupted write: a leftover temp file must not count as placed, and the target is never half written. → Task 5, test `TestReconcileIgnoresLeftoverTemp`.
4. Target is a directory or a symlink (also a symlinked parent that leads out): error for this game, nothing changed. → Task 5, tests `TestReconcileRefusesSymlinkTarget`, `TestReconcileRefusesEscapingParent`.
5. Offline: the component is not installed and cannot be downloaded: that game is logged, other games still sync, nothing is placed half. → Task 6, test `TestSyncGameFilesComponentMissingOtherGamesContinue`.

---

### Task 1: Index field `game_files` on components

**Files:**
- Modify: `internal/index/index.go` (`ComponentManifest`, `checkComponent`)
- Modify: `internal/ui/messages.go` (new errors)
- Test: `internal/index/index_test.go`

**Interfaces:**
- Produces: `ComponentManifest.GameFiles []FileMap` (TOML `game_files`), `func (c ComponentManifest) HasGameFiles() bool`.

- [ ] **Step 1: Write failing tests** in `index_test.go`:
  - `TestComponentGameFilesValid`: a component with `game_files = [{from="ddraw.dll", to="ddraw.dll"}, {from="ddraw.ini", to="sub/ddraw.ini"}]`, `default = false` loads; `GameFiles` has 2 entries.
  - `TestComponentGameFilesRejected`: table test, each case is skipped with an error from `Load`: `to = "/abs"`, `to = "../x"`, `from = ""`, `to = ""`, `to = "a\\b"`, two entries with the same `to`, and `default = true` together with `game_files`.
- [ ] **Step 2: Run** `go test -count=1 -run 'TestComponentGameFiles' ./internal/index/` → FAIL (field unknown).
- [ ] **Step 3: Implement.** Add the field and `HasGameFiles`. In `checkComponent`: each `from`/`to` not empty, no `\`, passes `checkRel`; `to` unique (compare `path.Clean`); `Default && len(GameFiles) > 0` → `ui.ErrIndexGameFilesDefault(what)`. New `ui` errors: `ErrIndexGameFilesDup(what, to string) error`, `ErrIndexGameFilesDefault(what string) error`; empty/backslash paths use the existing `ui.ErrIndexPath`.
- [ ] **Step 4: Run** the tests → PASS; run `go test -count=1 ./internal/index/` → PASS.
- [ ] **Step 5: Commit** (working tree only, see Global Constraints).

### Task 2: Fix field `game_files` and index cross-check

**Files:**
- Modify: `internal/fixes/entry.go`, `internal/fixes/validate.go`, `internal/fixes/db.go`
- Modify: `internal/index/index.go` (`load`: cross-check after `fixes.Load`)
- Modify: `internal/ui/messages.go`
- Test: `internal/fixes/validate_test.go`, `internal/index/index_test.go`

**Interfaces:**
- Produces:
  - `type ComponentRef struct { Name string `toml:"name"`; Version string `toml:"version"` }` and `func (r ComponentRef) String() string` → `"name@version"`.
  - `type GameFilesSpec struct { Components []ComponentRef `toml:"components"` }`, field `Entry.GameFiles GameFilesSpec `toml:"game_files"``.
  - `func (db *DB) Drop(check func(Entry) error) []error` removes entries (index and local) for which `check` returns an error and returns those errors wrapped with the entry ID.
  - `func ParseComponentRef(s string) (ComponentRef, bool)` (inverse of `String`).

- [ ] **Step 1: Write failing tests.**
  - `validate_test.go` `TestValidateGameFiles`: valid with `steam_appid = 2229850` and `{name="cnc-ddraw-ra2", version="7f9fef1-1"}`; error without `steam_appid` (match by `exe` only); error for name `"../x"`, version `""`, name with space.
  - `index_test.go` `TestFixGameFilesUnknownComponent`: index with a fix naming `nope@1` → fix missing from `idx.Fixes` lookup for its AppID and one error mentions the fix ID; `TestFixGameFilesComponentWithoutGameFiles`: fix names a component that exists but has no `game_files` → same; `TestFixGameFilesOK` → fix present.
  - `TestComponentRefRoundTrip`: `ParseComponentRef("a@1.2").String() == "a@1.2"`, `ParseComponentRef("noat")` → `false`.
- [ ] **Step 2: Run** `go test -count=1 ./internal/fixes/ ./internal/index/` → FAIL.
- [ ] **Step 3: Implement.** `Validate` (also called for local entries' shape: in `loadDir`, for `validate == false` run only the new game-files shape check): names and versions match `^[A-Za-z0-9._+-]+$`, not `.`/`..`; `len(Components) > 0 && Match.SteamAppID == 0` → `ui.ErrEntryGameFilesNeedsAppID(id)`. In `index.load`, after `fixes.Load`, call `db.Drop` with a check that each ref resolves via `idx.Component(name, version)` and `HasGameFiles()`; errors → `ui.ErrEntryGameFilesComponent(id, ref string)`. Append the returned errors to `errs`.
- [ ] **Step 4: Run** → PASS; `go test -count=1 ./...` → PASS.
- [ ] **Step 5: Commit** (working tree only).

### Task 3: Steam app build ID and library readability

**Files:**
- Modify: `internal/steam/library.go`
- Test: `internal/steam/library_test.go`

**Interfaces:**
- Produces: `App.BuildID string` (from appmanifest key `buildid`, empty if missing), `func LibraryReadable(lib string) bool` (true when `os.ReadDir(filepath.Join(lib, "steamapps"))` succeeds).

- [ ] **Step 1: Failing tests:** `TestScanAppsBuildID` (manifest with `"buildid" "12345"` → `BuildID == "12345"`; without key → `""`); `TestLibraryReadable` (existing temp lib → true; missing path → false).
- [ ] **Step 2: Run** `go test -count=1 -run 'BuildID|LibraryReadable' ./internal/steam/` → FAIL.
- [ ] **Step 3: Implement** in `readManifest` (same `str(...)` helper as `StateFlags`) and the new function.
- [ ] **Step 4: Run** → PASS.
- [ ] **Step 5: Commit** (working tree only).

### Task 4: State records the wanted components of the applied revision

**Files:**
- Modify: `internal/prefix/state.go`, `internal/prefix/fixes.go` (`ApplyStatefulAuto`, next to `st.setApplied` at line ~135)
- Test: `internal/prefix/fixes_test.go` (or the existing test file of `ApplyStatefulAuto`)

**Interfaces:**
- Consumes: `fixes.Entry.GameFiles`, `fixes.ComponentRef.String()` (Task 2).
- Produces: `State.SteamGameComponents map[int][]string` (JSON `steam_game_components,omitempty`), `func (s State) SteamGameComponentsFor(appid int) []string`.

- [ ] **Step 1: Failing tests:**
  - `TestApplyStatefulAutoRecordsGameComponents`: entry with one ref, `appid = 2229850` → after apply `SteamGameComponentsFor(2229850) == []string{"cnc-ddraw-ra2@7f9fef1-1"}`.
  - `TestApplyStatefulAutoNewRevisionWithoutGameFilesClearsRecord`: rev 1 with ref, then rev 2 without → record for the AppID is gone.
  - `TestApplyStatefulAutoFailureKeepsRecord`: rev 1 applied with ref v1; rev 2 with ref v2 whose dep install fails → record still `v1`.
  - `TestRollbackRestoresGameComponents`: apply rev 1 (ref v1), backup, apply rev 2 (ref v2), `Rollback` → record `v1` (uses the existing backup/rollback helpers of the package tests).
- [ ] **Step 2: Run** `go test -count=1 -run 'GameComponents' ./internal/prefix/` → FAIL.
- [ ] **Step 3: Implement:** set or delete `SteamGameComponents[appid]` at the same point where `setApplied` runs (only after all steps of the revision succeeded). `appid == 0` (the `[steam]` entry) never records.
- [ ] **Step 4: Run** → PASS; `go test -count=1 ./internal/prefix/ ./internal/steamapp/` → PASS.
- [ ] **Step 5: Commit** (working tree only).

### Task 5: Package `internal/gamefiles` (ledger, backups, reconcile)

**Files:**
- Create: `internal/gamefiles/gamefiles.go` (types, ledger load/save), `internal/gamefiles/reconcile.go` (`Reconcile`, `Cleanup`), `internal/gamefiles/safe.go` (path checks, atomic copy)
- Test: `internal/gamefiles/reconcile_test.go`
- Modify: `internal/ui/messages.go` (errors for unsafe paths)

**Interfaces:**
- Produces:
  ```go
  type Want struct {
      To        string // relative to the game folder, "/" separated
      Src       string // absolute path of windoof's file (component install dir)
      Component string // "name@version"
  }
  type Entry struct {
      Component, SHA256, OriginalSHA256 string
      UserChanged bool
  }
  type Ledger struct {
      Library, BuildID string
      Files map[string]Entry // key: To
  }
  type Result struct{ Placed, Restored, Removed, UserChanged []string }
  func Dir(prefixDir string, appid int) string // <prefix>/.windoof-gamefiles/<appid>
  func LoadLedger(dir string) (Ledger, error) // missing file → empty ledger, no error
  func Reconcile(gameDir, library, buildID, dir string, want []Want) (Result, error)
  func Cleanup(prefixDir string, installed map[int]bool, readable func(lib string) bool) error
  ```
  Backups: `<dir>/orig/<To>`. Ledger: `<dir>/ledger.json`. Ledger and backup writes are atomic (temp + rename in the same folder).

- [ ] **Step 1: Write the failing tests** (temp dirs; helper `write(t, path, content)`, `sha(content)`):
  - `TestReconcileFirstPlacementBacksUpOriginal`: game has `ddraw.dll="steam"`; want `ddraw.dll` (src `"fork"`) and `ddraw.ini` (src `"ini"`) → game has `"fork"`/`"ini"`; `orig/ddraw.dll == "steam"`; ledger `OriginalSHA256 == sha("steam")` for dll, `""` for ini; `Result.Placed` has both.
  - `TestReconcileNoChangeWhenInPlace`: second call → empty `Result`, files unchanged.
  - `TestReconcileVerifyKeepsBackup`: after placement, game file set back to `"steam"` → after reconcile game has `"fork"`, `orig/ddraw.dll` still `"steam"`.
  - `TestReconcileGameUpdateTakesNewOriginal`: after placement, game file `"steam2"` and `buildID` changed → `orig/ddraw.dll == "steam2"`, game has `"fork"`, ledger `BuildID` updated.
  - `TestReconcileUserChangeLeftAlone`: after placement, `ddraw.ini="mine"`, same `buildID` → file stays `"mine"`; `Result.UserChanged == ["ddraw.ini"]`; ledger entry `UserChanged == true`; deleting the file and reconciling again → `"ini"` placed, `UserChanged == false`.
  - `TestReconcileNotWantedRestoresOriginal`: after placement, `want = nil` → game `ddraw.dll == "steam"`, `ddraw.ini` removed, ledger empty, `orig/` empty.
  - `TestReconcileNotWantedLeavesChangedFile`: after placement, `ddraw.ini="mine"`, `want = nil` → file stays `"mine"`, ledger entry gone.
  - `TestReconcileNewComponentVersion`: placed with component `a@1` src `"v1"`, then want `a@2` src `"v2"` → game `"v2"`, original backup unchanged.
  - `TestReconcilePathWithSpacesAndUnicode`: game dir `Command & Conquer Red Alert II/Übung` → placement and restore work.
  - `TestReconcileIgnoresLeftoverTemp`: a stray temp file name used by the atomic copy exists in the game dir → reconcile succeeds, target correct, stray file removed or ignored (target content is what counts).
  - `TestReconcileRefusesSymlinkTarget`: `ddraw.dll` is a symlink → error, symlink and its target unchanged, ledger unchanged.
  - `TestReconcileRefusesEscapingParent`: `to = "sub/ddraw.dll"` where `sub` is a symlink to a folder outside the game dir → error, nothing written outside.
  - `TestReconcileRefusesDirectoryTarget`: `ddraw.dll` is a directory → error, nothing changed.
  - `TestCleanupDropsUninstalledReadable` / `TestCleanupKeepsUnreadableLibrary`: ledger with `Library = X`; app not in `installed`; `readable(X) == true` → dir removed; `false` → dir kept.
- [ ] **Step 2: Run** `go test -count=1 ./internal/gamefiles/` → FAIL (package missing).
- [ ] **Step 3: Implement** following spec 5.4 steps 1–5 exactly (order of checks in step 3: equals original → re-place; no ledger entry → back up as original; build ID changed → new original; else user change). Path checks: resolve `gameDir` with `filepath.EvalSymlinks`; for each target resolve the parent with `EvalSymlinks` and require it to be inside the resolved game dir; `os.Lstat` the target: symlink or non-regular → error. `Cleanup` only removes folders whose name is a decimal AppID, via `os.RemoveAll` after the same inside-check against `<prefix>/.windoof-gamefiles`.
- [ ] **Step 4: Run** → PASS; `gofmt -l .`, `go vet ./internal/gamefiles/` clean.
- [ ] **Step 5: Commit** (working tree only).

### Task 6: Sync and list integration

**Files:**
- Modify: `internal/steamapp/sync.go` (after the per-game `apply` loop in `sync`), `internal/steamapp/steamapp.go` (`GameStatus` note field), `internal/cli/steam.go` (NOTE column), `internal/ui/messages.go`
- Test: `internal/steamapp/sync_test.go`, `internal/cli/steam_test.go`

**Interfaces:**
- Consumes: `State.SteamGameComponentsFor` (Task 4), `fixes.ParseComponentRef` (Task 2), `steam.App.BuildID`, `steam.LibraryReadable` (Task 3), `gamefiles.Dir`, `gamefiles.Reconcile`, `gamefiles.LoadLedger`, `gamefiles.Cleanup` (Task 5), `component.Store.Ensure(ctx, name, version) (Installed, error)`.
- Produces: `GameStatus.GameFilesNote string`; `ui.MsgSteamGameFilesPlaced(appid int, name string, n int) string`, `ui.MsgSteamGameFilesRestored(appid int, name string, n int) string`, `ui.NoteSteamGameFilesUserChanged`, `ui.NoteSteamGameFilesPending`.

- [ ] **Step 1: Failing tests** (fake Steam library as in the existing sync tests, fake index with a `game_files` component served by `httptest`):
  - `TestSyncPlacesGameFiles`: fix rev 1 with ref → after `Sync` the game folder has the component's `ddraw.dll`, Steam's original is in `gamefiles.Dir(prefix, appid)/orig/ddraw.dll`, output contains `MsgSteamGameFilesPlaced`.
  - `TestPollRestoresAfterVerify`: after `Sync`, put the original back, then `Poll` → windoof's file again.
  - `TestSyncHeldRevisionAfterRollbackRestoresOriginal`: rev 1 without game files applied, backup, rev 2 with game files applied, rollback → next `Sync` restores the original and removes `ddraw.ini`.
  - `TestSyncGameFilesComponentMissingOtherGamesContinue`: two games; the component of game A cannot be downloaded (server 404) → error in the sync log for A, game B's fix still applied, nothing placed for A.
  - `TestListShowsUserChangedNote`: ledger entry with `UserChanged` → `List` returns `GameFilesNote == ui.NoteSteamGameFilesUserChanged`; record wants components but ledger is empty → `ui.NoteSteamGameFilesPending`.
- [ ] **Step 2: Run** `go test -count=1 ./internal/steamapp/ ./internal/cli/` → FAIL.
- [ ] **Step 3: Implement** in `sync`: for every installed game with a non-empty `SteamGameComponentsFor`, `Ensure` each ref, map each `game_files` entry to `gamefiles.Want{To, Src: filepath.Join(inst.Dir, from), Component}`, then `Reconcile(app.Dir(), app.Library, app.BuildID, gamefiles.Dir(prefixDir, appid), want)`; also call `Reconcile` with `want = nil` for games that have a ledger but no record. Errors per game → `r.logErr`, continue. After the loop, `gamefiles.Cleanup(prefixDir, installed, steam.LibraryReadable)`. `List` reads ledgers only (no hashing). Do not take the shared data lock around `Ensure` (it takes it itself).
- [ ] **Step 4: Run** → PASS; full `go test -count=1 ./...` → PASS; darwin cross-build compiles.
- [ ] **Step 5: Commit** (working tree only).

### Task 8: Version gate for fixes (`min_windoof`, `fixes/gated/`)

Runs after Task 6 and before Task 7 (Task 7's fix file depends on it). Spec 5.8.

**Files:**
- Modify: `internal/fixes/entry.go` (field), `internal/fixes/validate.go` (shape check), `internal/fixes/db.go` (`Load` reads `<indexFixesDir>/gated/*.toml` too; gated entries must have `min_windoof`; skip entries newer than the client version; duplicate IDs across both folders are an error)
- Create: `internal/fixes/version.go` (`ClientVersion` and comparison)
- Modify: `cmd/windoof/main.go` (set `fixes.ClientVersion = version` before running the CLI)
- Modify: `internal/ui/messages.go`
- Test: `internal/fixes/fixes_test.go`

**Interfaces:**
- Produces: `Entry.MinWindoof string` (TOML `min_windoof`); `var ClientVersion = "dev"`; `func NeedsNewer(min, client string) bool` (true when `client` is a release older than `min`; `client == "dev"` or empty → false; a leading `v` on `client` is ignored, since tags look like `v0.6.0`).

- [ ] **Step 1: Failing tests:**
  - `TestNeedsNewer`: table — (`"0.7.0"`, `"v0.6.0"`) → true; (`"0.7.0"`, `"0.7.0"`) → false; (`"0.7.0"`, `"0.10.0"`) → false; (`"0.7.0"`, `"dev"`) → false; (`"1.0.0"`, `"0.99.99"`) → true.
  - `TestValidateMinWindoof`: `"0.7.0"` ok; `"v0.7.0"`, `"0.7"`, `"0.7.0-rc1"`, `"x"` → error.
  - `TestLoadGatedFixes`: index fixes dir with `a.toml` (plain) and `gated/b.toml` (`min_windoof = "0.7.0"`): with `ClientVersion = "0.7.0"` both found; with `"v0.6.0"` only `a`, plus one logged/returned skip notice for `b` that is not an error; `gated/c.toml` without `min_windoof` → error, `c` missing; same ID in `fixes/` and `gated/` → error, gated one dropped.
- [ ] **Step 2: Run** `go test -count=1 ./internal/fixes/` → FAIL.
- [ ] **Step 3: Implement.** Skipped-for-version entries are not errors: return them separately or as a distinct `ui` notice so `index.load` does not count them in "entries skipped". Keep `fixes/*.toml` behaviour unchanged for entries without `min_windoof`. `ClientVersion` is set only in `cmd/windoof/main.go`; tests set and restore it.
- [ ] **Step 4: Run** → PASS; `go test -count=1 ./...`, darwin cross-build → PASS.
- [ ] **Step 5: Commit** (working tree only).

### Task 7: Mirrored release, index data, docs

Blocked on the restart test (spec section 7) for the `windowed`/`fullscreen` values only.

**Files:**
- Create (scratchpad, not in the repo): release folder `cnc-ddraw-ra2/` with `ddraw.dll` (SHA-256 `25251269814b41fba6a719ba6e00f333e33ac78b99965ea15583f1dd14423c3a`), `ddraw.ini` (values from spec 5.7 plus upstream presets `nonexclusive=false`, `noactivateapp=true`, `tshack=true`, `maxfps=60`, `minfps=-1` in `[game]` and `[gamemd]`), `LICENSE` (MIT, from the fork), `README.md` (fork URL, commit `7f9fef19106fed8892311e815afa61571c9d9161`, release `v1.1.0-wine-menu.1`, DLL SHA-256). Archive `windoof-cncddraw-ra2-7f9fef1-1.tar.xz` + `.sha256`.
- Modify: `index/index.toml` (component `cnc-ddraw-ra2` version `7f9fef1-1`, no `default`; `version` +1)
- Create: `index/fixes/gated/cnc-red-alert-2-yuris-revenge.toml` (with `min_windoof = "0.7.0"`, Task 8)
- Modify: `README.md` (Steam section: game files, backups, user changes left alone, how to undo), `index/README.md` (`game_files` on components, `[game_files]` on fixes)

- [ ] **Step 1:** User provides the restart-test result; set `windowed`/`fullscreen` in `ddraw.ini` accordingly.
- [ ] **Step 2:** Build the archive; verify `shasum -a 256 cnc-ddraw-ra2/ddraw.dll` equals the value above.
- [ ] **Step 3:** User publishes the release in windoof-wine (`gh release create cncddraw-ra2-7f9fef1-1 …`); verify the downloaded asset's SHA-256.
- [ ] **Step 4:** Write the index component and the fix:
  ```toml
  id = "cnc-red-alert-2-yuris-revenge"
  revision = 1
  min_windoof = "0.7.0"
  notes = "cnc-ddraw-ra2 (menus scaled) instead of Steam's DDrawCompat. Needs runtime windoof-wine-cx26.3.0-6 for clean sound."
  [match]
  steam_appid = 2229850
  [game_files]
  components = [ { name = "cnc-ddraw-ra2", version = "7f9fef1-1" } ]
  [[registry]]  # one per exe: game.exe, gamemd.exe
  key = 'HKEY_CURRENT_USER\Software\Wine\AppDefaults\gamemd.exe\DllOverrides'
  name = "ddraw"
  type = "REG_SZ"
  value = "native,builtin"
  ```
- [ ] **Step 5:** Load the real index with a temporary test (as done for index v12) → no errors, fix found for 2229850; remove the temporary test.
- [ ] **Step 6:** Docs updated; `go test -count=1 ./...` → PASS.
- [ ] **Step 7:** User signs and publishes the index; on the Mac: remove `fixes/local/ra2-test.toml`, restore Steam's `ddraw.dll`/`ddraw.ini` from `~/Downloads/ra2-cncddraw-backup` or by "Verify integrity", run `windoof steam sync`, test YR and RA2 (menu, clicks, full screen, load a save, sound).
