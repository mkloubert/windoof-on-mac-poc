# Steam webhelper fix Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Steam's black window is fixed by a `winmm.dll` proxy that adds `--in-process-gpu` to `steamwebhelper.exe`. windoof installs it through the `steam` profile.

**Architecture:**
- The proxy is our own C code in `windoof-wine/steamfix/`. A GitHub-hosted Ubuntu workflow builds it with mingw, tests it under Wine and publishes it.
- windoof gets one new generic component field, `prefix_from_runtime`. It copies Wine's own `winmm.dll` to `winmm_orig.dll`.
- The profile and `[steam].registry` in the index wire everything together.

**Tech Stack:** C (mingw-w64), bash, GitHub Actions (ubuntu-24.04), Go.

**Spec:** `docs/superpowers/specs/2026-11-29-steam-webhelper-design.md`. It is an addendum to `docs/superpowers/specs/2026-11-30-steam-design.md`.

## Global Constraints

- `CLAUDE.md` hard rules apply:
  - **No writing git.**
  - The license header (`LICENSE-HEADER.txt`, verbatim) goes on every new `.go`, `.c`, `.h` and `.sh` file and every workflow. Use `//` in C and Go, `#` in shell and YAML.
  - Simple English everywhere.
  - User strings go in `internal/ui/messages.go`.
- Exact values:
  - The proxy adds ` --in-process-gpu`.
  - It acts only when all of these are true: the exe base name is `steamwebhelper.exe` (case-insensitive), the command line has no `--type=`, and the flag is not there yet.
  - It forwards every export to `winmm_orig`. It is 64-bit only.
  - Release tag `whfix-<n>`, first `whfix-1`. Asset `windoof-steam-webhelper-whfix-1.tar.xz` with top folder `steam-webhelper/`. It contains `x86_64-windows/winmm.dll`, `LICENSE` and `README.md`, plus a `.sha256` file next to it.
  - Registry: `HKEY_CURRENT_USER\Software\Wine\AppDefaults\steamwebhelper.exe\DllOverrides`, `winmm`, `REG_SZ`, `native,builtin`.
  - Component name `steam-webhelper`. The profile `steam` lists `["dxmt", "dxvk", "kosmickrisp", "steam-webhelper"]`. `[steam].revision = 2`.
  - New field `prefix_from_runtime = [ { from = "lib/wine/x86_64-windows/winmm.dll", to = "x86_64/winmm_orig.dll" } ]`.
- The steamfix workflow runs on `ubuntu-24.04`, never self-hosted.
- Go checks before DONE: `gofmt -l .` is empty, `go vet ./...`, `go test -count=1 ./...` and `GOOS=darwin GOARCH=arm64 go build ./cmd/...`.

## Review Focus

1. **A new `winmm` export list.** The `.def` must match the `winmm.spec` of the Wine version in our runtime. The generator plus a check step catch any drift (Task 1).
2. **`GetCommandLineA` and `GetCommandLineW` under Wine.** Both must return the new line after the patch. The workflow test under Wine checks both (Task 1).
3. **Children and other programs** (`--type=renderer`, `other.exe`) must stay unchanged. Tested in the workflow (Task 1).
4. **`prefix_from_runtime` with bad paths** (`..`, an absolute path, a backslash, a name that clashes with `prefix_dlls`). The index load must reject them (Task 2).
5. **An existing frozen steam prefix without the new member.** It must keep working, show the upgrade hint and never change by itself (Task 3).

---

### Task 1: The proxy DLL and its workflow (`windoof-wine`)

**Files:**
- Create: `windoof-wine/steamfix/winmm-proxy.c`, `windoof-wine/steamfix/gen-def.sh`, `windoof-wine/steamfix/winmm.def` (generated, checked in), `windoof-wine/steamfix/build.sh`, `windoof-wine/steamfix/test/cmdline.c`, `windoof-wine/steamfix/test/run-tests.sh`, `windoof-wine/steamfix/README.md`, `windoof-wine/.github/workflows/steamfix.yml`
- Modify: `windoof-wine/README.md` (a short section that links `steamfix/`)

**Interfaces:**
- Produces: the release `whfix-1` with the asset layout from the global constraints.
- `gen-def.sh <path to winmm.spec>` writes `winmm.def`. Each export forwards to `winmm_orig.<name>`, by ordinal where the spec gives one. Wine's `winmm.spec` comes from the CrossOver source that `windoof-wine` builds. Find out how the repo gets that source (see `scripts/build.sh`). The workflow must be able to fetch the same spec with a pinned checksum, or the spec is copied into `steamfix/` with its source noted.
- `build.sh [out]` builds `out/steam-webhelper/x86_64-windows/winmm.dll` with `x86_64-w64-mingw32-gcc -O2 -s -shared -static-libgcc -Wl,--no-insert-timestamp`. It also builds the test program.
- `test/run-tests.sh` runs the test program under `wine` in a temporary prefix. The proxy is installed as `system32\winmm.dll`, and Wine's builtin `winmm.dll` as `winmm_orig.dll`. The override is set for `steamwebhelper.exe` only. The script asserts:
  - a copy named `steamwebhelper.exe` prints a W and an A command line, both with `--in-process-gpu`, exactly once;
  - `steamwebhelper.exe --type=renderer` prints its line unchanged;
  - `other.exe` prints its line unchanged, even with the proxy loaded;
  - running it twice does not add the flag twice.

- [ ] **Step 1:** Write `test/cmdline.c` and `test/run-tests.sh` first. The tests must fail with a stub proxy that does nothing.
- [ ] **Step 2:** Write `winmm-proxy.c`. Make `GetCommandLineW` and `GetCommandLineA` both return the new line. Wine's kernelbase caches the pointers, so changing the PEB is not enough. Document the way you chose in a comment.
- [ ] **Step 3:** Write `gen-def.sh` and generate `winmm.def`. Write `build.sh`.
- [ ] **Step 4:** Write `steamfix.yml`:
  - `workflow_dispatch` with the inputs `version` (for example `whfix-1`) and `publish`;
  - runs on `ubuntu-24.04`;
  - installs `gcc-mingw-w64-x86-64` and `wine` (wine64) with apt;
  - checks that `winmm.def` matches `gen-def.sh` output;
  - builds, runs `test/run-tests.sh`, then packs `windoof-steam-webhelper-<version>.tar.xz` and its `.sha256`;
  - uploads them as an artifact, and creates the GitHub release when `publish` is true. The notes give the index snippet.
- [ ] **Step 5:** Run locally whatever this Linux container can run: `bash -n` on every script, a YAML parse, the shellcheck style. There is no mingw here. Say clearly what was only written and what was run.
- [ ] **Step 6:** Write `steamfix/README.md` (what it is, why, credit to homecla/sommelier, how to build and release) and the link in `windoof-wine/README.md`.

### Task 2: `prefix_from_runtime` (`internal/index`, `internal/component`)

**Files:**
- Modify: `internal/index/index.go`, `internal/component/overlay.go` (`InstallPrefixDLLs`, `RestorePrefixDLLs`, `RestorePrefixDLLsOnly`), `internal/launch/run.go` (pass the runtime dir where needed), `internal/ui/messages.go`, `index/README.md`
- Test: `internal/index/index_test.go`, `internal/component/component_test.go`, `internal/launch/run_test.go`

**Interfaces:**
- `index.ComponentManifest.PrefixFromRuntime []FileMap` (toml `prefix_from_runtime`).
  - `From` is a safe relative path, checked like the other paths in the same loop (index.go ~205).
  - `To` must be `x86_64/<name>.dll` or `i386/<name>.dll`, with `<name>` matching the existing DLL-name rule.
  - `To`'s base name must not equal a `prefix_dlls` base name of the same component, for the same arch.
- Install: on every run, next to `prefix_dlls`, copy `<runtime dir>/<From>` to `system32` (`x86_64`) or `syswow64` (`i386`) under `To`'s base name. This uses the base runtime dir `rt.Dir`, not the overlay, the same as `RestorePrefixDLLs`. The copy goes through a temp file and a rename. If `From` is missing, return an error.
- Restore, when the component is unused: remove each `To` file only if it is byte-identical to `<runtime>/<From>`. Never remove other files.
- Profile filters (`ProfileFilter.PrefixDLLs`) do not apply to `prefix_from_runtime`. Document this in `index/README.md`.

- [ ] **Step 1:** Failing tests:
  - `TestLoadPrefixFromRuntime` with bad cases: `..`, an absolute path, a backslash, a bad arch, a clash with `prefix_dlls`;
  - `TestInstallPrefixFromRuntime`: the file is copied and updated when the runtime file changes;
  - `TestRestorePrefixFromRuntime`: an identical file is removed, a changed file is kept;
  - `TestRunSteamProfileFromRuntime` in launch: with a profile member that has the field, `system32/winmm_orig.dll` exists after a run.
- [ ] **Step 2:** Implement.
- [ ] **Step 3:** Run all checks.

### Task 3: Upgrade hint, doctor and docs (`internal/steamapp`, `internal/doctor`, `README.md`)

**Files:**
- Modify: `internal/steamapp/open.go` (or wherever Open builds the profile env), `internal/doctor/doctor.go`, `internal/cli/doctor.go` if needed, `internal/ui/messages.go`, `README.md`
- Test: `internal/steamapp/open_test.go`, `internal/doctor/doctor_test.go`

**Interfaces:**
- `steam open` and `steam run`:
  - When the index has a profile named by `st.Profile` and it lists a component that `st.ProfileComponents` lacks, print one warning to `Warn`: `ui.MsgSteamProfileOutdated(missing []string)`. It says: "run `windoof upgrade steam` to add: <names>".
  - Nothing in the prefix changes. Without an index there is no hint.
- doctor Steam check: Warn when the steam prefix exists, its pinned profile lacks a component of the index profile, and the fix is `windoof upgrade steam`. Otherwise nothing changes. The doctor may read the index only from the local cache (no network).
- README, Steam section: one paragraph:
  - what the black window was and that windoof fixes it with a small DLL only for Steam's browser;
  - that Steam's files are not changed;
  - that existing steam prefixes need `windoof upgrade steam` once.

- [ ] **Step 1:** Failing tests:
  - `TestOpenWarnsOutdatedProfile`;
  - `TestOpenNoHintWhenCurrent`;
  - `TestDoctorSteamOutdatedProfile`.
- [ ] **Step 2:** Implement, then run all checks.

### Task 4: Index v11 (after the user published `whfix-1`)

This runs only after the user has run `steamfix.yml` and given the release URL and sha256.

**Files:**
- Modify: `index/index.toml`, `index/README.md`

- [ ] **Step 1:** `version = 11`:
  - add the `steam-webhelper` component with the exact values from the global constraints and the real sha256;
  - add it to the profile `steam`;
  - add the AppDefaults value to `[steam].registry` and set `revision = 2`.
- [ ] **Step 2:** A throwaway test loads `/workspace/index` with no errors. Delete it afterwards. Run all checks.
