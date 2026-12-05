# windoof without Rosetta – Design

**Date:** 2026-11-30
**Status:** Draft, awaiting approval (decisions in sections 3 and 14 are from the user)
**Relates to:** main spec `2026-11-28-windoof-design.md` (sections 3, 6.6, 6.10), the DXVK/KosmicKrisp spec, the Steam specs.

All facts about the outside world are from web research on 2026-11-30. Sources are listed in section 12. Nothing in this document was run on a real Mac yet. Items marked **[verify]** must be checked on real hardware in phase 0 before they are built on.

---

## 1. Intent and why

Today every windoof runtime is an x86_64 Wine build that runs through Rosetta 2. So are KosmicKrisp, DXMT's `winemetal.so`, and the libraries inside the runtime. Apple ends general Rosetta support after macOS 27. From macOS 28 (expected autumn 2027), Rosetta stays only for "older, unmaintained gaming titles that rely on Intel-based frameworks". Apple did not answer whether Wine is covered. We assume it is **not**.

The goal: windoof runs Windows games and apps on Apple Silicon **without Rosetta**, with at least the compatibility and speed users have today. Existing prefixes, installed games and save games survive the change.

The way: the Unix side of Wine runs natively as arm64. The x86 Windows code (the game) is emulated *inside* the Wine process by FEX, through Wine's ARM64EC (x86_64) and WoW64 (i386) emulator interfaces. Graphics layers are built as ARM64X/ARM64EC, so the D3D translation runs natively, and only the game's own code is emulated.

## 2. Goals, non-goals, anti-goals

**Goals**
- An arm64 runtime lane (Wine arm64 + FEX) that becomes the default when it reaches parity with the Rosetta lane (section 9).
- All backends work on the arm64 lane: wined3d, DXMT, DXVK, Vulkan, and a new `vkd3d` backend (VKD3D-Proton) for D3D12.
- A guided migration of existing prefixes: `windoof upgrade <name> --arch arm64`. Installed programs, Steam libraries and saves stay. Rollback is possible.
- The Rosetta lane keeps working unchanged as long as macOS allows it (macOS 26 and 27, maybe longer for some games).
- Two arm64 Wine sources over time: our own build from upstream Wine now, and a build from CrossOver 27 FOSS sources once CodeWeavers publishes them. A benchmark decides which one is the default.
- `windoof doctor` tells users in time what they must do before macOS 28.

**Non-goals**
- Intel Macs (already a non-goal).
- Running D3DMetal without Rosetta. D3DMetal is Apple's closed binary. If Apple ships it only as x86_64, we cannot change that (section 7.4).
- Converting a prefix in place. A new prefix is built, and the user's data is moved into it (section 8).
- Writing our own x86 emulator. We use FEX.
- Sending patches written with AI help to DXMT upstream. DXMT's CONTRIBUTING.md forbids this.

**Anti-goals** (a failure even if it works technically)
- A user loses installed games or save games because of the change.
- A user must sign binaries, install Xcode, or know about entitlements to run a game.
- Old windoof versions break because of a new index (section 6.1).
- An index update changes an existing prefix's architecture without `windoof upgrade`.

## 3. Decisions made by the user (2026-11-30)

1. **Signing:** central signing in the windoof-wine CI with the user's paid Apple Developer account. Users never sign anything.
2. **D3D12/D3DMetal:** two lanes. The arm64 lane is the default, with a new backend `vkd3d` for D3D12. The x86_64 runtimes stay as a legacy lane with `max_macos`. When GPTK is imported, its architecture is checked with `lipo`. If Apple ever ships an arm64 D3DMetal, the arm64 lane uses it automatically.
3. **Prefixes:** guided migration with `windoof upgrade <name> --arch arm64`. A new prefix gets a copy of the user data, and the old prefix is kept for `--rollback`. For Steam, the library comes along.
4. **Runtime source:** a hybrid. Build our own arm64 Wine (upstream Wine ≥ 11.23 + FEX fork + our winemac patch for DXMT) now. Add a second arm64 runtime from CrossOver 27 sources when they appear. A benchmark picks the default.

## 4. Constraints (as of 2026-11-30)

### 4.1 Apple
- macOS 27 is the last release with full Rosetta. From macOS 28, only a subset for "older, unmaintained games that rely on Intel-based frameworks" remains. Rosetta for Linux VMs stays, but it is irrelevant for us. (Apple Developer News 2026-09-01; Apple Support 102527; macOS 26.4 and 27 release notes.)
- macOS 27 beta has `sudo game-test-tool enable`. It switches on the future "legacy game" path and turns off Rosetta for non-game processes. **[verify]** whether Wine plus the Rosetta lane survives `game-test-tool`. This tells us if the legacy lane lives past macOS 27.
- Rosetta translates whole processes only. arm64 and x86_64 code can never mix in one process under Rosetta. So Rosetta cannot be the emulator inside an arm64 Wine. FEX does this job.
- Native arm64 Wine needs these macOS features:
  - x18 custom ABI mode (`os_set_custom_x18_abi_enabled`).
  - 4K page mode for a spawned process (`posix_spawnattr_set_4k_page_size_np`, macOS 26.5).
  - Per-thread TSO (`thread_set_x86_64_compat`, macOS 26.5).
  - A resizable PAGEZERO (`-Wl,-x86_64_layout_emulation`, Xcode 26.4), so the low 4 GB can be used.
- **The loader must be signed** with the restricted entitlement `com.apple.developer.cross-architecture-support` and an embedded provisioning profile. With ad-hoc signing, Wine crashes on launch. Wine 11.23's configure takes `CODESIGN_IDENTITY` and `PROVISIONING_PROFILE` and wraps the loader in `wine.app`.
- **[verify, phase 0 gate]** that the entitlement can be put into a **Developer ID** provisioning profile, which runs on every Mac. A development profile, which is bound to device UDIDs, is not enough. If Developer ID does not work, decision 1 cannot be carried out as planned, and we must come back to the user (fallback: per-user signing).

### 4.2 Wine
- Wine 11.23 (2026-11-27) is the first upstream release with "Support for ARM64 macOS". Its README says macOS 27 for ARM64. CrossOver says 26.5. **[verify]** the real minimum. Until then, the index says `min_macos = "27.0"`.
- Upstream Wine ships no x86 emulator. `xtajit64` is a stub. The emulator DLLs are found in the registry:
  - `HKLM\Software\Microsoft\Wow64\amd64` for x86_64 code (ARM64EC; FEX: `libarm64ecfex.dll`).
  - `HKLM\Software\Microsoft\Wow64\x86` for i386 code (WoW64; FEX: `libwow64fex.dll`).
- Build: Unix side aarch64, PE side `--enable-archs=arm64ec,aarch64,i386` (ARM64X), llvm-mingw ≥ 20260826 (the hybrid aarch64 sysroot).
- Known open issues (community ports):
  - x64 code that calls ntdll syscall stubs directly can fault at `0x7ffe0308` (this hits some DRM and anti-cheat).
  - There is an ARM64EC thread-suspend race.
  - i386 through FEX on macOS is not verified anywhere public.

### 4.3 FEX
- Upstream FEX has no macOS port, and the maintainers have no plans for one. Upstream refuses 16K-page hosts; the macOS 4K page mode makes it possible.
- Public community work: `dbc-hbin/FEX-darwin` (a 55-patch queue on top of FEX after 2611, hardware TSO, W^X JIT, i386 not verified), MetalSharp's FEX fork (AGPL app, FEX part MIT), hermeticbuild/wine-prebuilt.
- CodeWeavers' macOS FEX (in the CrossOver 27 preview) is not public. FEX is MIT, so CodeWeavers does not have to publish it.
- FEX has AVX/AVX2 (AVX128) and fast x87 modes. Wine 11.22/11.23 added AVX state for ARM64EC and for 32-bit emulation.

### 4.4 Graphics and libraries
| Part | arm64 status |
|---|---|
| DXMT | ARM64X PE build and a native arm64 `winemetal.so` on `main` (PRs #202, #209, Aug–Sep 2026), not released yet. v0.80 (Apr 2026) is x86 only. After v0.80 the license is LGPL. `winemetal.so` is tied to the host Wine's `ntdll.so`/`winemac.so` and must be built per runtime. The PE DLLs must be built against Wine ≥ 11 (an older winecrt0 cannot set up the unix call dispatcher on ARM64EC). Needs the CrossOver winemac exports. Wine 11.18 renamed winemac types, so the patch must be retyped. |
| DXVK | ARM64X upstream (PR #5909, 2026-11-21), `package-release.sh --build-arm64x`. **[verify]** whether 3.2 ships it, otherwise the next release, or we build it. DXVK 3.x needs Vulkan 1.4 features and `fillModeNonSolid`. |
| VKD3D-Proton | ARM64X CI artifacts upstream (PR #3321). Proton builds it as arm64ec. |
| KosmicKrisp | Native arm64 is its main target. Vulkan 1.4 conformant (Sep 2026), Mesa 26.3. Still missing: geometry shaders, transform feedback, `fillModeNonSolid` (our existing Mesa patch), graphics pipeline library, descriptor_buffer, and more. Native arm64 also removes the Rosetta-only 16K/4K memory-budget bug. |
| D3DMetal | All community sources say x86_64 only, also in CrossOver ARM (where D3DMetal is missing). No Apple statement. GPTK 4 beta (WWDC26) for macOS 27. **[verify]** with `lipo -archs`. |
| GStreamer | Official universal packages (1.28.9). |
| FFmpeg, gnutls, nettle, libtasn1, gmp, freetype, SDL2 | No official arm64 binaries for all of them. We build them ourselves as arm64, as we already do for x86_64. |
| Wine Mono | ARM64 build exists since 11.3.0 (Proton). **[verify]** it is in a public wine-mono release; otherwise ship the x86 one (it runs emulated). |
| Wine Gecko | x86 only. Runs emulated. |

### 4.5 windoof today (code facts)
- `RuntimeManifest.Arch` already exists ("x86_64"), but nothing reads it.
- Components have one URL per name and version, with no architecture. `Index.Component(name, "")` returns the first entry with `default = true`.
- `prefix_dlls` and `prefix_from_runtime` know only `x86_64` → `system32` and `i386` → `syswow64` (`internal/component/overlay.go` `prefixArchDirs`, `internal/index/index.go`).
- `Capabilities.RequiresRosetta`, the doctor check `checkRosetta`, the runtime list column "ROSETTA NEEDED", and `ROSETTA_ADVERTISE_AVX` in the env allowlist.
- `Backup`/`Rollback` in `internal/prefix/backup.go` save single files (prefix.json, registry, listed DLLs), not whole prefixes.
- The index is parsed with `toml.Unmarshal`, which ignores unknown fields. Old windoof versions therefore read a newer index without errors, but they also ignore new fields.
- `cloneTree` (APFS clonefile on darwin) already exists for runtime overlays.
- The windoof binary itself is already darwin/arm64. Homebrew tools (innoextract, winetricks) are native.

## 5. Approaches (for the arm64 runtime source)

| Approach | What | Trade-off |
|---|---|---|
| 1 – own build now | windoof-wine builds upstream Wine ≥ 11.23 as arm64 + ARM64X, with our winemac export patch (ported from CrossOver 26.3) and a pinned, patched FEX fork, all signed in CI. | Can start now, full control. We maintain a FEX fork and a Wine patch. i386 is unproven. |
| 2 – wait for CrossOver 27 sources | Build CrossOver 27 FOSS sources as today. | Closest to today's quality. Date unknown (early 2027 expected). FEX may never be published (MIT). Risky before macOS 28. |
| **3 – hybrid (chosen)** | Do 1 now. When CrossOver 27 sources appear, add a second arm64 runtime from them (with our FEX if theirs is missing). A benchmark picks the default. | Removes the timing risk and picks up CodeWeavers' quality later. Costs a second build script and index entries only. |

The Go side is the same for all approaches. There is one sensible way, described in section 6.

## 6. Design – windoof (Go)

### 6.1 Index schema: an arm64 section that old clients do not read

*(Claude's call, after the builder check.)* Old windoof versions parse the index with `toml.Unmarshal`, which ignores unknown tables. But they reject unknown *values* in known fields. For example, `checkFromRuntime` allows only `x86_64` and `i386`. They would also offer an arm64 runtime in `runtime list` and build a broken prefix with it (no FEX, no Wow64 values). So arm64 entries must be **invisible** to old clients, and they go into their own tables:

```toml
[[arm64.runtime]]     # same fields as [[runtime]], plus the new ones below
[[arm64.component]]   # same fields as [[component]]
[[arm64.profile]]     # optional; when missing, [[profile]] is used by name
```

- `[[runtime]]`, `[[component]]` and `[[profile]]` stay exactly as they are and keep meaning "x86_64 (Rosetta lane)". Old clients see only these, and nothing in them changes shape.
- Inside `arm64.*`, `default = true` means the default of the arm64 lane. Version strings only need to be unique within their own table.
- Fixes, deps and `[steam]` stay shared. A fix field that old clients do not know (for example `lane`, section 9) is ignored by them, which is safe.
- A test in `internal/index` loads an index that has `arm64.*` tables with a copy of today's loader rules (the v11 schema) and checks that it parses, has no errors, and returns only x86_64 entries.
- A user who downgrades windoof after a migration: the old client loads the arm64 prefix, finds its `runtime_id` neither in the index nor as a known installed manifest (the runtime folder carries `arch`), and fails with today's "unknown runtime" error. Nothing is changed or deleted. This is acceptable and documented in the README.

New fields (in `arm64.runtime` only):
- `arch = "arm64"`: required in `arm64.*`, checked by `index.Load`.
- `capabilities.emulator = "fex"`.
- `capabilities.requires = ["fex"]`: components that are always installed with this runtime (6.3).
- `capabilities.min_macos`: `"27.0"` until phase 0 proves less.
- `capabilities.loader_bundle`: a relative path to the signed `wine.app` (for doctor's signature check), for example `"bin/wine.app"`.
- `wine_bin`: points into the bundle, for example `"bin/wine.app/Contents/MacOS/wine"`. **[verify]** whether Wine 11.23 installs a `bin/wine` that can be called directly; if so, use that.

New field in `[[runtime]]` (x86_64, ignored by old clients):
- `capabilities.max_macos`: optional. The last macOS major version on which the runtime is offered (for example `"27"`). It is not a hard block (section 6.4).

**Prefix DLL keys (in `arm64.component` only)**
- `prefix_dlls` and `prefix_from_runtime.to` accept the key `aarch64`. It means a native ARM64X/ARM64EC PE file (`system32` in the prefix, `lib/wine/aarch64-windows` in the runtime).
- `x86_64` also maps to `system32` there (an x64 PE file that runs emulated). One component may not list both `x86_64` and `aarch64` for the same base name.
- `i386` stays `syswow64` and `lib/wine/i386-windows`.
- The x86_64 tables keep rejecting `aarch64`, as today.
- This extends `prefixArchDirs` in `internal/component/overlay.go`, the checks in `internal/index/index.go`, and the DLL lists in `internal/upgrade/upgrade.go`. They take the runtime arch as an input.

**Lookup**
- `Index.Component(name, ver)` and `Index.Profile(name)` get the runtime arch as an extra input and search the matching table.
- `Index.Runtime(id)` searches both tables. Runtime ids must be unique across both, and `index.Load` checks this.
- The default runtime is chosen by lane (section 6.4).
- Installed components are stored per arch (`components/arm64/<name>/<version>` next to today's paths). The user approved this new folder (section 14).

### 6.2 Prefix state
- New field `arch` in `prefix.json` (`"x86_64"` when empty, for existing prefixes). It is set at creation from the runtime's `arch`.
- `WoW64New` keeps its meaning. arm64 runtimes have `wow64_new = true`.
- When `WINEARCH` is set for arm64 prefixes, it is still `wow64`. **[verify]** that Wine 11.23 on arm64 needs no other value. CrossOver uses `--winearch arm64` in `cxbottle`; that is their own wrapper.

### 6.3 FEX setup in a prefix
- FEX is an `arm64.component` named `fex`. It ships `libarm64ecfex.dll` and `libwow64fex.dll` (ARM64 PE) as `prefix_dlls` with the `aarch64` key, so they go to `system32`.
- The registry values `HKLM\Software\Microsoft\Wow64\amd64` = `libarm64ecfex.dll` and `...\Wow64\x86` = `libwow64fex.dll` are written by windoof when the prefix is created and on every run. They are written by Go code, not by a fix entry, so the fix registry denylist stays strict. The values are fixed strings in Go, not taken from the index.
- An arm64 runtime lists `fex` as required (new capability field `requires = ["fex"]`). `launch` treats it like the overlay components: it is always installed, independent of the backend.
- Per-game FEX options:
  - New env allowlist entries for **exact** names of the FEX options that change speed or accuracy and take no paths, for example `FEX_TSOENABLED`, `FEX_VECTORTSOENABLED`, `FEX_MEMCPYSETTSOENABLED`, `FEX_HALFBARRIERTSOENABLED`, `FEX_X87REDUCEDPRECISION`, `FEX_MULTIBLOCK`, `FEX_SMCCHECKS`, `FEX_MAXINST`, `FEX_HIDEHYPERVISORBIT`.
  - No `FEX_` prefix rule: some FEX options take paths (rootfs, thunk libraries) and would load code.
  - The builder takes the final list from the pinned FEX source and adds tests in `internal/fixes/validate.go` (hard rule 8). Values must be short integers or `true/false`.
  - If the pinned FEX reads per-app options from the registry (`HKCU\Software\FEX-Emu\AppConfig\...`) instead of env, the same list applies to that key, with shape checks.
- `ROSETTA_ADVERTISE_AVX` stays in the allowlist for the legacy lane. FEX advertises AVX by itself.

### 6.4 Lane choice for new prefixes
In this order:
1. `--runtime` or `config.toml default_runtime`: as today.
2. If this Mac has macOS ≥ `min_macos` of the default `arm64.runtime` and that runtime exists: use it.
3. Otherwise use the runtime with `default = true` (the legacy lane). If macOS > its `max_macos`, print a warning (`ui`) that the runtime may not work on this macOS. Do not block, because Apple's game subset may still cover it.
- `windoof runtime use <id>` and `default_runtime` are unchanged.
- The column "ROSETTA NEEDED" in `runtime list` becomes "ARCH" (`x86_64 (Rosetta)` or `arm64`). The meaning stays clear and gets simpler.

### 6.5 Backends
- **New backend `vkd3d`:** components `["vkd3d-proton", "kosmickrisp"]`, VKD3D-Proton built as ARM64X plus i386 (prefix DLLs `d3d12.dll`, `d3d12core.dll`, overrides as in Proton). Index data only. The Go change: the `config.Backend` constant, `backend.Components`, and the fallback map.
- **Auto detection** for `d3d12.dll`:
  - If d3dmetal is usable (runtime supports it and the D3DMetal arch matches), use it.
  - Otherwise use `vkd3d`.
  - Otherwise use `wined3d`. Wine's own d3d12 uses upstream vkd3d over winevulkan, which also works with KosmicKrisp.
  - `--gfx d3dmetal` given explicitly keeps today's error when D3DMetal is unusable.
- **D3DMetal arch:** `setup-gptk` runs `lipo -archs` (darwin only, behind a function like `PlutilVersion`) on the framework binary and stores the result with the import. `backend.usable` for d3dmetal also needs the runtime arch in that list. If Apple ships an arm64 D3DMetal, it works on the arm64 lane without a code change, as long as an index runtime (or `path:` runtime) declares the `d3dmetal` backend.
- **DXMT** on arm64: an arm64 variant of the `dxmt` component: an ARM64X PE build of `d3d11`, `dxgi`, `d3d10core` and `winemetal` (`aarch64` key), the i386 PE build, and a native arm64 `winemetal.so` built against *our* arm64 Wine. Because `winemetal.so` is tied to the Wine build, `capabilities.dxmt_versions` lists the DXMT versions each arm64 runtime was built and tested with (the field already exists).
- **DXVK** on arm64: an arm64 variant with ARM64X `x64`-folder DLLs under `aarch64` plus the i386 DLLs.
- **KosmicKrisp** on arm64: an arm64 variant, native, with the same layout and env as today. The memory-budget workaround is not needed.
- **Steam profile:** the same component names. The variants come from the arch. The `steam-webhelper` winmm proxy gets an ARM64X build (llvm-mingw), and `prefix_from_runtime` uses `lib/wine/aarch64-windows/winmm.dll` with the `aarch64` key. **[verify]** that the x86_64 proxy also works unchanged as a fallback, since `steamwebhelper.exe` is x64 code.

### 6.6 Signature handling in windoof
- windoof never signs anything and never changes a signed bundle. The SHA-256 from the index still verifies the archive (hard rule 6). The Apple signature is an extra check, not a replacement.
- Overlays (`cloneTree` + `runtime_files`) must never write inside `loader_bundle`. `index.Load` rejects a `runtime_files.to` that points into the runtime's `loader_bundle`, and the windoof-wine layout keeps `lib/` outside the bundle.
- `doctor` (darwin implementation behind `System`):
  - `codesign --verify --strict` on the `loader_bundle` of the default arm64 runtime and of every installed arm64 runtime.
  - `codesign -d --entitlements -` must contain `com.apple.developer.cross-architecture-support`.
  - The fix text is "reinstall the runtime" (`windoof runtime rm` + install).
- `launch`: if wine exits right away with a signal on an arm64 runtime, the error names the doctor check. Details are the builder's call.

### 6.7 Doctor
- `checkRosetta` changes:
  - "OK, not needed" when the default lane is arm64.
  - "Warn" when only the legacy lane is usable.
  - On macOS ≥ 28, when Rosetta is gone and prefixes still use x86_64 runtimes: "Fail" with the fix `windoof upgrade <name> --arch arm64`.
- New check "arm64 runtime": macOS version against `min_macos`, signature and entitlement (6.6).
- New check "prefixes on Rosetta": counts prefixes with `arch = x86_64` and names the upgrade command. On macOS 27 it is a Warn, on macOS 28+ a Fail.
- New check "D3DMetal arch": shows the archs from `lipo` and whether the arm64 lane can use it.
- All texts go in `internal/ui/messages.go`.

## 7. Design – windoof-wine (builds)

### 7.1 arm64 Wine (own build, phase 1)
- Script `scripts/build-arm64.sh`, a native arm64 run. No `arch -x86_64` anywhere.
- Wine: upstream tag ≥ wine-11.23, pinned by commit. Configure: Unix side Apple clang, `--enable-archs=arm64ec,aarch64,i386`, `--with-mingw=clang` (llvm-mingw pinned, ≥ 20260826), `CODESIGN_IDENTITY`, `PROVISIONING_PROFILE`.
- Patches in `patches/arm64/`:
  - The winemac exports DXMT needs (`macdrv_functions` and the Metal view/swapchain functions), ported from CrossOver 26.3 and retyped for Wine ≥ 11.18 (`WineWindow*`, `WineMetalSwapChain_id`).
  - The mfreadwrite patch we already carry.
  - Each patch with a README entry, as today.
- FEX: a pinned fork, built twice as ARM64 PE (`libarm64ecfex.dll`, `libwow64fex.dll`), published as its own component `fex`, so it can be updated without a Wine rebuild. The starting point is `dbc-hbin/FEX-darwin` or MetalSharp's FEX, checked in phase 0. Pin by commit and keep our patch queue in `patches/fex/`.
- Libraries: gmp, freetype, nettle, libtasn1, gnutls, SDL2 as arm64 (the same `build-deps.sh` with an arch input). GStreamer from the universal packages, thinned with `lipo -thin arm64` to save space. FFmpeg through the GStreamer packages as today.
- Wine Mono: arm64 build if a public release exists, else the x86 one. Wine Gecko: x86_64 (it runs emulated).
- Signing in CI:
  - The Developer ID certificate and the provisioning profile are GitHub secrets, imported into a temporary keychain on the runner and deleted after the job.
  - Hardened runtime on the loader. Entitlements:
    - `com.apple.developer.cross-architecture-support`
    - `com.apple.security.cs.allow-jit` and `com.apple.security.cs.allow-unsigned-executable-memory` (FEX JIT, Wine code pages)
    - `com.apple.security.cs.disable-library-validation` (DXMT's `winemetal.so`, KosmicKrisp and GStreamer plugins come from other builds)
  - **[verify]** the exact list in phase 0; take Wine's `loader/wine_arm64_entitlements.plist` as the base.
  - Notarize the archive, so a runtime that a user downloads by hand is also accepted.
- `scripts/verify-arm64.sh`:
  - Every Mach-O is arm64 only (`lipo -archs`).
  - `codesign --verify --strict` plus the entitlement check.
  - No Homebrew paths.
  - `winemac.so` exports the DXMT functions.
  - A new prefix runs `cmd /c ver`.
  - **An x86_64 test exe and an i386 test exe both run through FEX.** Small mingw probes print `IsWow64Process2` data and do AVX2 and x87 math.
  - GStreamer plays the bundled MP4, and `winebus.so` loads SDL2.
- Release name: `windoof-wine-wine11.23-<n>-arm64.tar.xz`. Index id: `windoof-wine-wine11.23-<n>-arm64`.
- The runner is a self-hosted Apple Silicon Mac with a GUI session (needed for the Metal checks, as for KosmicKrisp today).

### 7.2 CrossOver 27 based arm64 Wine (phase 5)
- When `crossover-sources-27.*.tar.gz` appears at media.codeweavers.com: `scripts/build-arm64.sh` gets an input for the source tree (upstream or CrossOver), as `build.sh` does today.
- If the tarball has no FEX, use our `fex` component. If it has one, build it and compare.
- Its own runtime id (`windoof-wine-cx27.x-<n>-arm64`). Existing prefixes are not touched (rule 7).

### 7.3 Graphics components (phase 1)
- `build-kosmickrisp.sh`: a new native arm64 mode. It is simpler than today: one stage, no x86_64 deps. Same Mesa pin and patches. `verify-kosmickrisp.sh` runs the probe natively.
- DXMT: build from a pinned `main` commit after PR #209 (ARM64X) against our arm64 Wine, with the arm64 `winemetal.so`. Switch to the first DXMT release that ships ARM64X. Watch the LGPL license change (it is fine for us; credit it in the release notes).
- DXVK: use the ARM64X package from upstream if a release has it, else build with `package-release.sh --build-arm64x` pinned to the tag.
- VKD3D-Proton: the same (ARM64X CI artifacts or our own build).
- steamfix: an ARM64X build with `aarch64-w64-mingw32-clang -marm64x` next to the x86_64 one.

### 7.4 D3DMetal
- Nothing is built. Import only (hard rule 5).
- **[verify]** `lipo -archs` of `D3DMetal.framework/Versions/A/D3DMetal` and `libd3dshared.dylib` in GPTK 3 and GPTK 4 beta.
- If x86_64 only: D3DMetal stays on the legacy lane (`path:` GPTK runtime), and D3D12 on arm64 uses `vkd3d`.

## 8. Prefix migration: `windoof upgrade <name> --arch arm64`

### 8.1 Command
- `--arch arm64` picks the default `arm64.runtime`. If there is none yet, it fails with a `ui` error. `--arch arm64 --runtime <id>` picks a specific arm64 runtime.
- `--runtime <id>` alone with a runtime of a different arch is refused with a `ui` error that names `--arch`. This keeps the meaning of the existing flag.
- It is refused while the running lock is held (as today).
- It works for all prefix kinds: auto, app and steam. Auto prefixes keep their name, so `internal/prefix/name.go` does not change.

### 8.2 Steps (prefix lock held the whole time)
1. Stop the wineserver of the old prefix.
2. Create the new prefix in a staging folder next to the old one, `<prefixes>/.<name>.migrate` (a hidden sibling, checked with the safe-name helpers, rule 9). Run `wineboot --init` with the arm64 runtime and the FEX registry values.
3. Copy `drive_c` without `drive_c/windows` with `cloneTree` (APFS clonefile, so no extra disk space, which matters for Steam libraries of hundreds of GB). Keep symlinks the way Wine made them (`dosdevices`, the user folders).
4. Registry: from the old `system.reg`, import the keys under `HKLM\Software` except Wine's own and Windows' own keys. From `user.reg`, import everything except Wine's own keys. The builder makes the exact rules, with tests on real registry files from a Wine prefix. Install entries (`...\Uninstall\*`), app keys, and Steam's keys must come along. `Wow64\*` keys must not.
5. Copy `prefix.json` with `arch = arm64`, the new `runtime_id`, and new component versions (the arm64 defaults, like `upgrade --components`). Keep `applied_fixes`, `deps`, `windows_version`, `profile`, and the Steam fields. Then apply stateful fixes, deps and `windows_version` again on the new prefix. Deps that wrote into `drive_c/windows` (vcrun, d3dx9) run again; this is why `deps` is kept.
6. Run `wineboot -u` and a smoke test: start `cmd /c ver`. For app prefixes, also check that the registered program path exists.
7. Swap: rename the old prefix to the archive location (8.3), then rename the staging folder to the prefix name. Both renames happen in the same file system.
8. Print a summary with the archive path and the `--rollback` hint.

If any step before 7 fails, the staging folder is removed (after the path check) and the old prefix is untouched.

### 8.3 Archive and rollback
- The old prefix is kept whole until the user removes it. It is cheap because clonefile shares blocks.
- The archive lives in `<prefixes>/.archive/<name>-<stamp>/` (approved by the user, section 14). It is excluded from `windoof list`.
- `windoof upgrade <name> --rollback`, after an arch migration, swaps back to the newest archived prefix (the existing file-level backup does not cover this). The same locks and checks apply as today.
- *(Claude's call, after the builder check.)* Rollback **never deletes** anything. The current (arm64) prefix is archived the same way before the swap, so a rollback can be undone with another `--rollback`, and saves written after the migration stay in that archive. The summary prints both paths. Copying saves between the two prefixes is not automated: windoof cannot know which files are saves.
- `windoof rm <name>` also removes the archives of that prefix, with the same confirmation as today.
- **Fallback (decision 3):** if the smoke test in step 6 passes but the first `run` afterwards fails, the error message names `windoof upgrade <name> --rollback`.

### 8.4 Hints
- `run` on a prefix with `arch = x86_64` prints a one-line hint when an arm64 runtime is available. On macOS 28+ the hint becomes a clear warning.
- Rule 7 stays: nothing migrates without `windoof upgrade`.

## 9. Compatibility and parity gate

"Everything still runs as before" is measured, not assumed.

- **Test set:** the titles in `index/fixes/`, the Steam setup flow, plus a fixed list chosen by the user. It covers 64-bit and 32-bit, D3D9, D3D11, D3D12, Vulkan and OpenGL, one game with video cut scenes, one with a controller, and one with an installer (GOG/Inno). The builder proposes the list in the plan, and the user confirms.
- **For each title on both lanes:**
  - Does it start?
  - Does it reach gameplay?
  - Average fps and 1% lows on a fixed scene.
  - Cut scenes, sound, controller.
- Results go to `docs/compat/arm64-parity.md` (by hand, real Mac).
- **Gate to mark an `arm64.runtime` as `default` in the index:** (before that, the arm64 lane is used only through `--arch arm64`, `--runtime` or `runtime use`)
  - No title that works on the legacy lane fails on the arm64 lane, except titles that need D3DMetal and have no `vkd3d` path. Those are listed by name, and their fix entry pins them to the legacy lane. A fix can already set `runtime` (`config.Settings.Runtime`), but that pins one runtime id, which goes stale. *(Claude's call)* Add a declarative fix field `lane = "legacy" | "arm64"`, which is used only for new prefixes and is validated in `fixes.Validate`. It is ignored when the lane is not usable on this macOS, with a `ui` warning.
  - Median fps ≥ 95 % of the legacy lane.
- **Gate to drop the legacy lane from new-prefix defaults:** macOS 28 release, or the game-test-tool result (4.1).

## 10. Phases and rough timeline

| Phase | When | Content | Exit criterion |
|---|---|---|---|
| 0 – feasibility on a real Mac | Dec 2026 – Jan 2027 | **First: request the entitlement from Apple** · Developer ID profile with the entitlement · Wine 11.23 arm64 + FEX fork, x64 and i386 probes · DXMT ARM64X + arm64 `winemetal.so` with the ported winemac patch · KosmicKrisp arm64 · VKD3D-Proton on KosmicKrisp with 3 D3D12 titles · `lipo` on D3DMetal · `game-test-tool` with the legacy lane · real `min_macos` | A written result per item. Any "no" goes back to the user. |
| 1 – windoof-wine arm64 builds | Jan – Mar 2027 | 7.1, 7.3, CI signing and notarization, verify scripts | Signed releases with `VERIFY OK` |
| 2 – windoof Go changes | Feb – Apr 2027 | 6.1 – 6.7 (index schema, lookup, prefix arch, FEX setup, lane choice, `vkd3d`, doctor) | All tests on Linux, darwin cross-build, old-client index test |
| 3 – migration | Mar – May 2027 | Section 8 | Migrated test prefixes (app, auto, Steam) start on a real Mac; rollback works |
| 4 – parity and default switch | May – Jul 2027 (before the macOS 28 betas at WWDC27) | Section 9 | Gate passed, an `arm64.runtime` marked `default` |
| 5 – CrossOver 27 runtime | when the sources appear | 7.2 | Benchmark against the phase-1 runtime; the better one becomes the arm64 default |
| 6 – macOS 28 | autumn 2027 | Doctor Fail texts active, legacy lane only as a fallback | — |

### 10.1 How the work is planned
*(Claude's call, after the builder check.)* The implementation plan is written in stages, because phase 0 can overturn whole sections:
1. First plan: phase 0 (a checklist with expected results, done by hand on a real Mac) **and** the parts of phase 2 that do not depend on phase 0. These are the `arm64.*` index tables and lookup, `prefix.json arch`, lane choice, the `vkd3d` backend, the doctor texts, and the FEX setup behind the fake runtime.
2. After the phase 0 results: a second plan for phases 1 and 3 (builds and migration), with this document updated where phase 0 said "no".
3. Phases 4 to 6 get their own short plans when they start.

## 11. Risks

| Risk | Effect | Mitigation |
|---|---|---|
| The entitlement does not work in a Developer ID profile | Central signing is impossible | Phase 0 gate. Fallback: per-user signing (`windoof setup-signing`), back to the user |
| The FEX fork stays immature (i386, DRM, syscall stubs) | 32-bit games and some DRM fail | Probes in verify, parity gate, follow CodeWeavers/CrossOver 27, keep the legacy lane until macOS 28 |
| D3DMetal stays x86_64 only | D3D12 quality on arm64 depends on VKD3D-Proton + KosmicKrisp | `vkd3d` backend, Mesa patches (we already carry one), DXMT's D3D12 work (PR #261), and the legacy lane for listed titles |
| KosmicKrisp gaps (GS, XFB, GPL) | Some D3D9/11 titles break or stutter on DXVK | DXMT stays the default for D3D10/11, wined3d as fallback, follow Mesa |
| DXMT has no ARM64X release for a long time | We build it ourselves from `main` | Pin a commit and verify, as with KosmicKrisp today |
| Apple changes the APIs or entitlements in macOS 28 | The arm64 lane breaks | Wine upstream follows; `min_macos`/`max_macos` per runtime; new runtime ids |
| Migration misses data in `drive_c/windows` | A program needs a reinstall | Deps run again; the archive stays; `--rollback` |
| Old clients read the new index | Broken prefixes or index errors | arm64 entries in `arm64.*` tables only, old-rules test (6.1) |

## 12. Sources (fetched 2026-11-30)

Apple
- https://developer.apple.com/documentation/apple-silicon/about-the-rosetta-translation-environment
- https://developer.apple.com/news/?id=w5ngl9k2 (2026-09-01)
- https://support.apple.com/en-us/102527 (2026-09-21)
- https://developer.apple.com/documentation/macos-release-notes/macos-26_4-release-notes
- https://developer.apple.com/documentation/macos-release-notes/macos-27-release-notes
- https://developer.apple.com/forums/thread/830692 , https://developer.apple.com/forums/thread/841302
- https://github.com/apple/game-porting-toolkit , https://developer.apple.com/videos/play/wwdc2026/357/

Wine
- https://raw.githubusercontent.com/wine-mirror/wine/wine-11.23/ANNOUNCE.md (and the commits 8f5129a095, e973273c0c, 3803d16659, c76ef55eb5, a5c374e572, f858e69b2c, 4fd5fe153c)
- https://list.winehq.org/hyperkitty/list/wine-devel@list.winehq.org/thread/CKG5CEN2BE5VRXZ7O7NX4YUSBH3247WH/ (Brendan Shanks, 2026-08-07)
- https://gitlab.winehq.org/wine/wine/-/releases/wine-11.23

CodeWeavers / CrossOver
- https://www.codeweavers.com/blog/mjohnson/2026/7/31/crossover-preview-the-right-to-bear-arm64-on-mac
- https://www.codeweavers.com/blog/mjohnson/2026/6/11/whats-in-and-whats-out-for-crossover-27
- https://www.codeweavers.com/blog/orudge/2026/6/19/portjump-update-upcoming-changes-to-macos-support-for-intel-based-applications
- https://media.codeweavers.com/pub/crossover/source/
- https://www.tuaw.com/2026/08/02/crossover-goes-native-on-apple-silicon/ , https://blendlogic.com/posts/crossover-arm64-fex-mac-gaming.html

FEX and community ports
- https://wiki.fex-emu.com/index.php/Development:ARM64EC , https://github.com/FEX-Emu/FEX/issues/6155
- https://github.com/dbc-hbin/FEX-darwin , https://metalsharpmac.com/docs , https://github.com/hermeticbuild/wine-prebuilt , https://github.com/Irz-Z/wine-macos-native , https://github.com/recelilious/Paneport/pull/22 , https://github.com/stoicswe/Endfield_FineWine

Graphics
- https://github.com/3Shain/dxmt/releases , PRs #202, #209, #261 ; https://github.com/fxgl/steamac/issues/80 ; https://github.com/orchardxr/varbor-engines
- https://github.com/doitsujin/dxvk/pull/5909 , https://github.com/doitsujin/dxvk/releases/tag/v3.0
- https://www.khronos.org/blog/from-portability-to-conformance-a-new-chapter-for-layered-vulkan-on-apple , https://docs.mesa3d.org/relnotes/26.3.0.html
- https://github.com/dappermint/winecx-gptk/pull/17 , https://github.com/scarletnx/ScarletNX/issues/1106

Proton and toolchain
- https://raw.githubusercontent.com/ValveSoftware/Proton/proton_11.0/Makefile.in , https://github.com/ValveSoftware/Proton/releases
- https://github.com/mstorsjo/llvm-mingw/releases , https://www.mingw-w64.org/changelog/
- https://gstreamer.freedesktop.org/download/

## 13. Left to the builder
- File splits, internal names, test helpers, the exact `ui` wording.
- The exact registry import rules for the migration (8.2 step 4), with tests on real files.
- The final FEX option allowlist from the pinned FEX source.
- Whether `launch` gets a special error for a signature crash (6.6).
- The probe programs for `verify-arm64.sh`.
- The proposal for the parity test list (section 9). The user confirms it.

## 14. Answers from the user (2026-11-30)
1. **Data layout: approved.** Archived prefixes go to `<prefixes>/.archive/<name>-<stamp>/`. They are hidden, not shown in `windoof list`, and removed by `windoof rm <name>`. Installed arm64 components go to `components/arm64/<name>/<version>`.
2. **Entitlement: not requested yet.** Requesting `com.apple.developer.cross-architecture-support` for a Developer ID provisioning profile is therefore **step 1 of phase 0**, and it starts first, because Apple's review can take weeks. Phase 0 work that needs no signed loader (DXMT, KosmicKrisp and VKD3D-Proton builds, `lipo` on D3DMetal, `game-test-tool`) runs in the meantime. Local tests of the arm64 Wine before approval use a development profile for the user's own Mac. That is fine for testing, but not for releases.
3. **Runner:** not answered yet. Until it is, phase 0 is planned as manual work on the user's Apple Silicon Mac. Setting up a self-hosted runner (GUI session, macOS ≥ the arm64 `min_macos`) is part of phase 1.
