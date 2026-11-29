# DXVK over KosmicKrisp: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** d3d9/d3d8 games (and native Vulkan games) run on DXVK 3.2 over a KosmicKrisp Vulkan driver that we build ourselves. MoltenVK stays the driver for everything else.

**Architecture:**
- windoof-wine gets a new build (`scripts/build-kosmickrisp.sh` plus a workflow). It makes an x86_64 Khronos Vulkan loader and Mesa KosmicKrisp, with one patch.
- The windoof index gets a `kosmickrisp` component. Its `env` makes CrossOver's win32u load the bundled loader (`CX_LIBVULKAN`, `CX_ACTIVE_GRAPHICS_BACKEND=wined3d`) and points the loader at the ICD (`VK_DRIVER_FILES`).
- The windoof Go code needs only small changes: env hygiene, tests, and a doctor line.

**Tech stack:** bash, CMake, meson/ninja, Mesa, Khronos Vulkan-Loader, GitHub Actions (self-hosted Apple Silicon runner), Go.

**Spec:** `docs/superpowers/specs/2026-11-29-dxvk-kosmickrisp-design.md`. It extends section 6.5 of `docs/superpowers/specs/2026-11-28-windoof-design.md`.

## Global constraints

- `CLAUDE.md` hard rules apply. The most important ones:
  - **No writing git.** Leave changes in the working tree.
  - License header on every new script, workflow and `.go` file.
  - Simple English everywhere.
  - All user-facing strings go in `internal/ui/messages.go`.
- windoof-wine files live in `/workspace/windoof-wine`. The user copies them to their repo.
- Pins (exact values):
  - Mesa: git commit `681b4df9a55dd94315f87011ea9a6ec27d3a96bb` from `https://gitlab.freedesktop.org/mesa/mesa.git`. Fetch with `git init` + `git fetch --depth 1 origin <commit>` + `git checkout FETCH_HEAD`. Check `git rev-parse HEAD` against the pin. Do not use GitLab archive tarballs, because their bytes may change.
  - Vulkan loader: Khronos Vulkan-Loader tag `vulkan-sdk-1.4.363.0`, commit `fa218055ff4948b159f31d43f800c808a13d51df`. Use Vulkan-Headers at the same SDK tag, and check the commit the same way.
  - SPIRV-Tools and SPIRV-Headers: tags of the same Vulkan SDK release (`vulkan-sdk-1.4.363.0`). Check their commits.
  - Mesa patch: `patches/mesa/0001-kk-expose-fillModeNonSolid-through-Metal-s-triangle-fill-mode.patch`, with SHA-256 `4b3b326864cd102da23a31aaae63a14fe171503d2e73ce90f4d795b19125cec6`. The file content is the patch from dappermint/winecx-gptk PR 17 (`runtime/kosmickrisp/patches/0001-...`). It applies to the pinned commit.
  - DXVK: the existing index component `dxvk` 3.2, unchanged.
- Build rules (same as windoof-wine `build.sh`):
  - Homebrew is used only for build **tools**: meson, ninja, cmake, bison, flex, pkgconf, python and llvm for the native stage.
  - Everything shipped is x86_64 with `@rpath` or relative paths.
  - No absolute rpath stays.
  - Everything is ad-hoc signed.
- Component `env` values (exact):
  - `CX_LIBVULKAN = "{dir}/lib/libvulkan.1.dylib"`
  - `CX_ACTIVE_GRAPHICS_BACKEND = "wined3d"`
  - `VK_DRIVER_FILES = "{dir}/share/vulkan/icd.d/kosmickrisp_icd.json"`
- Archive: `windoof-kosmickrisp-<version>-x86_64.tar.xz`, with top folder `kosmickrisp/` and `lib/` plus `share/vulkan/icd.d/` inside it. The first version is `kk27.0.0-devel-681b4df-1`.
- Hard rule 7: existing runtime manifests in `index/index.toml` are not changed.

## Review focus

1. **A shell that already has `CX_LIBVULKAN`, `VK_LOADER_*` or `VK_ADD_DRIVER_FILES` set.** These must not leak into Wine. Only the component may set them. Covered in Task 4.
2. **DXMT and wined3d games after the change.** No `CX_*` or `VK_*` from the kosmickrisp component may appear in their env, because they must keep MoltenVK. Covered in Task 4.
3. **The prefix path has spaces (`~/Library/Application Support/...`).** `{dir}` expands to a path with spaces, and Wine's `getenv` + `dlopen` must get it unquoted. Covered in Task 4 with a space in the test path.
4. **A runner without a Metal device.** verify must fail with a clear message, and never pass silently. Covered in Task 3.
5. **An ICD JSON with a relative `library_path`.** It must resolve against the JSON's own folder when the component is installed elsewhere. Covered in Task 2 (relocation) and Task 3 (probe through the loader from another cwd).

---

### Task 1: Mesa patch and patch handling (windoof-wine)

**Files:**
- Create: `windoof-wine/patches/mesa/0001-kk-expose-fillModeNonSolid-through-Metal-s-triangle-fill-mode.patch`
- Modify: `windoof-wine/patches/README.md` (new table row: source, author, why, license note)

**Interfaces:**
- Produces: the patch file at that path, with the SHA-256 from the Global constraints.

- [ ] **Step 1:** Fetch the patch content from PR 17 with `curl https://api.github.com/repos/dappermint/winecx-gptk/pulls/17/files`. Find the file `runtime/kosmickrisp/patches/0001-kk-expose-fillModeNonSolid-through-Metal-s-triangle-.patch`. Take its added lines without the leading `+`. Save the result as the file above.
- [ ] **Step 2:** Run `sha256sum`. The result must equal `4b3b326864cd102da23a31aaae63a14fe171503d2e73ce90f4d795b19125cec6`.
- [ ] **Step 3:** Check that it applies. Fetch Mesa at the pinned commit into a temporary folder, then run `patch -p1 --dry-run` on it. It must print no "FAILED".
- [ ] **Step 4:** Add the README row:
  - Author: Nilton Perim Neto (Signed-off-by).
  - What it does: a real line fill mode through Metal. Point mode is drawn as lines.
  - Why: DXVK requires `fillModeNonSolid`.
  - License: a patch to MIT-licensed Mesa code. The repo it came from states no license, so we keep the author line unchanged.

### Task 2: Build script (windoof-wine)

**Files:**
- Create: `windoof-wine/scripts/build-kosmickrisp.sh` (with license header)

**Interfaces:**
- Consumes: the Task 1 patch, and `scripts/relocate-libs.sh` (reuse its relocation and signing approach).
- Produces: `build-kosmickrisp.sh OUT_DIR`, which writes `OUT_DIR/kosmickrisp/{lib/libvulkan.1.dylib, lib/libvulkan_kosmickrisp.dylib, share/vulkan/icd.d/kosmickrisp_icd.json, bin/kkprobe-src/}` and `OUT_DIR/build-info.txt`. Exit code non-zero means it failed.
  - `kosmickrisp_icd.json` has `"library_path": "../../../lib/libvulkan_kosmickrisp.dylib"`, relative to the JSON file.

- [ ] **Step 1:** Write the script in the style of `build.sh`:
  - `set -eo pipefail`, logs into `OUT_DIR/logs/*.log`, and `fail_log` on errors.
  - The `x86_64` check covers the stage 2 parts. The native stage runs with `arch -arm64` on Apple Silicon.
  - Stages:
    1. Fetch and check the pins (git commits).
    2. **Native tool stage.** Build Mesa (pinned commit, patched) with Homebrew llvm, libclc, spirv-llvm-translator and spirv-tools as build tools. Use `-Dvulkan-drivers= -Dgallium-drivers= -Dinstall-mesa-clc=true -Dinstall-precomp-compiler=true -Dmesa-clc=enabled -Dprecomp-compiler=enabled`, and install into `WORK/native`. If a meson option name differs at this commit, read `meson.options` and use the right one.
    3. **x86_64 deps.** Build Vulkan-Headers (CMake install), then SPIRV-Headers and SPIRV-Tools as static libraries (`-DSPIRV_SKIP_TESTS=ON`), all with `CMAKE_OSX_ARCHITECTURES=x86_64`.
    4. **x86_64 loader.** Build Vulkan-Loader (CMake, `-DBUILD_TESTS=OFF`, `-DUPDATE_DEPS=OFF`) against those headers.
    5. **x86_64 KosmicKrisp.** Build Mesa (same pinned and patched tree) with `-Dplatforms=macos -Dvulkan-drivers=kosmickrisp -Dgallium-drivers= -Dopengl=false -Dzstd=disabled -Dmesa-clc=system -Dprecomp-compiler=system`, and with `PATH` holding the native tools. Use a meson cross/native file for x86_64 (`clang -arch x86_64`, pkg-config limited to WORK). Reduce optional features until it configures, and write each disabled feature into `build-info.txt`.
    6. **Package.**
       - Copy the loader and the driver dylibs into `kosmickrisp/lib`.
       - Set the install names to `@rpath/<name>` with rpath `@loader_path`. The driver needs no loader link.
       - Write the ICD JSON with the relative `library_path`.
       - Check every Mach-O file: `lipo -archs` must say `x86_64`, and `otool -L` may only show `@rpath`, `/usr/lib` and `/System` (indented lines only, as in `verify.sh`).
       - Ad-hoc codesign.
    7. Write `build-info.txt` with all pins, the patch list and the tool versions.
- [ ] **Step 2:** Run `bash -n`, plus `shellcheck -S warning` if it is installed. Both must be clean.
- [ ] **Step 3:** In the report, list the exact meson and CMake commands and anything you had to guess. It can only run on the user's Mac.

### Task 3: Verify script and workflow (windoof-wine)

**Files:**
- Create: `windoof-wine/scripts/verify-kosmickrisp.sh` (with license header)
- Create: `windoof-wine/scripts/kkprobe.c` (with the license header as a `/* */` C comment)
- Create: `windoof-wine/.github/workflows/kosmickrisp.yml` (with license header)
- Modify: `windoof-wine/README.md` (new section "KosmicKrisp build")

**Interfaces:**
- Consumes: the Task 2 output layout.
- Produces:
  - `verify-kosmickrisp.sh DIR`, where DIR is the `kosmickrisp/` folder. It exits 0 only when every check passes.
  - A workflow that publishes release `<version>` with `windoof-kosmickrisp-<version>-x86_64.tar.xz` and its `.sha256`.

- [ ] **Step 1:** Write `kkprobe.c`.
  - It loads `libvulkan.1.dylib` with `dlopen`, using a path from argv[1], and calls `vkGetInstanceProcAddr`.
  - It creates an instance with the portability enumeration flag, enumerates the devices and prints the device name.
  - For each of `fillModeNonSolid`, `geometryShader` and `depthClipEnable` (through `VkPhysicalDeviceDepthClipEnableFeaturesEXT` in the `pNext` chain), it prints `ok: <feature>` or `FAIL: <feature>`.
  - Exit code 0 only if one device exists and all three are true. If there is no device, it exits 2 with "no Vulkan device (is there a Metal device in this session?)".
  - Write prototypes for the few Vulkan types by hand, or include Vulkan-Headers from the build. Pick one way and note it in the report.
- [ ] **Step 2:** Write `verify-kosmickrisp.sh`:
  1. The self-contained check, the same way as `verify.sh` step 1, on all Mach-O files.
  2. Compile `kkprobe.c` with `clang -arch x86_64`.
  3. Run it from another working folder (`cd /tmp`) with `VK_DRIVER_FILES=<DIR>/share/vulkan/icd.d/kosmickrisp_icd.json`, and with every other `VK_*` variable unset.
  4. Wrap the run in `perl -e 'alarm 300; exec @ARGV'`. Exit 2 maps to a clear FAIL message telling the user to run it by hand on the Mac.
  5. Print `VERIFY OK` or `VERIFY FAILED`.
- [ ] **Step 3:** Write the workflow in the style of `build.yml`.
  - `workflow_dispatch` inputs: `version`, `publish` (default true). `runs-on: self-hosted`.
  - Steps:
    1. Check inputs (version regex).
    2. Prepare the environment. Find brew and set `X86`, as in `build.yml`.
    3. Install the build tools if missing: meson, ninja, cmake, bison, flex, pkgconf, llvm, libclc, spirv-llvm-translator, spirv-tools, gh. Note that llvm and the CL tools are only used natively.
    4. Build. Verify. Package with tar, `.sha256` and notes, as in `build.yml`. Upload the artifact `kk-<version>` (logs, build-info, dist) with `if: always()`.
    5. Publish the release with `gh release create`. The notes include `build-info.txt` and the licenses: Mesa (MIT) and the Vulkan-Loader (Apache-2.0).
- [ ] **Step 4:** Add a README section covering: what it is, how to start it, that it needs Apple Silicon with macOS 26+, and what to do when the probe reports no device.
- [ ] **Step 5:** Run `bash -n` on the scripts and `gcc -fsyntax-only` on `kkprobe.c`, if the hand-written prototypes allow it. The workflow YAML must parse. Check it with a small Python `yaml` load if it is available, or else read it by eye carefully and say which one you did.

### Task 4: windoof env hygiene and per-backend env tests (Go)

**Files:**
- Modify: `internal/wine/env.go` (function `stripped`)
- Test: `internal/wine/env_test.go`, `internal/launch/run_test.go` (or the test file that covers component env today; find it with `grep -rn ExpandEnv internal --include=*_test.go`)

**Interfaces:**
- Consumes: the existing `component.ExpandEnv` and `backend.Components` (dxvk → dxvk+kosmickrisp, vulkan → kosmickrisp).
- Produces: `stripped(name)` also removes inherited `CX_LIBVULKAN`, `CX_ACTIVE_GRAPHICS_BACKEND`, `VK_ADD_DRIVER_FILES`, every `VK_LOADER_*`, and `VK_INSTANCE_LAYERS`. It keeps removing `VK_DRIVER_FILES` and `VK_ICD_FILENAMES`.

- [ ] **Step 1: Write the failing tests.**
  - `TestEnvironStripsVulkanSelection`: a base env with `CX_LIBVULKAN=/x`, `VK_LOADER_DRIVERS_SELECT=*`, `VK_ADD_DRIVER_FILES=/y` and `VK_INSTANCE_LAYERS=z`. None of them may be in `Environ`. With `Extra{"CX_LIBVULKAN": "/a b/lib"}` the output holds exactly `CX_LIBVULKAN=/a b/lib`.
  - In launch, using the fake runtime: with an index that has a `kosmickrisp` component carrying the three env entries, a `dxvk` run has all three in the fake-wine env log, with `{dir}` expanded to the installed component dir, which contains a space. A `vulkan` run also has all three. A `dxmt` run and a `wined3d` run have none of them.
- [ ] **Step 2:** Run them and see them fail. The strip test fails. The launch tests may already pass; if so, say so in the report.
- [ ] **Step 3:** Extend `stripped`.
- [ ] **Step 4:** Run them and see them pass. Then run the full checks: `gofmt`, `vet`, `test`, darwin build.

### Task 5: doctor line for KosmicKrisp (Go)

**Files:**
- Modify: `internal/doctor/doctor.go`, `internal/ui/messages.go`
- Test: `internal/doctor/doctor_test.go`

**Interfaces:**
- Produces: `checkKosmicKrisp(ix *index.Index, rts runtime.Store, comps component.Store) Check`, added after `checkD3DMetal` in `Run`. It also gets new `ui` constants: `DoctorNameKosmicKrisp = "KosmicKrisp"`, `DoctorKosmicKrispOK`, `DoctorKosmicKrispWarn` ("not installed yet; it is downloaded on the first DXVK or Vulkan game") and `DoctorKosmicKrispNone` ("the default runtime does not use DXVK").
- Rules:
  - If the default runtime's caps do not support dxvk, the check is OK with `DoctorKosmicKrispNone`.
  - If they do and `comps.Available("kosmickrisp", "")` is true, it is OK.
  - Otherwise it is Warn. It is never Fail.
  - An `ix` of nil is treated like "unknown": OK, with the same text as None.

- [ ] **Step 1:** Write the failing tests for the three cases plus nil, and update the order test.
- [ ] **Step 2:** Run them and see them fail.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** Run them and see them pass, then run the full checks.

### Task 6: Index entries and docs (data only)

**Files:**
- Modify: `index/index.toml`, `index/README.md` (only if it lists components), `README.md` (the graphics backend section)

**Interfaces:**
- Consumes: the release URL and SHA-256 of the KosmicKrisp build. **These only exist after the user has run the workflow.** So this task writes the entries **commented out** with `<url>` and `<sha256>` placeholders, plus a clear `TODO` line. The controller fills in the values after the release.

- [ ] **Step 1:** Add a commented-out `[[component]] name = "kosmickrisp"` with the exact env values from the Global constraints, `root = "kosmickrisp"` and `default = true`.
- [ ] **Step 2:** Add a commented-out new runtime entry `windoof-wine-cx26.3.0-5-vk`.
  - Its url and sha256 equal `windoof-wine-cx26.3.0-5`: `ff04e83d295b59ec08cc2a00ce37f56ff93b4588b7f080bc1818f7978fcd8968`.
  - It has `backends = ["wined3d", "dxmt", "dxvk", "vulkan"]` and `default = true`, with a note to set the -5 entry to `default = false` when this is enabled.
  - Do not change any active entry.
- [ ] **Step 3:** Check with the real index loader that the file still loads. Use a temporary test file that calls `index.Load("/workspace/index", "")` and fails on errors, then delete it again.
- [ ] **Step 4:** README:
  - Add a short paragraph: d3d9/d3d8 games use DXVK on KosmicKrisp. It needs macOS 26+ on Apple Silicon. Others keep MoltenVK.
  - How to move an old prefix: `windoof upgrade <name> --runtime windoof-wine-cx26.3.0-5-vk --components`.
  - How to force wined3d per game with `windoof.toml` `gfx = "wined3d"`.
  - Run the German-text check from CLAUDE.md.

---

**By hand on the real Mac, after all tasks:**
- Copy windoof-wine, run the workflow (version `kk27.0.0-devel-681b4df-1`, self-hosted), and get `VERIFY OK`.
- Fill the index entries (controller), then publish index v7.
- `windoof run` on a d3d9 game. The backend line says dxvk, and with `DXVK_LOG_LEVEL=info` the log shows the KosmicKrisp device.
- A DXMT game is unchanged.
