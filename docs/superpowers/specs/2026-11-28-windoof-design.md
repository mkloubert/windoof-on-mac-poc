# windoof – Design

**Date:** 2026-11-28
**Status:** Draft, awaiting approval

## 1. Intent and Why

`windoof` is a command-line tool written in Go. It starts Windows games and apps on current macOS (Apple Silicon) with as little effort as possible. It follows the spirit of Valve's Proton and `umu-launcher`: one command (`windoof run MyApp.exe`) hides the runtime download, the prefix setup, the choice of graphics backend and the per-game fixes.

Background: Whisky was discontinued in April 2025, CrossOver costs money, and Sikarugir is built around a GUI. There is no slim, scriptable CLI that ties together the available open-source parts (Wine builds, DXMT, DXVK, KosmicKrisp) and Apple's D3DMetal.

Proton's quality comes from three things: a well-kept Wine build, graphics translation layers that match automatically, and a database of fixes per game. `windoof` takes over roles 2 and 3 itself. For role 1 it first uses builds from third parties, through a replaceable runtime abstraction.

## 2. Goals, Non-Goals, Anti-Goals

**Goals**
- Games first, then as many Windows apps as possible.
- Phase 1: start a loose `.exe` from any folder; run installers and start installed programs by name.
- Phase 2 (later): run the Windows Steam client and start games through it.
- First start without prior knowledge: missing runtimes and components are downloaded automatically.
- Automatic graphics backend choice that the user can override.
- Fix database per game/app, updatable and locally overridable.
- The runtime (Wine build) can be replaced, so that custom or ARM64/FEX builds can be used later without changing the CLI.

**Non-Goals**
- A security sandbox. Isolation only means: one Wine prefix per app, and no writing to system locations on the Mac except the windoof data folder.
- Custom Wine builds (possible later as an extra runtime source, not part of this design).
- Intel Macs, macOS < 26.
- A GUI.
- Games with kernel-level anti-cheat (EAC/BattlEye in kernel mode, Vanguard, etc.). This is not technically possible.

**Anti-Goals** (would be a failure, even if it works technically)
- The user must know Wine internals (WINEPREFIX, DLL overrides, environment variables) to start a typical game.
- `windoof` ships D3DMetal or other Apple binaries itself (license violation).
- An update of windoof or of the runtime makes existing prefixes or save games unusable.

## 3. Constraints (as of Nov. 2026)

- **Platform:** Apple Silicon, macOS 26+. KosmicKrisp (Vulkan 1.4 on Metal) needs Metal 4, so macOS 26.
- **Rosetta 2:** Wine builds for macOS are x86-64 today and need Rosetta 2. From macOS 28 (2027), Apple will provide Rosetta only in a limited way. CodeWeavers is working on ARM64 builds with a macOS version of FEX (preview, macOS 26.5+). So the runtime abstraction is required, and `windoof doctor` checks Rosetta.
- **Wine:** Wine 11 (Jan. 2026) fully supports the new WoW64 mode. 32-bit programs run in 64-bit prefixes. Prefixes are created in the new WoW64 mode if the runtime supports it (a capability in the runtime manifest, see 6.6). Otherwise they are created in the classic 64/32-bit mode of the runtime. *(Claude's decision)*
- **D3DMetal (Apple GPTK):** Closed source. Redistribution is only allowed in a limited way. windoof does not download it from third parties. It takes it from a GPTK installation that the user installed, or from a GPTK image that the user downloaded.
- **DXMT:** Open source, D3D10/11 → Metal.
- **DXVK + KosmicKrisp:** D3D8/9/10/11 → Vulkan → Metal. Khronos has deprecated MoltenVK. KosmicKrisp is the standard on Apple Silicon.
- **Runtime source in phase 1:** ready-made Mac Wine builds from Gcenx (`wine-crossover`, built from CrossOver source code, or `macOS_Wine_builds`), through GitHub releases.

## 4. Approaches

| Approach | Description | Pros | Cons |
|---|---|---|---|
| **A – Orchestrator (chosen)** | windoof downloads ready-made Wine builds and graphics layers and manages them as versioned runtimes; its own logic: prefixes, backend choice, fix DB, CLI | quick to use, pure Go project | depends on third-party builds; Rosetta for now |
| B – own Wine builds | in addition, its own CI pipeline for Wine from CrossOver source code, later ARM64/FEX | full control, own patches | full-time maintenance effort; the ARM64 path depends on the macOS FEX, which is not released yet |
| C – remote-control CrossOver | CLI through `cxbottle`/`cxstart` | best compatibility today | costs money, not standalone |
| (rejected) Windows VM | Virtualization.framework | real isolation | no usable DirectX acceleration |

**Decision of the user:** Approach A with a replaceable runtime. Approach B stays possible as a future runtime source.

## 5. Set by the User

- Name `windoof`, language Go, CLI.
- Focus on games, plus as many apps as possible.
- A sandbox in the security sense is not needed.
- Loose `.exe` first, Steam later.
- Approach A with a replaceable runtime.
- Command set and basic model as outlined in section 6 (confirmed by the user).

## 6. Design

### 6.1 Commands

```
windoof run <exe|name> [--gfx auto|d3dmetal|dxmt|dxvk|wined3d] [--prefix <name>] [--runtime <id>] [-- args…]
windoof install <setup.exe> --name <name>
windoof list
windoof deps <name> <verb>…            # vcrun2022, dotnet48, d3dx9, corefonts, …
windoof shell <name> [winecfg|regedit|cmd|explorer]
windoof kill <name>                    # wineserver -k
windoof rm <name>
windoof doctor
windoof runtime list|install <id>|use <id>|rm <id>
windoof fixes update
windoof logs <name>
# Phase 2:
windoof steam install
windoof steam run <appid>
```

All output, code and documentation are in simple English. Message strings live in one place so translations can be added later.

### 6.2 `windoof run` – Flow

1. Resolve the target: if the argument is a path to an existing `.exe`/`.msi`/`.bat`, use it directly. Otherwise treat it as the name of an entry in the app register (6.4).
2. Choose the prefix:
   - loose `.exe` → automatic prefix, name = `<foldername>-<short hash of the absolute folder path>`.
   - named entry → its prefix.
   - `--prefix` overrides.
3. Merge the configuration (low → high): built-in defaults → global user config (`config.toml`, general defaults only) → fix DB entry → app override (`windoof.toml` in the folder of the loose `.exe`, or `prefixes/<name>/windoof.toml` for installed apps) → CLI flags. *(Claude's decision: title-specific knowledge beats global defaults; the user overrides per app.)*
4. Make sure the runtime is present (download + checksum if needed).
5. Make sure the prefix exists (on creation: `wineboot --init`, Windows version 10, WoW64).
6. Choose the graphics backend (6.5) and put the matching DLLs/overrides into the prefix or the environment.
7. Apply the fix instructions, split by kind (see 6.11). Stateless ones (`gfx`, `env`, `dll_overrides`, `args`) at every start. Stateful ones (`registry`, `deps`, `windows_version`) only once, then recorded in `prefix.json`.
8. Start with the working directory = the folder of the `.exe`. stdout/stderr go to a log file, and also to the terminal on request (`-v`). windoof waits until the process ends and passes on its exit code.

### 6.3 Data Layout

```
~/Library/Application Support/windoof/
  config.toml                 # global settings (default runtime, language, …)
  runtimes/<id>/              # unpacked runtimes + runtime.json (manifest)
  components/<name>/<ver>/    # DXMT, DXVK, KosmicKrisp, D3DMetal (taken over from the user)
  prefixes/<name>/            # Wine prefixes + prefix.json (runtime ID, applied fixes/component versions)
  apps.json                   # app register (name → prefix, path of the exe in the prefix)
  fixes/                      # clone/cache of the fix database + local/ for own overrides
  cache/                      # downloads
  logs/<name>/
```

A prefix remembers which runtime ID it was created with. The runtime of an existing prefix changes only explicitly (`--runtime`, or `windoof runtime use` for new prefixes). Existing prefixes are never migrated silently (anti-goal: save games).

### 6.4 `install` and the App Register

`windoof install setup.exe --name X` creates the named prefix X, runs the installer, and then finds the main exe that was started. Method: compare the Start menu shortcuts (`.lnk`) in the prefix before and after the installation. If there is exactly one new shortcut, its target is registered. If there are several, windoof asks interactively. If there are none, it asks for a path. The entry can also be set by hand with `windoof install --name X --exe 'C:\…\game.exe'`.

Inno Setup installers (for example GOG offline installers) are not run in Wine by default. windoof unpacks them with `innoextract` into `drive_c/GOG Games/<Title>` and registers the main exe from `goggame-*.info`. See `2026-11-29-gog-innoextract-design.md` in this folder. `--run-installer` keeps the old way (run the setup in Wine).

### 6.5 Graphics Backend Choice

Automatic (`--gfx auto`), by analyzing the PE import table of the exe with Go `debug/pe`:

| Import found | Backend |
|---|---|
| `d3d12.dll` | D3DMetal (if present, otherwise a hint + abort with an explanation) |
| `d3d11.dll`, `d3d10*.dll`, `dxgi.dll` | DXMT |
| `d3d9.dll`, `d3d8.dll`, `ddraw.dll` | DXVK over KosmicKrisp (d3d9/d3d8); ddraw → wined3d |
| `vulkan-1.dll` | KosmicKrisp directly |
| `opengl32.dll` / none of these | wined3d (Wine default) |

Many games load DirectX dynamically or through a launcher exe. So a fix DB entry or `windoof.toml` takes priority over detection. Detection also checks DLLs in the same folder as the exe (for example, Unreal/Unity subfolders are left to the builder). The decision and its reason are shown at start.

### 6.6 Runtime Abstraction

**Reference runtime:** Version 1 has exactly one default runtime that it is tested against: the CrossOver-based Gcenx build (`wine-crossover`). The reason is that D3DMetal works in practice only with a Wine derived from CrossOver/GPTK. Other runtimes are possible, but "best effort". *(Claude's decision)*

**Capabilities:** Each runtime describes in `runtime.json` what it can do: Wine base version, `wow64_new` (yes/no), supported backends (`d3dmetal`, `dxmt` with a version range, `dxvk`, `wined3d`), architecture, requirements (Rosetta, minimum macOS version). The backend choice (6.5) and `doctor` (6.10) only consider what the chosen runtime supports. If a wanted backend does not fit, windoof falls back to the next best one and tells the user. For the Gcenx builds, windoof keeps this data itself in the index (6.12). *(Claude's decision)*

Go interface (sketch):

```go
type Runtime interface {
    ID() string                         // e.g. "gcenx-wine-crossover-25.1"
    Arch() Arch                         // x86_64 (Rosetta) | arm64
    Requirements() []Requirement        // e.g. Rosetta, minimum macOS version
    Capabilities() Capabilities         // wow64_new, backends, Wine base version
    Wine(prefix Prefix) *exec.Cmd       // paths to wine, wineserver, wineboot
    Env(prefix Prefix) []string
}

type Source interface {                 // where runtimes come from
    Available(ctx) ([]Release, error)
    Fetch(ctx, Release, dest string) error
}
```

Version 1 contains one source, `gcenx` (GitHub releases). More sources (own builds, CrossOver ARM64 source builds, local path `--runtime path:/…`) are added as new Source implementations. A local-path source is part of version 1, so that any Wine build can be tried.

### 6.7 Components (Graphics Layers)

- DXMT, DXVK: from their GitHub releases, versioned under `components/`.
- KosmicKrisp: from the LunarG Vulkan SDK or a Mesa release (the exact source is left to the builder; a Mesa release is preferred if it is available as a ready-made binary).
- D3DMetal: `windoof doctor`/`windoof setup-gptk` finds an existing GPTK installation, or a GPTK `.dmg` that the user downloaded, and copies `D3DMetal.framework` + related DLLs into the components folder. windoof never downloads D3DMetal itself.

### 6.8 Fix Database

- It lives in the index repo (6.12), one TOML file per title.
- Matching is done by: SHA-256 of the exe, exe file name + product name from the PE version info, later the Steam AppID.
- Content (declarative): `gfx`, `env`, `dll_overrides`, `registry`, `deps`, `args`, `windows_version`, `notes`, `known_broken`.
- No arbitrary scripts (unlike protonfixes, which run Python code). Only declarative instructions. Reason: entries from a foreign source must not run code.
- Security: `env` only through an allowlist. Forbidden are, among others, `DYLD_*`, `LD_*`, `WINEDLLPATH`, `WINEPREFIX`, `PATH`. `dll_overrides` only as a mode (`native`, `builtin`, `native,builtin`, `disabled`), no paths. An invalid entry is skipped with a warning, not applied partly. *(Claude's decision)*
- `windoof fixes update` fetches the newest version. In addition, there is an automatic check at most once a day on `run`. Local overrides in `fixes/local/` take priority.
- Filling the database with entries is a separate, ongoing task. Version 1 brings the format, the loader and a handful of example entries.

### 6.9 `deps`

A built-in, declarative subset of the winetricks verbs (download URL, checksum, install method). Version 1: `vcrun2015-2022`, `dotnet48`, `d3dx9`, `d3dcompiler_47`, `corefonts`, `xact`. If a verb is missing, windoof may fall back to an installed `winetricks` (whether to ship it is left to the builder).

### 6.10 `doctor`

Checks and explains: macOS version, Apple Silicon, Rosetta installed (with the install command), available runtimes/components, D3DMetal availability, Gatekeeper quarantine attributes on runtimes (windoof removes `com.apple.quarantine` itself on its own downloads), free disk space.

### 6.11 Existing Prefixes and Updates

Rule: a prefix is **frozen** after it is created. Nothing changes silently. *(Claude's decision, follows from the anti-goal on save games)*

- The runtime and component versions (DXMT, DXVK, KosmicKrisp, D3DMetal) are recorded in `prefix.json` at creation and stay fixed. New versions reach only new prefixes.
- `windoof upgrade <name> [--runtime <id>] [--components]` updates a prefix explicitly. Before that, windoof makes a backup of `prefix.json`, `system.reg`/`user.reg` and the replaced DLLs, so that `windoof upgrade <name> --rollback` can go back. The game data in `drive_c` is not copied.
- Stateless fix fields always apply in the current fix DB version. So an improved fix configuration takes effect at the next start.
- Stateful fix fields are recorded per fix entry with a revision number in `prefix.json`. If the fix DB has a newer revision, `run` reports it and suggests `windoof upgrade <name> --fixes`. Nothing is applied automatically.

### 6.12 Index Repo, Manifests and Checksums

A repo `windoof-index`, kept by the project, contains: runtime manifests (URL, SHA-256, capabilities), component manifests (DXMT, DXVK, KosmicKrisp: URL, SHA-256), deps verbs (URL, SHA-256) and the fix database. *(Claude's decision)*

- windoof downloads **only what is in the index with a checksum**. New runtime or component versions need an index update, but no new windoof version.
- The index is downloaded as a tarball over HTTPS from GitHub releases or the archive endpoint (no `git` needed, so no Xcode Command Line Tools). On every fetch, the signature of the tarball is checked. The public key is compiled into windoof (the method, for example minisign/ed25519, is left to the builder).
- Exception: the local-path source (`--runtime path:/…`) and `fixes/local/` bypass the index on purpose.
- `windoof fixes update` updates the whole index.

### 6.13 Phase 2 – Steam (outline only)

One shared, permanent prefix `steam`. `windoof steam install` downloads and installs the Windows Steam client. `windoof steam run <appid>` starts `steam.exe -applaunch <appid>`. The fix DB is matched by AppID, and the graphics backend by the installed game exe in `steamapps/common/…`. A detailed design will follow in a separate document.

## 7. Left to the Builder

- Package structure of the Go project, CLI library (for example cobra), logging, progress display.
- Concrete download URLs/release choice for the Gcenx builds and components.
- Exact TOML schema of the fix DB and of `windoof.toml` (within the fields from 6.8).
- Test strategy. Integration tests need a real Mac (Apple Silicon). Unit tests for config merge, PE analysis and prefix naming run anywhere.
- Distribution of windoof itself (Homebrew tap, signed binary).
- Multi-language output.

## 8. License

WinDoof is licensed under the GNU Affero General Public License v3.0 or later (see `LICENSE`). Every own source file starts with the header from `LICENSE-HEADER.txt`.
