# WinDoof index (source)

This folder is the source of the signed index that `windoof` downloads.
It lists what windoof may download (Wine runtimes, graphics layers,
dependencies), from where, and with which SHA-256. It also holds the fix
entries (`fixes/*.toml`).

## Publish a new index

1. Edit `index.toml` or `fixes/*.toml`. Raise `version` in `index.toml`.
2. For every new download, take the SHA-256 from the release page, or run
   `shasum -a 256 <file>`.
3. Pack and sign (from the repo root):

   ```sh
   make index-tarball
   make sign-index SIGN_KEY=~/.windoof-keys/windoof.key
   ```

4. Create a new release in https://github.com/mkloubert/windoof-index and
   upload `index.tar.gz` and `index.tar.gz.sig`.

windoof checks the signature with the public key built into it
(`make build INDEX_PUBKEY=...`). A wrong or missing signature is rejected.

## Current state (version 1)

- Runtime: Gcenx wine-devel 11.21 (x86_64, needs Rosetta 2, new WoW64).
- Backends offered: `wined3d`, and `dxmt` (DXMT v0.80 for Direct3D 10/11).
- `dxvk` is listed but not offered yet. It needs KosmicKrisp, which has no
  plain download yet (it ships inside the LunarG Vulkan SDK installer).
- `d3dmetal` is never in the index. Use a Game Porting Toolkit Wine via
  `--runtime path:...` together with `windoof setup-gptk`.
- Deps: `vcrun2022`. Other verbs fall back to winetricks, if it is installed.

Not yet tested on a real Mac: the DXMT file mapping into the runtime overlay.

## Dependency entries (`[[dep]]`)

Several entries with the same `verb` run in order. Each one downloads `url`
(checked against `sha256`) and then:

- `kind = "msi"`: runs `msiexec /i <file> /qn`.
- `kind = "exe"`: runs the file with `args`.
- `extract = true` + `run`: unpacks a zip/tar archive and runs `run` (a path
  inside the archive) with `args`.
- `unpack_args` + `run`: for self-extracting installers such as Microsoft's
  DirectX redistributable. The file first runs with `unpack_args`, where
  `{dir}` becomes the unpack folder (a Windows path), then `run` (relative to
  that folder) runs with `args`. Example: verb `d3dx9`.

## Files from the runtime (`prefix_from_runtime`)

A `[[component]]` can copy files of the Wine runtime into the prefix. This
is for proxy DLLs that must call Wine's own DLL under another name:

```toml
prefix_from_runtime = [ { from = "lib/wine/x86_64-windows/winmm.dll", to = "x86_64/winmm_orig.dll" } ]
```

- `from` is relative to the base runtime folder (not the overlay). No `..`,
  no absolute path, no backslash.
- `to` is `x86_64/<name>.dll` (goes to `system32`) or `i386/<name>.dll`
  (goes to `syswow64`). The name must not be a `prefix_dlls` name of the same
  component for the same arch.
- The copy is made on every run, so it follows the runtime. A missing `from`
  file stops the run with an error.
- When a run does not use the component, each copy is removed, but only if
  it is still byte-identical to the runtime file.
- Profile filters (`prefix_dlls` in a `[[profile]]`) do not apply to these
  files: they are always copied while the component is used.

## Graphics profiles (`[[profile]]`)

A profile is a named set of graphics components that are used together,
with optional filters per component. The Steam prefix uses the profile
`steam` (since version 10; `steam-webhelper` was added in version 11):

```toml
[[profile]]
name = "steam"
components = ["dxmt", "dxvk", "kosmickrisp", "steam-webhelper"]
dxvk = { prefix_dlls = ["d3d8.dll", "d3d9.dll"], overrides = ["d3d8", "d3d9"] }
```

- Every name in `components` must be a `[[component]]` of the index with a
  `default = true` entry.
- A filter is a table named after a component. `prefix_dlls` (base names)
  and `overrides` limit what of that component is used. Without a filter,
  all of its DLLs and overrides are used.
- A prefix pins the profile when it is set up. A changed profile in a later
  index only reaches it with `windoof upgrade steam`.
- `steam-webhelper` (from `windoof-wine/steamfix`, release `whfix-1`) is a
  `winmm.dll` proxy that adds `--in-process-gpu` to Steam's browser, so
  Steam's window is drawn on macOS. It is turned on only for
  `steamwebhelper.exe` by the AppDefaults value in `[steam].registry`
  (revision 2).

## Steam (`[steam]`)

One table that says how Windows Steam is installed and started:

- `setup_url`, `setup_sha256`: Valve's `SteamSetup.exe`. Valve changes this
  file sometimes; then `windoof steam setup` stops with a hash error until
  the SHA-256 here is updated.
- `setup_args`: the installer args (`["/S"]` is a silent install).
- `windows_version`: the Windows version of the Steam prefix (`win11`).
- `args`: the Steam start flags. They are read live from the index (no
  revision), so a Steam update that breaks the Steam window can be fixed
  here without a new windoof.
- `registry`: values set once in the Steam prefix, checked like the registry
  values of fixes (empty for now).
- `revision`: raise it when `registry` or `windows_version` change. A newer
  revision is applied by itself, after a backup.

Fix entries for Steam games match by `[match] steam_appid`. Two more fields
help with them: `needs_windoof_run = true` (start only with
`windoof steam run`) and `anticheat = "eac"` or `"battleye"` (a note only).

## Files for game folders (`game_files`)

Some games need a file next to their exe (for example a `ddraw.dll`). Two
parts work together:

- A component lists `game_files = [ { from = "...", to = "..." } ]`.
  - `from` is a relative path inside the component (after `root`), `to` is a
    relative path inside the game folder. No `..`, no absolute paths.
  - `to` must be unique in the list, case does not matter.
  - Such a component must not have `default = true`. It is used only by fixes.
- A fix lists `[game_files] components = [ { name = "...", version = "..." } ]`.
  - The fix needs `[match] steam_appid`.
  - The version is exact. A new component version reaches users only with a
    new revision of the fix.

Rules for index authors:

- Never change the case of a `to` in a later revision.
- To retire a fix with game files, first publish a revision without
  `[game_files]`. Windoof then puts Steam's originals back. If you only remove
  the fix file, the files stay in the game folder.

## Fixes for newer windoof (`min_windoof`, `fixes/gated/`)

A fix can set `min_windoof = "0.7.0"`. An older windoof skips it and shows a
note ("update windoof"). It is not an error.

Fixes with a field that old windoof does not know (like `[game_files]`) go into
`fixes/gated/`. Every fix there must have `min_windoof`. Old windoof versions
do not read `fixes/gated/`, so they never see these fixes.
