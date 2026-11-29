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

## Notes

- Games with kernel-level anti-cheat do not work. Wine cannot load kernel drivers.
- The default runtime needs Rosetta 2. Apple plans to end Rosetta 2 support in macOS 28. After that, a runtime that does not need Rosetta is required.
- D3DMetal is never downloaded or shipped by WinDoof. You get the Game Porting Toolkit from Apple and import it with `windoof setup-gptk`.
- Prefixes are frozen. The runtime and component versions of a prefix change only when you run `windoof upgrade`.

## DXVK on KosmicKrisp

Direct3D 8 and 9 games can use DXVK on KosmicKrisp (Vulkan on Metal). This needs macOS 26 or newer on Apple Silicon. All other games keep MoltenVK. It becomes active once the KosmicKrisp release exists in the index.

To move an old prefix to the new runtime:

```sh
windoof upgrade <name> --runtime windoof-wine-cx26.3.0-5-vk --components
```

To force the old backend for one game, put this in its `windoof.toml`:

```toml
gfx = "wined3d"
```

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
