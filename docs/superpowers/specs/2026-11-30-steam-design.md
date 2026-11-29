# Steam (phase 2): design

Status: approach C chosen in chat on 2026-11-30. This replaces the outline in
section 6.13 of `2026-11-28-windoof-design.md`.

## Intent

The user wants to play their Steam collection on an Apple Silicon Mac the way
Steam works on Pop!_OS with Proton:
1. Open Steam.
2. See the whole library.
3. Click "Play".
4. The Windows game runs.

The fixes, the graphics layer and the dependencies are handled without
thinking about them, so it is "as transparent and intuitive as possible".

## Facts this design rests on (research 2026-11-30)

- **No bridge to native macOS Steam.** A Windows game's `steam_api.dll` talks
  to a Steam client in the **same Wine prefix**. Proton uses a Valve bridge
  (`lsteamclient`) to the native Linux client. Nothing like that exists for
  macOS. So the Windows Steam client must run inside a windoof prefix.
- **The Windows Steam client is 64-bit only since January 2026.** It needs
  Windows 10/11. CodeWeavers recommends a Windows 11 64-bit bottle for
  CrossOver 26.
- **The fragile part is Steam's UI (`steamwebhelper`, CEF/Chromium).** Known
  problems are black windows, crashes and breakage after Steam updates.
  Known mitigations:
  - Turn off "GPU accelerated rendering in web views".
  - Use start flags such as `-cef-disable-gpu-compositing`,
    `-cef-disable-gpu` and `-no-cef-sandbox`. These are unconfirmed on
    CrossOver 26 and must be tested on a Mac.
  - The Whisky project stopped over exactly this problem.
- **Steam updates itself.** windoof cannot freeze the Steam client version.
- **Ways to start a game:** `steam.exe -applaunch <appid>` (documented by
  Valve) and `steam://rungameid/<appid>`. Installed games are listed in
  `steamapps/appmanifest_<appid>.acf` (text VDF: `appid`, `name`,
  `installdir`, `StateFlags`, where bit 4 means fully installed). Libraries
  are listed in `steamapps/libraryfolders.vdf`. The launch exe per app is in
  `appcache/appinfo.vdf` (binary VDF, versions 36–42+; `config/launch/<n>`
  with `executable`, `arguments`, `oslist`, `osarch`, `type`).
- **Off-limits:** Steam emulators (Goldberg and similar), DRM removal
  (Steamless and similar), `steam_api` replacements.
- **Anti-cheat** (EAC/BattlEye) games almost never run under Wine on macOS.
- **Fix knowledge:** umu-protonfixes (BSD-2-Clause) may be read as a source
  with attribution. It is Python code, so it is never imported
  automatically. ProtonDB rates Linux/Proton and is a hint at most.
- **Wine has per-program DLL overrides in the registry**
  (`HKCU\Software\Wine\AppDefaults\<exe>\DllOverrides`). They also apply when
  Steam starts the game. This is how per-game graphics choices work without
  windoof being in the start path.

## Goals

- `windoof steam setup` installs Windows Steam into one shared, permanent
  prefix `steam` and creates a Mac app **"Steam (windoof).app"** in
  `~/Applications` (Dock, Spotlight, Launchpad).
- Opening that app starts Steam with its UI. The user logs in, browses,
  installs and plays as on Pop!_OS.
- **Most games need no per-game setting.** The `steam` prefix uses a
  **combined graphics profile**:
  - D3D10/11 goes to DXMT (builtin overlay),
  - D3D8/9 goes to DXVK (native, only `d3d8`/`d3d9`),
  - Vulkan goes to KosmicKrisp.
  
  These do not get in each other's way. DXMT talks to Metal directly, and
  KosmicKrisp is only reached through Vulkan.
- **Fixes by AppID are applied automatically.** That covers per-game DLL
  overrides (as AppDefaults), dependencies, registry values and a per-game
  Windows version. windoof applies them for every installed game before
  Steam starts, and again whenever a game finishes installing while Steam
  runs.
- A **terminal path (B)** for games that need more:
  - `windoof steam list` shows the installed games with AppID, name, size
    and fix status.
  - `windoof steam run <appid|name>` starts a game with everything windoof
    can do, including per-game environment variables.

## Non-goals

- Running Steam games without the Steam client, or moving them to
  a "Windows Steam" elsewhere.
- The native macOS Steam client and SteamCMD (maybe later, for downloads
  only).
- Anti-cheat support, VR (OpenVR/OpenXR) and Steam Remote Play.
- Freezing the Steam client version.

## Anti-goals

- Never store the user's Steam password or Steam Guard codes. The user only
  types them into Steam itself.
- Never use DRM circumvention or Steam emulators, not even as an option.
- Never break the user's library or saves through a windoof update. Hard
  rule 7 applies to the `steam` prefix like any other.

## Approaches considered

- **A: Steam as a Mac app.** This is the most Pop!_OS-like. It depends on
  Steam's UI working.
- **B: windoof in control, Steam hidden.** It is robust but feels like the
  terminal.
- **C: both (chosen).** A is the normal way. B is the fallback for special
  games and for scripts. Both share one `steam` prefix, so games are on
  disk once.

## Design

### 1. Prefix and runtime

- The prefix is `steam`, with the new kind `"steam"` (next to "auto" and
  "app"). There is exactly one. The prefix name and folder follow the
  existing layout, and `prefix/name.go` is not changed.
- The runtime is the index default at setup time. Since index v7 that is
  `windoof-wine-cx26.3.0-5-vk`, which is DXVK/Vulkan capable. It is frozen
  like every prefix, and only `windoof upgrade steam` changes it.
- The Windows version is win11 (from index data, see 3).

### 2. Combined graphics profile (index data)

- The new index table `[[profile]]` describes a named set of components and
  which of their DLLs and overrides are active. Example:

  ```toml
  [[profile]]
  name = "steam"
  components = ["dxmt", "dxvk", "kosmickrisp"]
  # Only these prefix DLLs and overrides of dxvk are used in this profile:
  dxvk = { prefix_dlls = ["d3d8.dll", "d3d9.dll"], overrides = ["d3d8", "d3d9"] }
  ```

- The DLL lists stay index data, as CLAUDE.md requires for per-backend file
  layouts. Go code only knows "a profile is a list of components plus
  optional filters".
- `backend.Choose` gets the profile as the backend for the `steam` prefix. A
  fix's `gfx` for one AppID becomes per-game DLL overrides (see 4).
- The KosmicKrisp env (`CX_LIBVULKAN`, `CX_ACTIVE_GRAPHICS_BACKEND`,
  `VK_DRIVER_FILES`) is set for the whole Steam process. That is safe:
  DXMT does not use Vulkan, and Steam's own UI uses CEF, not Vulkan.
  CHECK on a Mac that CEF and steamwebhelper are not disturbed by it.
  If they are, the env is set only for Path B runs and per game through a
  different mechanism.

### 3. Steam installation (index data)

- New index table `[steam]` (one entry):
  - `setup_url` and `setup_sha256`: Valve's `SteamSetup.exe`, pinned.
    Valve changes this file sometimes. Then the index is updated. If the
    hash does not match, setup stops with a clear message.
  - `setup_args` (for example `/S` for a silent install).
  - `windows_version = "win11"`.
  - `args`: Steam start flags for the UI, tuned in the index without a code
    change. The default starts with `-cef-disable-gpu`, so Steam's UI renders
    on the CPU and never goes through DXMT/ANGLE. Lighter flags are tried on
    a Mac later. (Builder check; my call.)
  - `registry`: values set once, through the same validated registry
    mechanism as fixes. For example: the overlay off by default, and GPU
    web-view rendering off if that setting is in the registry. CHECK where
    Steam keeps these settings.
- `windoof steam setup`:
  1. Creates the prefix.
  2. Downloads and runs `SteamSetup.exe`.
  3. Applies `[steam]` registry values and the Windows version.
  4. Installs the profile's components.
  5. Creates the app (see 6).
- Rerunning it repairs a broken install. It never deletes the library.

**Which data follows the index and which is frozen** (hard rule 7; my call):
- `[steam].args` (start flags) are read live from the index. They change no
  prefix state, and they are the main repair lever when a Steam update
  breaks the UI.
- `[steam].registry` and `windows_version` have a `revision`, like fixes.
- The profile's component versions are pinned in `prefix.State`, like
  today's components. The profile's DLL filters are pinned at setup, and only
  `windoof upgrade steam` changes them.

### 4. Fixes by AppID (automatic, path A)

- Fix entries already have `match.steam_appid`. The lookup order becomes
  AppID, then sha256, then exe name, inside the `steam` prefix.
- "Sync" runs:
  - before Steam starts (`windoof steam open`), and
  - while Steam runs, by polling `appmanifest_*.acf` every few seconds
    (`StateFlags` bit 4 newly set means just installed).
- For every installed AppID with a fix, sync applies the **stateful** parts
  once per revision, recorded per AppID in `prefix.State`.
- **A newer fix revision is applied automatically** the next time sync runs,
  like Proton does. This was chosen by the user on 2026-11-30. It is a
  deliberate exception for the `steam` prefix to today's "pending, apply
  with upgrade" behavior.
  - Before it applies a newer revision, sync saves a backup with today's
    `prefix.Backup` scope (state and registry), so
    `windoof upgrade steam --rollback` undoes it.
  - `windoof steam list` shows what was changed last, with the AppID, the
    old and new revision, and the date.
- The stateful parts are:
  - `deps` and `registry`, as today.
  - `windows_version`, as a per-program AppDefaults value for the game's
    exe. It never changes the whole prefix.
  - `dll_overrides`, also as AppDefaults for the game's exe.
  - `gfx`, mapped to AppDefaults overrides:
    - `wined3d` sets `d3d8`/`d3d9`/`d3d10core`/`d3d11`/`dxgi` = builtin
      and stops DXMT for that exe. CHECK whether DXMT's builtin can be
      bypassed per exe. If not, `gfx = wined3d` games use path B.
    - `dxvk` (for D3D11 too) sets `d3d11`/`dxgi`/`d3d10core` = native, plus
      the DXVK DLLs in the game folder or a per-exe path. CHECK which one
      works.
- **The game's exe** comes from `appinfo.vdf`: the launch entry with
  `oslist` empty or containing `windows`, type default, lowest index. A small
  read-only binary-VDF parser lives in a new package `internal/steam`. It
  treats the file as untrusted data and never panics. If parsing fails, the
  fallback is the exes in `installdir` (peinfo, the largest PE that is not
  an uninstaller or launcher).
- **Environment variables and args** from a fix cannot be applied when Steam
  starts the game. windoof works out by itself that such a game "needs
  windoof run" (fix has `env` or `args`, or a `gfx` that AppDefaults cannot
  express), and `steam list` says "start with windoof steam run". A manual
  fix field `needs_windoof_run` can force it.
- `gfx = d3dmetal` is not supported in the `steam` prefix in this version.
  D3DMetal is not part of the profile. (My call.)
- **The user's own per-game settings** for Steam games go in
  `fixes/local/<name>.toml` with `match.steam_appid`, which is the existing
  local-fix mechanism. There is no `windoof.toml` in game folders, because
  Steam may remove it when it verifies files. (My call.)

### 5. Path B: `windoof steam run <appid|name>`

Path B **keeps the `steam` profile**. It never swaps system32 DLLs and never
uses a per-run overlay, because Steam and other games may be running in the
same prefix under the same wineserver. On top of path A it only adds
per-game env vars and args. Per-game graphics choices are AppDefaults in both
paths. (Builder check; my call.)

1. Make sure Steam is running in the `steam` prefix, started silently with
   `-silent` if it is not.
2. Look up the game (manifest + appinfo).
3. Apply all fixes, stateful and stateless, as `windoof run` does today.
4. Start the game exe directly in the `steam` prefix, with the fix env plus
   `SteamAppId`/`SteamGameId` = AppID. These are the variables Steam itself
   sets, so the game does not restart itself through Steam. This is not
   circumvention: the real Steam client runs and checks ownership.
5. Fall back to `steam.exe -applaunch <appid>` if the exe is unknown.

Name resolution matches case-insensitive substrings of the manifest `name`.
Several matches give a list. The exit code of the game is passed through,
like `windoof run` does.

### 6. The Mac app

- `~/Applications/Steam (windoof).app` is a minimal bundle:
  - `Info.plist`, an icon (extracted from steam.exe if possible, else a
    generic one), and `Contents/MacOS/launcher`.
  - The launcher is a shell script that runs
    `<path to windoof> steam open`. The windoof path is recorded at setup.
- The bundle is ad-hoc signed. It is created locally, so it has no
  quarantine.
- `windoof steam open`:
  1. Syncs.
  2. Starts Steam with the `[steam]` args.
  3. Keeps the sync watcher running until Steam exits, then stops.
  4. Holds the prefix "running" lock the whole time, so `upgrade` and `rm`
     refuse while Steam runs.
- A second click on the app while Steam runs only brings Steam to the front
  (`steam.exe` handles a second start itself). windoof does not start a
  second watcher (single-instance lock file).

### 7. Commands

| Command | Does |
|---|---|
| `windoof steam setup` | install or repair Steam, create the app |
| `windoof steam open` | sync + start Steam UI + watcher (used by the app) |
| `windoof steam list` | installed games: AppID, name, fix status, hint |
| `windoof steam run <appid\|name> [-- args]` | path B start |
| `windoof steam sync` | apply fixes for all installed games now |
| `windoof steam stop` | quit Steam (`steam.exe -shutdown`, then wineserver -k after a timeout) |

`windoof doctor` gets a "Steam" line: installed or not, app present, last
sync.

### 8. Data safety

- `windoof rm steam` keeps the existing confirm prompt and `-y`/`--yes`, but
  the prompt for the `steam` prefix says clearly that all installed Steam
  games and local saves are deleted. The meaning of `rm` does not change.
  (My call.)
- `windoof upgrade steam` keeps today's backup scope: state and registry
  files. It does not copy game folders or saves, which can be hundreds of GB.
  Saves are protected by Steam Cloud, and `upgrade` never deletes them.
  (Builder check; my call: no new recursive copy and delete code.)
- Steam's Cloud keeps working. It is the user's Steam account.

### 9. Fix entries for Steam

New optional fix fields, validated in `fixes.Validate`:
- `needs_windoof_run` (bool)
- `anticheat` (`"eac"`, `"battleye"` or `""`). This only gives a clear
  message in `list` and `run`, and windoof does not block the game.

Fix entries never run code (hard rule 8). AppDefaults keys written by
windoof are shape-checked like registry values.

## Risks

- **Steam UI breakage after a Steam update.** The fix is to change `[steam]`
  args and registry in the index, with no code change. Path B still works
  when the UI is broken, because Steam runs with `-silent`.
- **Per-exe graphics switching (`gfx` per AppID) may not fully work** with a
  builtin DXMT. Those games then need path B with the existing per-run
  backend logic.
- **Size:** a shared prefix with many games is large, so backups leave out
  `steamapps/common`.

## Left to the builder

- The binary VDF parser details. Follow the known format, versions 36–42+,
  with fuzz tests.
- The polling interval of the watcher, and how `appmanifest` changes are
  noticed.
- The icon extraction.
- The exact Steam flags and registry values to start with. They go into
  index data and are tested on a Mac.
- The `[[profile]]` schema details, kept generic.

## Must be tested by hand on a Mac (before calling it done)

- Steam installs, the UI shows (with which flags), and login works.
- A DXMT game, a DXVK (d3d9) game and a Vulkan game started from the Steam UI
  each use the right layer.
- `windoof steam run` with a DRM game works (SteamAppId set, no restart loop).
- The watcher applies a fix after an install without a Steam restart.
