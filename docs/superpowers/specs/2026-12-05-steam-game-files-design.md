# Steam game files: verified files in a game folder (design)

Status: approved by the user on 2026-12-05.

## 1. Why

Red Alert 2 and Yuri's Revenge (Steam AppID 2229850) only run well on
windoof with a replacement `ddraw.dll`:

- Steam ships DDrawCompat as `ddraw.dll` in the game folder. Under Wine on
  macOS it fails: Red Alert 2 says the video mode is not supported, and
  Yuri's Revenge shows a black screen.
- Wine's own ddraw does not work either (black screen with OpenGL, frozen
  first frame with GDI).
- Upstream cnc-ddraw draws the games, but it does not scale the menus. The
  menus are real Win32 dialogs in an 800x600 layout, so they stay small in
  the top left corner and the mouse is caught in that area.
- The fork cnc-ddraw-ra2 (robnadin, MIT, commit `7f9fef1`, DLL SHA-256
  `25251269814b41fba6a719ba6e00f333e33ac78b99965ea15583f1dd14423c3a`)
  scales the menus and maps the clicks (`fixchilds=5`). It was tested by its
  author on macOS with CrossOver 26.3 under Rosetta, and by us on windoof
  (runtime `windoof-wine-cx26.3.0-6`).

Today all of this was set up by hand. On a new Mac, `windoof steam sync`
must set it up by itself. windoof can not do that yet: no component and no
fix can put files into a game folder.

## 2. Goals, non-goals, anti-goals

Goals:

- An index component can list files that belong in the folder of a Steam
  game (`game_files`).
- An index fix for a Steam AppID can name such components.
- `windoof steam sync` (and the watcher while Steam runs) keeps these files
  in place. When Steam puts its own file back ("Verify integrity of game
  files", or a game update), the next sync puts windoof's file back again.
- Steam's original file is never lost. windoof keeps a copy and puts it
  back when the fix no longer wants the file (fix removed, fix revision
  without the component, `windoof upgrade steam --rollback`).
- First user: a fix for AppID 2229850 with the component `cnc-ddraw-ra2`.

Non-goals (for now):

- Games started with `windoof run` or installed with `windoof install`. The
  building blocks stay generic so that this can be added later without a
  rebuild, but it is not part of this work.
- A general INI editor. The `ddraw.ini` is a whole file that windoof owns
  (the Steam game folder has no `ddraw.ini` of its own).
- Changing files outside the game folder of the app.

Anti-goals (a failure even if it "works"):

- Steam's original file is lost or overwritten without a copy.
- windoof writes outside the game folder (`..`, absolute paths, symlinks
  that lead out of the folder).
- windoof deletes a file it did not put there.
- A fix entry gets a way to run code or name paths (rule 8). The fix only
  names a component; the files and their SHA-256 come from the component.

## 3. Constraints (from CLAUDE.md and the spec)

- Rule 6: only files that the signed index lists with a SHA-256.
- Rule 7: prefixes are frozen; an index update must not break an existing
  prefix. A component version that is installed stays usable even if the
  index drops it.
- Rule 8: fix entries cannot run code. New fix fields get validation in
  `internal/fixes/validate.go` with tests.
- Rule 9: anything that deletes or replaces must check its path first
  (safe-name and safe-relative checks of `internal/index`).
- User-facing strings live in `internal/ui/messages.go`.
- Tests run on the fake runtime, on Linux. No real Steam, no real Wine.

## 4. Approaches considered

1. **Game files as a component, checked on every sync (chosen).** The
   component lists `game_files`. The fix names the component. Every sync
   compares each target file with the expected SHA-256 and puts windoof's
   file back if Steam replaced it. Originals are kept outside the game
   folder.
2. Same, but applied once per fix revision (like registry values and deps
   today). Simpler, but after Steam's "Verify integrity" or a game update
   the game is broken without notice until a new fix revision comes.
3. Only the DLL as a file, the INI values as a list in the fix, merged into
   an existing INI. More flexible, but it needs an INI editor and a new kind
   of fix field, although the game folder has no INI of its own.

The user picked 1: it survives Steam's own repairs and updates, protects the
original, and gives fixes no new power.

## 5. Design

### 5.1 Index: component with `game_files`

New optional field of `[[component]]`:

```toml
[[component]]
name = "cnc-ddraw-ra2"
version = "7f9fef1-1"
source = "url"
url = "https://github.com/mkloubert/windoof-wine/releases/download/cncddraw-ra2-7f9fef1-1/windoof-cncddraw-ra2-7f9fef1-1.tar.xz"
sha256 = "<sha256 of the archive>"
root = "cnc-ddraw-ra2"
game_files = [
  { from = "ddraw.dll", to = "ddraw.dll" },
  { from = "ddraw.ini", to = "ddraw.ini" },
]
```

- `from` is relative to the component root, `to` is relative to the game
  folder. Both must pass the existing safe-relative check (`checkRel`): no
  absolute path, no `..`, no backslash, no empty path.
- `to` must be unique within one component.
- A component with `game_files` is a normal component for download, cache,
  SHA-256 check and install (`component.Store.Ensure`). It may also have
  other fields, but the first user has only `game_files`.
- A component with `game_files` must not have `default = true`
  (`checkComponent` rejects it). Fixes name exact versions, so no default is
  needed, and default components are pinned into every new prefix, which
  must not happen here (my call, after the review).
- The index loader checks the fields (`checkComponent`). A bad entry is
  skipped with an error, as for other bad components.

### 5.2 Fix: naming the component

New optional field of a fix entry:

```toml
[game_files]
components = [ { name = "cnc-ddraw-ra2", version = "7f9fef1-1" } ]
```

(The exact TOML shape is the builder's call; it must name the component and
its exact version.)

- The fix names an exact version. A new component version reaches users
  only through a new fix revision. This keeps rule 7: an index update with
  a new component version alone does not change any game.
- `fixes.Validate`: names and versions must pass the safe-name check. The
  field is only allowed together with `match.steam_appid` (the only case in
  scope). For local fixes the same shape check applies.
- The index loader cross-checks that every named component and version
  exists in the index and has `game_files`. A missing one makes the fix
  invalid (skipped with an error), so a typo does not fail silently.
- The field is **stateless** in the sense of section 5.4: it is checked on
  every sync, not once per revision.

The `ddraw` overrides for `game.exe` and `gamemd.exe` are plain registry
values of the same fix (`HKCU\Software\Wine\AppDefaults\<exe>\DllOverrides`,
`ddraw = native,builtin`). This works today. Sync's automatic per-exe
overrides do not help here, because the launch exe in `appinfo.vdf` is the
launcher (`RA2MD.exe`), not `gamemd.exe`.

### 5.3 State and backups

There are two records with different jobs (my call, after the review):

**a) What the fix wants: in `prefix.json`** (rolled back with it).

```
steam_game_components: { "<appid>": ["cnc-ddraw-ra2@7f9fef1-1"] }
```

- Written by `apply()` together with `SteamApplied`, only when the fix
  revision was applied without error. So the DLL never goes in without the
  registry overrides of the same revision.
- A rollback restores this record together with `SteamApplied`. The
  component versions named there are used from the local component store,
  even if the index no longer lists them (rule 7).

**b) What windoof physically placed: a ledger outside `prefix.json`.**

`<prefix>/.windoof-gamefiles/<appid>/ledger.json` plus the backups in the
same folder:

```
{ "build_id": "<appmanifest buildid when last checked>",
  "files": { "<to path>": {
      "component": "cnc-ddraw-ra2@7f9fef1-1",
      "sha256": "<sha of windoof's file>",
      "original_sha256": "<sha of the original>" or "" } } }
```

- The ledger and the backups are **not** part of the prefix backup, so a
  rollback cannot erase the knowledge of which files windoof put there.
  This is what lets windoof remove a file that had no original (such as
  `ddraw.ini`) after a rollback, without ever touching files it did not
  place.
- `original_sha256 != ""` means an original was there; its copy is
  `<prefix>/.windoof-gamefiles/<appid>/orig/<to path>`.
- The folder `.windoof-gamefiles` lies inside the Steam prefix, never inside
  the game folder.
- Ledger and backup writes are atomic (temp file + rename), so an
  interrupted sync leaves a consistent state.

### 5.4 Sync: reconcile on every pass

For every installed and fully downloaded game (existing scan in
`Service.games()`), sync computes:

- **wanted**: the `game_files` of the component versions in
  `steam_game_components[appid]` (5.3 a). This follows the revision that
  sync really applied, not the index: a failed `apply()` changes nothing,
  and after a rollback the restored record decides (my call).
- **placed**: the ledger of the AppID (5.3 b).

Then, for each path:

1. Wanted, and the file in the game folder has windoof's SHA-256: nothing
   to do.
2. Wanted, and the file is missing: write windoof's file atomically (temp
   file in the same folder, then rename) and record it in the ledger.
3. Wanted, and a different file is there. What it is decides:
   - SHA-256 equals the recorded original: Steam put its original back
     ("verify"). Put windoof's file back; keep the backup.
   - No ledger entry yet: first placement. Back up the file as the
     original, then place windoof's file.
   - The appmanifest `buildid` differs from the ledger's `build_id`: a game
     update brought a new original. Replace the backup with it, then place
     windoof's file.
   - Otherwise the user changed the file: **leave it alone** (decided by
     the user). Keep the ledger entry and the backup, mark the file as
     "changed by the user" in the ledger, and show a note in
     `windoof steam list`. Deleting the file brings windoof's file back at
     the next sync (step 2).
4. Placed, but no longer wanted:
   - file still has windoof's SHA-256: put the original back, or remove
     windoof's file if there was no original;
   - file is different: leave it, drop only the ledger entry and backup;
   - remove the ledger entry.
5. Game no longer installed: drop the ledger and backup folder of the AppID
   only when the appmanifest is gone from a library that **could be read**.
   A library that cannot be read (for example an external drive that is not
   mounted) keeps everything (my call; needs a "library readable" signal
   from `steam.ScanApps`). Paths are checked with the safe-name and
   safe-relative checks.

Path safety (rule 9), for every write, rename and remove:

- resolve the game folder with `EvalSymlinks` and check that the target,
  after resolving its parent, is still inside it;
- never follow a symlink at the target itself; a symlink there is an error
  for this game (logged), nothing is changed;
- only regular files are written or removed.

Cost: one SHA-256 per tracked file per pass. The watcher runs every few
seconds; the files here are small (about 1 MB). The builder may cache by
size and modification time and hash only when they change.

Errors of one game go into the sync log and do not stop other games, as
today. Sync prints one status line when it placed or restored files
(`internal/ui`).

The component download happens in sync (`component.Store.Ensure`), with
the shared data lock as for other components. Sync must not take the shared
data lock while it already holds it (CLAUDE.md locking rule).

### 5.5 Rollback, upgrade, rm

- `windoof upgrade steam --rollback`: the rollback restores `prefix.json`
  (with `steam_game_components`) and the registry files. The ledger is not
  rolled back. The next sync reconciles wanted (restored record) against
  placed (ledger): files the restored revision does not want go back to the
  original (step 4), files of an older component version are placed again
  (step 2/3).
- `windoof upgrade steam`: no change to game files; the next sync handles
  them.
- `windoof rm steam` deletes the prefix and with it the games and backups,
  as today.

### 5.6 Output

- `windoof steam list`: the NOTE column says when the game files of a game
  are not in place (for example "game files: will be set at next sync").
  Exact wording is the builder's call, in `ui`.
- `windoof doctor`: no change in this work.

### 5.7 The mirrored release (windoof-wine)

- A new release in https://github.com/mkloubert/windoof-wine, tag
  `cncddraw-ra2-7f9fef1-1`, asset
  `windoof-cncddraw-ra2-7f9fef1-1.tar.xz` plus `.sha256`.
- Content under `cnc-ddraw-ra2/`: `ddraw.dll` (byte for byte the tested
  DLL, SHA-256 `2525…3c3a`), `ddraw.ini`, `LICENSE` (MIT, from the fork),
  `README.md` (source repo, commit, original release, SHA-256 of the DLL).
- `ddraw.ini` is a small file with only the needed sections. Values (from
  the fork's tested example and our test on 2026-12-05):

  ```ini
  [ddraw]
  renderer=opengl
  fullscreen=true
  windowed=true
  maintas=true
  boxing=false
  border=false
  adjmouse=true
  savesettings=0

  [game]
  fixchilds=5
  maintas=true
  boxing=false

  [gamemd]
  fixchilds=5
  async_child_setup=true
  maintas=true
  boxing=false
  adjmouse=true
  ```

  Plus the game presets that upstream cnc-ddraw ships for `[game]` and
  `[gamemd]` (`nonexclusive=false`, `noactivateapp=true`, `tshack=true`,
  `maxfps=60`, `minfps=-1`). **Open:** with these values the game started
  in a window and needed Option+Enter for full screen. The values for
  `windowed`/`fullscreen` are fixed after the restart test (see 7).

### 5.8 Version gate for fixes (`min_windoof`, `fixes/gated/`)

Added after the user asked for a robust guard (2026-12-05).

Problem: windoof reads the index without a strict mode, so an older windoof
ignores unknown fields. It would apply the registry overrides of the fix for
2229850 but not place the DLL: a half-applied fix.

Solution, two parts:

1. New optional fix field `min_windoof = "0.7.0"` (semantic version, no
   leading `v`). A windoof that knows the field skips a fix whose
   `min_windoof` is newer than its own version, and logs one line. A build
   with version `dev` counts as newer than every release. Validation: the
   value must be `MAJOR.MINOR.PATCH` with digits only.
2. Bootstrap for versions that do not know the field (0.6.0 and older):
   fixes that need a newer windoof live in `index/fixes/gated/*.toml`. Older
   versions only read `fixes/*.toml` (not recursive), so they never see
   these fixes. New versions read both folders. A fix in `fixes/gated/`
   must have `min_windoof` set (otherwise it is an error and skipped). Fix
   IDs must be unique across both folders.

`make index-tarball` already packs the whole `fixes` folder with subfolders.
The fix for 2229850 goes to `index/fixes/gated/` with
`min_windoof = "0.7.0"` (the next release after v0.6.0).

## 6. What is decided and what is left to the builder

Decided with the user:

- Robust version gate (5.8).
- A file the user changed is left alone (5.4 step 3).
- Approach 1 (component with `game_files`, checked on every sync).
- Scope: Steam games only; building blocks generic.
- The DLL is mirrored as a release of windoof-wine.

My calls (open to change):

- Fix names an exact component version.
- Backups in `<prefix>/.windoof-gamefiles/<appid>/`.
- The field is only allowed with `match.steam_appid`.

Plan scope (my call): the plan covers the Go code, the mirrored release in
windoof-wine, the fix file for 2229850 and the index bump. Signing and
publishing the index and the release stay with the user (their key and
their GitHub account).

Left to the builder:

- Exact TOML shape of the fix field, Go type names, file split.
- Hash caching by size and mtime.
- Wording of the `ui` strings.

## 7. Open before implementation

- Restart test: does Yuri's Revenge start directly in full screen with the
  values above, or does it need `windowed=false`? This only changes the
  data in `ddraw.ini`, not the code. It blocks only the release task, not
  the code tasks (my call).
- Red Alert 2 with cnc-ddraw-ra2: still untested.
- Loading a campaign save in Yuri's Revenge (the hang that
  `async_child_setup` should avoid): still untested.

## 8. Tests (fake runtime, Linux)

- Index: valid and invalid `game_files` (absolute, `..`, duplicate `to`).
- Fix validation: field without `steam_appid`, bad names, unknown
  component or version.
- Sync with a fake Steam library:
  - places files and makes a backup of the original;
  - puts its file back after the original was restored ("verify");
  - takes a new original after a "game update" into the backup;
  - restores the original when the fix drops the component;
  - leaves a file alone that the user changed;
  - follows a game folder that is a symlink as a whole (users move games
    with symlinks), and refuses a symlink at the target or in a sub-folder
    that leads out;
  - skips a game that is still downloading;
  - cleans up after the game was uninstalled;
  - rollback case of 5.5.
- Paths with spaces and Unicode (the RA2 folder has `&` and spaces).
