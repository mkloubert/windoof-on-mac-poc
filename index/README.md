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
