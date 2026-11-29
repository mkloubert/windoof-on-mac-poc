# DXVK over KosmicKrisp: design

Status: approach A chosen in chat on 2026-11-29. Extends spec section 6.5
(graphics backends) of `2026-11-28-windoof-design.md`.

## Intent

Direct3D 9 and 8 games (and native Vulkan games) need a fast path on Apple
Silicon. Direct3D 10/11 already go through DXMT. DXVK turns D3D8/9 (and
10/11) into Vulkan. Today the only Vulkan driver in our runtime is MoltenVK,
and DXVK does not run on it. KosmicKrisp is Mesa's Vulkan driver on Metal 4,
with Vulkan 1.4 conformance. DXVK on KosmicKrisp is the path the spec already
plans (`backend.Components`: dxvk = dxvk + kosmickrisp, vulkan = kosmickrisp).

## Goals

- `windoof run old_game.exe`: a d3d9/d3d8 import selects the `dxvk` backend,
  and the game runs on DXVK + KosmicKrisp, without any flag.
- `--gfx vulkan` (and auto-detection of `vulkan-1.dll`) runs native Vulkan
  games on KosmicKrisp.
- MoltenVK stays the Vulkan driver for every other backend. Nothing changes
  for DXMT or wined3d games.
- All binaries come from our own, reproducible builds with pinned sources
  (like windoof-wine). No third-party binary blobs.

## Non-goals

- D3D10/11 through DXVK by default. DXMT stays the default for them.
  `--gfx dxvk` may still be used to try.
- Intel Macs and macOS older than 26. KosmicKrisp needs Metal 4.
- Patching DXVK itself. If a game needs DXVK changes, that is a later topic.

## Anti-goals

- Never switch the Vulkan driver for the whole runtime. Never replace
  `libMoltenVK.dylib`.
- Never download a KosmicKrisp or loader binary that the signed index does not
  list with a SHA-256.

## Approaches considered

- **A: Vulkan loader + KosmicKrisp as an index component (chosen).**
  - We build the Khronos Vulkan loader and Mesa KosmicKrisp as x86_64
    (Rosetta) in a new windoof-wine workflow, pinned and with our patches.
  - windoof selects them per run through environment variables.
- **B: a third-party KosmicKrisp build that replaces libMoltenVK in the
  overlay.** Rejected: it depends on a foreign binary, and it switches all
  Vulkan.
- **C: wait for upstream and use wined3d for d3d9.** Rejected for now. It
  stays the fallback.

## Key finding: no Wine rebuild needed

CrossOver's `dlls/win32u/vulkan.c` (CW HACK 25909) loads the host Vulkan
library from `CX_LIBVULKAN` instead of the built-in `SONAME_LIBVULKAN`
(MoltenVK). It does this only while `CX_ACTIVE_GRAPHICS_BACKEND=wined3d` is
set. In the 26.3.0 sources, the only other reader of that variable is a
d3dmetal-only branch in `d3dkmt.c`, so setting it to `wined3d` has no other
effect.

So a component can point Wine at a bundled loader, and the loader at the
KosmicKrisp ICD:
- `CX_LIBVULKAN = {dir}/lib/libvulkan.1.dylib`
- `CX_ACTIVE_GRAPHICS_BACKEND = wined3d`
- `VK_DRIVER_FILES = {dir}/share/vulkan/icd.d/kosmickrisp_icd.json`

windoof already expands `{dir}` in component `env` (`component.ExpandEnv`).
The runtime keeps MoltenVK for every run that does not use this component.

## Design

### 1. Building KosmicKrisp (repo windoof-wine)

- New script `scripts/build-kosmickrisp.sh OUT_DIR`. It runs under
  `arch -x86_64` like `build.sh`, and builds:
  - Khronos **Vulkan-Loader** `vulkan-sdk-1.4.363.0` with CMake, x86_64. The
    result is `lib/libvulkan.1.dylib`, with `@rpath` install names.
  - **Mesa 26.3.1** (the newest stable at the time of writing) with
    `-Dplatforms=macos -Dvulkan-drivers=kosmickrisp -Dgallium-drivers=` and
    no other drivers. The result is `lib/libvulkan_kosmickrisp.dylib` and an
    ICD JSON with a relative `library_path`.
  - Build deps as needed (for example SPIRV-Tools, SPIRV-Headers, or a
    Python venv with mako and pyyaml), all pinned and built as x86_64 where
    they are linked. No Homebrew libraries end up in the result (same rule
    as `relocate-libs.sh`).
- Mesa patches live in `patches/mesa/*.patch` and are applied in name order.
  The build stops if one does not apply. They start with:
  - `fillModeNonSolid`: without it, DXVK 3.x creates no adapter. Take it from
    an existing project, check its license (Mesa is MIT), and note its source.
  - Memory budget under Rosetta: x86_64 processes see 4 KiB pages, so the
    budget would be a quarter of the real value.
  - Keep a patch out when Mesa 26.3.1 already has the fix. The builder
    checks this first.
- New workflow `.github/workflows/kosmickrisp.yml` (manual, self-hosted or
  `macos-15-intel`). It runs the script and then `scripts/verify-kosmickrisp.sh`,
  then publishes `windoof-kosmickrisp-<version>-x86_64.tar.xz` plus `.sha256`
  as a release (tag e.g. `kk26.3.1-1`).
- `verify-kosmickrisp.sh`:
  1. Self-contained: no Homebrew or absolute paths (the same check as
     `verify.sh`).
  2. `vulkaninfo --summary` (from the loader build, x86_64) with
     `VK_DRIVER_FILES` set to the ICD finds the KosmicKrisp device. On a
     runner without a GPU session this may be skipped with a clear note.
  3. The features DXVK needs are reported, at least `fillModeNonSolid`. The
     check is a small C program that compiles at verify time, like the
     GStreamer check.

### 2. windoof index (data only)

- New component:

  ```toml
  [[component]]
  name = "kosmickrisp"
  version = "kk26.3.1-1"
  source = "url"
  url = ".../windoof-kosmickrisp-kk26.3.1-1-x86_64.tar.xz"
  sha256 = "..."
  root = "kosmickrisp"
  default = true
  env = { CX_LIBVULKAN = "{dir}/lib/libvulkan.1.dylib", CX_ACTIVE_GRAPHICS_BACKEND = "wined3d", VK_DRIVER_FILES = "{dir}/share/vulkan/icd.d/kosmickrisp_icd.json" }
  ```

- In the runtime manifest, the windoof-wine runtime's `backends` gains `"dxvk"`
  and `"vulkan"`. This is a new index version.
- DXVK stays the existing `dxvk` component (3.2). If 3.2 fails where 3.1.1
  works (the version others tested), pin 3.1.1.

### 3. windoof code (small, only if needed)

- `backend.Components` already maps dxvk and vulkan to kosmickrisp. Check
  that the component's `env` reaches `wine.Env.Extra` for both backends, and
  that `wine.Env` strips inherited `VK_*`/`CX_*` from the user's shell, so
  that only the component sets them. Add tests with the fake runtime: env
  set for dxvk and vulkan, and not set for dxmt or wined3d.
- `doctor`: if the default runtime supports dxvk, show whether the
  kosmickrisp component is installed (OK or Warn).
- Fallback: if the kosmickrisp component is not available, the existing
  chain falls back to wined3d (already in `backend.Choose`).

### 4. Testing on a real Mac (by hand)

- `windoof run` on a d3d9 game (for example an old Source game or a GOG
  classic). The backend line says dxvk, and the log shows KosmicKrisp as the
  Vulkan device (`DXVK_LOG_LEVEL=info`).
- A DXMT game still uses MoltenVK, and nothing changes for it.
- `--gfx wined3d` on the same d3d9 game, to compare.

## Risks

- KosmicKrisp under Rosetta (x86_64) is not the main target of upstream. Others
  run it and report it works, with the memory-budget patch.
- Missing `geometryShader` and transform feedback can break single games.
  The user then falls back to wined3d per game with a fix entry or
  `windoof.toml`.
- Building Mesa as x86_64 may need build deps beyond what is listed above.
  The builder will find out and pin them.

## Left to the builder

- The exact Mesa meson options and build deps, and whether each patch is
  still needed on 26.3.1.
- The names in the result archive, as long as the component `env` paths
  match.
- The C feature check in verify.
