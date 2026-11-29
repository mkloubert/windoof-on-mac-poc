# DXVK over KosmicKrisp: design

Status: approach A chosen in chat on 2026-11-29. Updated the same day after
the builder check and a source check (see "Decisions after review"). Extends spec section 6.5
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
  - **Mesa main, pinned commit `681b4df9a55dd94315f87011ea9a6ec27d3a96bb`**
    (2026-11-29, 27.0.0-devel), fetched with git at that exact commit. It is
    not 26.3.1, because only main has real geometry shaders in KosmicKrisp
    (`.geometryShader = true` in `kk_physical_device.c`), and DXVK needs them
    (see below). Built with `-Dplatforms=macos -Dvulkan-drivers=kosmickrisp
    -Dgallium-drivers= -Dopengl=false` and no other drivers. The result is
    `lib/libvulkan_kosmickrisp.dylib` and an ICD JSON with a relative
    `library_path`. Move to a stable Mesa release once it has geometry
    shaders.
  - Mesa's KosmicKrisp build needs LLVM 20+, libclc, spirv-llvm-translator
    and SPIRV-Tools. LLVM, libclc and spirv-llvm-translator are only needed
    for the build-time CL compilers (`mesa_clc`, `vtn_bindgen2`, `kk_clc`).
    So the build has two stages. First, a native (arm64) build of only those
    tools, from the same Mesa commit with Homebrew LLVM. These are build
    tools, like bison, so arm64 Homebrew is fine. Second, the x86_64 driver
    build, with `-Dmesa-clc=system` and `-Dprecomp-compiler=system` pointing
    at the stage 1 tools. SPIRV-Tools (and SPIRV-Headers) are linked into the
    driver, so they are built from pinned sources as static x86_64
    libraries.
  - Build deps as needed (for example SPIRV-Tools, SPIRV-Headers, or a
    Python venv with mako and pyyaml), all pinned and built as x86_64 where
    they are linked. No Homebrew libraries end up in the result (same rule
    as `relocate-libs.sh`).
- Mesa patches live in `patches/mesa/*.patch` and are applied in name order.
  The build stops if one does not apply. They start with:
  - `0001-kk-expose-fillModeNonSolid-through-Metal-s-triangle-fill-mode.patch`
    by Nilton Perim Neto (Signed-off-by), from dappermint/winecx-gptk PR 17.
    It really implements line mode with Metal's `setTriangleFillMode`. Point
    mode is drawn as lines, which is a partial implementation, noted in the
    patch. Without it, DXVK creates no adapter. Checked: it applies cleanly to
    the pinned commit (`patch --dry-run`).
  - The Rosetta memory-budget patch from the same PR is **not needed**: the
    pinned commit already uses `host_page_size()` in `src/util/os_misc.c`.
- New workflow `.github/workflows/kosmickrisp.yml` (manual, `runs-on:
  self-hosted`; it needs Apple Silicon with macOS 26+ for the checks). It runs the script and then `scripts/verify-kosmickrisp.sh`,
  then publishes `windoof-kosmickrisp-<version>-x86_64.tar.xz` plus `.sha256`
  as a release (tag `kk27.0.0-devel-681b4df-1`: Mesa version, short commit,
  own rebuild count).
- `verify-kosmickrisp.sh`:
  1. Self-contained: no Homebrew or absolute paths (the same check as
     `verify.sh`).
  2. and 3. A small C program, compiled at verify time like the GStreamer
     check and run as x86_64 through the bundled loader with `VK_DRIVER_FILES`
     set to the ICD. It must find the KosmicKrisp device and report the
     features DXVK requires: `fillModeNonSolid`, `geometryShader` and
     `depthClipEnable` (VK_EXT_depth_clip_enable), and the extensions Wine
     and DXVK need to present: `VK_KHR_surface`, `VK_EXT_metal_surface` (or
     `VK_MVK_macos_surface`) and the device extension `VK_KHR_swapchain`.
     It creates the instance like Wine does, without portability
     enumeration (CrossOver's win32u never asks for portability drivers).
     These are required. If
     there is no Metal device (for example, a runner service without a GUI
     session), the check fails with a clear message. Then it is run by hand on
     the Mac, and the component is not added to the index before that.

### 2. windoof index (data only)

- New component:

  ```toml
  [[component]]
  name = "kosmickrisp"
  version = "kk27.0.0-devel-681b4df-1"
  source = "url"
  url = ".../windoof-kosmickrisp-kk27.0.0-devel-681b4df-1-x86_64.tar.xz"
  sha256 = "..."
  root = "kosmickrisp"
  default = true
  env = { CX_LIBVULKAN = "{dir}/lib/libvulkan.1.dylib", CX_ACTIVE_GRAPHICS_BACKEND = "wined3d", VK_DRIVER_FILES = "{dir}/share/vulkan/icd.d/kosmickrisp_icd.json" }
  ```

- Existing runtime manifests are **not changed** (hard rule 7). Changing them
  would switch d3d9 games in existing prefixes from wined3d to DXVK after an
  index update. Instead, add a **new runtime entry**
  `windoof-wine-cx26.3.0-5-vk` with the same url and sha256 as
  `windoof-wine-cx26.3.0-5`. Downloads are cached by sha256, so nothing is
  downloaded again. Its `backends` are `["wined3d", "dxmt", "dxvk",
  "vulkan"]`, and it becomes `default = true`. New prefixes get it, and
  existing ones move with `windoof upgrade <name> --runtime ...`.
- DXVK stays the existing `dxvk` component (3.2), unchanged. Checked: DXVK
  3.1.1 and 3.2 both require `fillModeNonSolid`, `geometryShader` and
  `depthClipEnable` (`src/dxvk/dxvk_device_info.cpp`). So an older DXVK does
  not help, and with the pinned Mesa plus the patch, all three are there. No
  DXVK patches.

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

## Decisions after review

- The DXVK version does not solve missing features. Real driver features are
  used instead: Mesa main for geometry shaders, plus one real
  `fillModeNonSolid` patch. No feature faking, and no DXVK fork. (Chosen by
  the user on 2026-11-29.)
- Rule 7: a new runtime entry, as described above. Existing entries stay
  unchanged.
- Build and checks run on the user's self-hosted runner (Apple Silicon,
  macOS 27). The device and feature checks are a hard gate.
- The fallback chain dxmt → dxvk → wined3d stays. It only applies when DXMT
  is not usable, so it is not a default path for D3D10/11.

## Risks

- KosmicKrisp under Rosetta (x86_64) is not the main target of upstream. Others
  run it and report it works, with the memory-budget patch.
- Missing `geometryShader` and transform feedback can break single games.
  The user then falls back to wined3d per game with a fix entry or
  `windoof.toml`.
- Building Mesa as x86_64 may need build deps beyond what is listed above.
  The builder will find out and pin them.

## Left to the builder

- The exact Mesa meson options and build deps. (Done: on the pinned Mesa main
  commit `681b4df9…` only patch `0001` (fillModeNonSolid) is needed.)
- The names in the result archive, as long as the component `env` paths
  match.
- The C feature check in verify.
