# WinDoof

WinDoof is a command line tool for macOS. It runs Windows programs and games with Wine. It downloads a Wine runtime, creates a separate prefix for each program, and picks a graphics backend for you.

## Requirements

- A Mac with Apple Silicon
- macOS 26 or newer
- Rosetta 2 (needed for now, because the default runtime is an x86_64 build)
- Go, only if you build from source

## Install from source

```
make build INDEX_PUBKEY=<base64 public key>
```

This creates `dist/windoof`. Copy it to a folder in your `PATH`.

`INDEX_PUBKEY` is the ed25519 public key (base64) that checks the signature of the index. It is built into the binary. A build without it can still use a key from the environment variable `WINDOOF_INDEX_PUBKEY`; without any key, windoof cannot load the index. `make build` refuses a release build (`VERSION` other than `dev`) without `INDEX_PUBKEY`.

### Publishing the index

The index is a `.tar.gz` archive with `index.toml` and the folder `fixes/`, plus a signature file next to it.

1. Create a key pair once: `go run ./cmd/windoof-sign keygen index` (writes `index.key` and `index.pub`; existing keys are never overwritten). Keep `index.key` secret; `index.pub` holds the value for `INDEX_PUBKEY`.
2. Create the archive from a folder with `index.toml` and `fixes/`: `make index-tarball INDEX_DIR=<folder>` (writes `index.tar.gz`).
3. Sign the archive, not `index.toml`: `make sign-index SIGN_KEY=index.key` (writes `index.tar.gz.sig`).
4. Upload both files, `index.tar.gz` and `index.tar.gz.sig`, to the same place. windoof loads `<url>` and `<url>.sig`. Set the URL with `index_url` in `config.toml` or the environment variable `WINDOOF_INDEX_URL`.

## Quick start

```
windoof doctor                    # check your system
windoof setup-gptk                # import D3DMetal from the Game Porting Toolkit
windoof run Game.exe              # run a program
windoof install setup.exe --name x   # run an installer in its own prefix
windoof run x                     # start the installed app
```

## Commands

- `doctor`: check the system for what windoof needs
- `setup-gptk [path]`: import D3DMetal from a Game Porting Toolkit you provide
- `run <exe|name> [-- args...]`: start a Windows program (`--gfx`, `--prefix`, `--runtime`)
- `install [setup] --name <name>`: run a setup program in its own prefix and register the app

  GOG offline installers (`setup_<game>_<version>.exe` with `-1.bin`, `-2.bin`, ...) are Inno Setup installers. windoof does not run them in Wine. It unpacks them with `innoextract` into the prefix at `C:\GOG Games\<Title>` and registers the game's main exe from GOG's `goggame-*.info` file (if several exe files are found, it asks). Install innoextract with `brew install innoextract`. The `-N.bin` parts must be in the same folder as the setup. If innoextract is missing or too old for the installer, `install` stops before it creates the prefix. `doctor` shows whether innoextract is found. Use `--run-installer` to run the setup in Wine as before. `--exe` still wins over what was found. If a step fails after unpacking, the game folder is removed, so you can retry. An existing game folder is never overwritten. See `docs/superpowers/specs/2026-11-29-gog-innoextract-design.md`.
- `list`: list prefixes and installed apps
- `rm <name>`: remove a prefix with its apps and logs
- `shell <name> [winecfg|regedit|cmd|explorer]`: open a Wine tool in a prefix
- `kill <name>`: stop all Wine processes of a prefix
- `logs <name>`: show the newest log of a prefix
- `deps <name> <verb>...`: install dependencies into a prefix
- `upgrade <name>`: upgrade the runtime, components or fixes of a prefix, with a backup (`--rollback` restores it)
- `runtime list|install|use|rm`: manage Wine runtimes
- `fixes update`: update the index and the fix database
- `steam setup|open|list|run|sync|stop`: Windows Steam in the shared prefix `steam` (see "Steam" below)

## Notes

- Games with kernel-level anti-cheat do not work. Wine cannot load kernel drivers.
- The default runtime needs Rosetta 2. Apple plans to end Rosetta 2 support in macOS 28. After that, a runtime that does not need Rosetta is required.
- D3DMetal is never downloaded or shipped by WinDoof. You get the Game Porting Toolkit from Apple and import it with `windoof setup-gptk`.
- Prefixes are frozen. The runtime and component versions of a prefix change only when you run `windoof upgrade`.

## DXVK on KosmicKrisp

Direct3D 8 and 9 games can use DXVK on KosmicKrisp (Vulkan on Metal). This needs macOS 26 or newer on Apple Silicon. All other games keep MoltenVK. It becomes active once the KosmicKrisp release exists in the index.

To move an old prefix to the new runtime:

```sh
windoof upgrade <name> --runtime windoof-wine-cx26.3.0-6 --components
```

`windoof-wine-cx26.3.0-6` also fixes stuttering sound in 32-bit games with many sounds (for example Yuri's Revenge). Its 32-bit DirectSound mixer uses SSE2 instead of x87, which Rosetta 2 runs slowly. For the Steam prefix: `windoof upgrade steam --runtime windoof-wine-cx26.3.0-6`.

To force the old backend for one game, put this in its `windoof.toml`:

```toml
gfx = "wined3d"
```

## Steam

windoof can run the Windows Steam client in one shared prefix named `steam`. You open Steam, see your library, click "Play", and the game runs. Fixes and graphics layers are set up for you.

**Status:** this is new. It is built and tested with a fake Wine on Linux only. It has not been tested on a real Mac yet, so it is not known whether Steam's window and games work there.

### Set up

```sh
windoof steam setup
```

This creates the prefix `steam` and installs the graphics layers of the `steam` profile. It then downloads Valve's `SteamSetup.exe` (checked against the SHA-256 in the index) and installs Steam. It also creates the Mac app `~/Applications/Steam (windoof).app`, which you can put in the Dock or find with Spotlight. If `WINDOOF_HOME` is set during `setup`, the app uses the same data folder. Run `setup` again to repair Steam. It never deletes your games.

### Play

Open **Steam (windoof)** (or run `windoof steam open`). Log in, install games and click "Play", as with Steam on Linux.

You type your password and Steam Guard codes only into Steam itself. windoof never asks for them and never stores them.

### What happens by itself

- **Graphics:** the `steam` prefix uses one fixed profile for all games. Direct3D 10 and 11 go to DXMT, Direct3D 8 and 9 go to DXVK, and Vulkan goes to KosmicKrisp. Most games need no setting.
- **Fixes by AppID:** before Steam starts, and every few seconds while it runs, windoof looks at the installed games. It applies their fixes once: per-game DLL overrides and Windows version (as Wine "AppDefaults" for the game's exe), registry values and dependencies. A game that is still downloading is skipped until it is done.
- **Newer fixes:** when the index brings a newer revision of a fix, it is applied by itself, after a backup. The game's old per-game values (AppDefaults) are removed first. `windoof steam list` shows the last changes. `windoof upgrade steam --rollback` undoes the last one.
- **After a rollback:** the fix revision that the rollback undid is held back. Sync does not apply it again. When the index brings a newer revision of that fix, the hold ends and the new revision is applied. `windoof steam list` shows held fixes in the NOTE column.
- **Dependencies while Steam runs:** windoof waits for an installer of a dependency, but not for Steam. If programs still run in the prefix after the installer ended, windoof waits at most 20 seconds and then goes on.

### Commands

- `windoof steam list`: the installed games with AppID, name, fix, how to start them, and notes. Then the last fix changes. The FIX column shows `<fix id> r<applied>/<index>`: the revision that is applied for this game (`r0`: not yet) and the revision in the index. So you see when a fix is still waiting to be applied.
- `windoof steam run <appid|name> [-- args...]`: start a game directly with all windoof fixes. Steam is started in the background if it does not run. A name matches any part of the game name (case does not matter). The game's exit code is passed through. If windoof does not know the game's exe, it asks Steam to start the game (`steam.exe -applaunch <appid>`). Then the exit code is the one of `steam.exe`, not the one of the game.
- `windoof steam sync`: apply the fixes of all installed games now.
- `windoof steam stop`: quit Steam. Programs that are still running are closed after a while. It works offline: it does not load the index.

### Games that need `windoof steam run`

Steam starts games itself, so windoof cannot add environment variables or start arguments then. A game must be started with `windoof steam run` when its fix sets `env` or `args`, or sets `needs_windoof_run = true`. The START column of `windoof steam list` says `windoof steam run` for these games.

`gfx` never needs `windoof steam run`. The components of the `steam` profile are always in place, KosmicKrisp too, so `gfx = "vulkan"` works when Steam starts the game. `wined3d` and `dxvk` become per-game DLL overrides. `windoof steam run` does not choose another backend either: it always uses the `steam` profile and ignores `gfx`.

`gfx = "d3dmetal"` is not supported in the `steam` prefix. The game runs with the `steam` profile. `windoof steam list` says so in the NOTE column, and `windoof steam sync` and `windoof steam run` print a warning.

A fix's `windows_version` is set per game (AppDefaults) by sync. `windoof run --prefix steam <exe>` never changes the Windows version of the whole Steam prefix; it prints a warning instead.

### Anti-cheat

Games with EasyAntiCheat or BattlEye almost never run under Wine on macOS. A fix can mark them with `anticheat = "eac"` or `"battleye"`. `list` and `run` then show a note. windoof does not block these games.

### Your own fixes for Steam games

Put a fix in `fixes/local/<name>.toml` in the data directory and match the game by its AppID:

```toml
id = "my-steam-game"
revision = 1

[match]
steam_appid = 123456

[settings]
gfx = "wined3d"
```

Do not put a `windoof.toml` into a game folder: Steam may remove it when it checks the game files.

### Files in game folders

windoof can put verified files into a Steam game folder. The first user is Red Alert 2 and Yuri's Revenge (AppID 2229850). Its fix puts the component `cnc-ddraw-ra2` (`ddraw.dll` and `ddraw.ini`) into the game folder. This needs windoof 0.7.0 or newer. For clean sound it also needs the runtime `windoof-wine-cx26.3.0-6`: `windoof upgrade steam --runtime windoof-wine-cx26.3.0-6`.

- **Backup:** Steam's original file is saved in the Steam prefix under `.windoof-gamefiles/<appid>/`. It is put back when the fix no longer needs the file.
- **Verify integrity or a game update:** Steam may remove or replace windoof's file. The next sync (`windoof steam sync`, or the automatic one) puts windoof's file back.
- **Your own change:** a file that you changed yourself is left alone. `windoof steam list` shows a note. Delete the file to get windoof's version back with the next sync.
- **While Steam works:** nothing happens while Steam updates or verifies the game.
- **Symlinks:** a game folder that is a symlink is followed. A symlink at the target file, or in a sub-folder, that leads out of the game folder is refused.
- **Fixes for a newer windoof:** a fix can need a newer windoof than yours. It is skipped with a note ("update windoof").

### Updates and removing

- `windoof upgrade steam` keeps the usual backup (state and registry files). It also takes the `steam` profile again from the index. Game folders and saves are not copied. Steam Cloud keeps your cloud saves.
- `windoof upgrade steam --fixes` is refused. Use `windoof steam sync`.
- `windoof rm steam` deletes Steam with **all** installed Steam games and their local saves. It asks first (or use `-y`). It also removes `~/Applications/Steam (windoof).app`, but only if windoof created it.
- `windoof doctor` shows whether Steam is set up. Steam is optional: without a Steam prefix the check is OK. It warns only about a Steam setup that is broken or not complete, or whose graphics profile is older than the index (see below).

### The black Steam window

Steam's browser part (`steamwebhelper.exe`) used to show a black window. windoof fixes this with a small DLL (`steam-webhelper`, a `winmm.dll` proxy). It is used only for Steam's browser process and only adds the flag `--in-process-gpu` there. Steam's own files are not changed. A `steam` prefix made before this fix does not get the DLL by itself, because prefixes are frozen. `windoof steam open` and `windoof steam run` then print a hint, and `windoof doctor` warns. Run `windoof upgrade steam` once to add it.

## Configuration

Put a `windoof.toml` next to the `.exe` (for an installed app: in `prefixes/<name>/`) to change the settings of one program. All keys are optional.

```toml
gfx = "dxvk"                      # auto, d3dmetal, dxmt, dxvk, wined3d or vulkan
windows_version = "win10"
args = ["-windowed"]
deps = ["vcrun2022"]

[env]
DXVK_HUD = "fps"

[dll_overrides]
d3d9 = "native,builtin"
```

Your own files (`windoof.toml` and the `[defaults]` table in `config.toml`) can set any `env` and `dll_overrides` values. An unknown `gfx` value is an error. `deps` are installed once into the prefix, and `windows_version` is set when it differs from the version the prefix has now.

Limits apply only to fix entries from the index (not to your own entries in `fixes/local/`): there, `env` only accepts allowed names, and `dll_overrides` only accepts `native`, `builtin`, `native,builtin`, `builtin,native` and `disabled`.

A fix entry is a TOML file in the fix database. You can add your own in `fixes/local/` in the data directory. It matches a program and sets its settings:

```toml
id = "my-game"
revision = 1
notes = "Needs dxvk."

[match]
exe = "game.exe"          # or: sha256 = ["..."], product = "...", steam_appid = 123

[settings]
gfx = "dxvk"

[[registry]]
key = 'HKEY_CURRENT_USER\Software\MyGame'
name = "Mode"
type = "REG_DWORD"
value = "1"
```

## Data directory

WinDoof keeps everything in `~/Library/Application Support/windoof/`. Set the environment variable `WINDOOF_HOME` to use another folder.

## License

AGPL-3.0-or-later. See `LICENSE`.
