# GOG installers with innoextract: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `windoof install setup_game.exe --name game` unpacks Inno Setup (GOG) installers with innoextract into the prefix and registers the game's main exe, without running the installer in Wine.

**Architecture:**
- Detection has two stages. The first is `peinfo.IsInnoSetup`, which is cheap. The second is `innoextract --list`, which is the final check.
- The unpacking flow is a new file `internal/install/inno.go`, with a fake `innoextract` script for tests.
- `install.Run` gets an `Options` struct that carries `--run-installer` and the tool lookup.
- `doctor` gains an innoextract check.

**Tech stack:** Go 1.25, cobra, saferwall/pe (already used by `peinfo`), encoding/json.

**Spec:** `docs/superpowers/specs/2026-11-29-gog-innoextract-design.md`. It extends section 6.4 of `docs/superpowers/specs/2026-11-28-windoof-design.md`.

## Global constraints

- Hard rules from `CLAUDE.md` apply.
  - No writing git. Leave the changes in the working tree and do not commit.
  - Every new `.go` file and script starts with `LICENSE-HEADER.txt`.
  - Use simple English everywhere.
  - All user-facing strings go in `internal/ui/messages.go`.
- innoextract comes from `PATH` only (`exec.LookPath("innoextract")`). Never download it.
- The innoextract call is `innoextract --silent --exclude-temp --output-dir <tmp> <setup>`. The check call is `innoextract --list --silent <setup>`. The version call is `innoextract --version`.
- Unpack only into `<prefix>/drive_c/.windoof-unpack-<random>`. Only `<tmp>/app` is used. The target is `<prefix>/drive_c/GOG Games/<Title>`. Never overwrite an existing target.
- Reject any symlink in `<tmp>/app` that leaves `<tmp>/app`. Use the same check as `download.Extract`.
- Tests never call real innoextract or Wine. They use a fake script.
- Before you say a task is done, all of these must pass: `gofmt -l .` (empty), `go vet ./...`, `go test -count=1 ./...`, and `GOOS=darwin GOARCH=arm64 go build ./cmd/...`.

## Review focus

1. **GOG title with `/`, `:` or umlauts (`Ötzi: Teil 2/3`):** the folder name must stay safe and readable, with no path escape. Covered by the `safeTitle` tests in Task 3.
2. **The `-1.bin` parts sit in a folder with spaces (`~/Downloads/Mein Spiel/`):** innoextract must get the real path, and `cmd.Dir` must be the setup's folder. Covered in Task 4 (fixture path "Mein Setup").
3. **A second `install` with the same name or title:** stop with "target folder exists", and leave nothing behind. Covered in Task 4.
4. **innoextract fails halfway:** the temporary folder is removed, and no app is registered. Covered in Task 4.
5. **An ordinary (non-Inno) setup.exe:** it takes the old Wine path unchanged. Covered by the existing tests plus Task 4.

---

### Task 1: Detect Inno Setup in `peinfo`

**Files:**
- Modify: `internal/peinfo/peinfo.go`
- Test: `internal/peinfo/peinfo_test.go` (add tests). Build test PE bytes as the existing tests do.

**Interfaces:**
- Produces: `func IsInnoSetup(path string) (bool, error)`. It returns `false, nil` for a valid PE that is not Inno, and an error only when the file cannot be read.

- [ ] **Step 1: Write the failing tests.**
  - `TestIsInnoSetupVersionComment` uses a PE whose version resource Comments or FileDescription contains "Inno Setup". The expected result is `true`.
  - `TestIsInnoSetupLoaderMagic` uses a PE that contains the Inno loader signature `rDlPtS` (setup loader offset table). The expected result is `true`.
  - `TestIsInnoSetupPlainExe` uses an ordinary test PE. The expected result is `false, nil`.
  - `TestIsInnoSetupNotPE` uses a text file. The expected result is `false` and no panic.
- [ ] **Step 2: Run the tests and see them fail.**
  - Run `go test ./internal/peinfo -run IsInno -v`. They fail because the function is undefined.
- [ ] **Step 3: Implement `IsInnoSetup`.**
  - Read the version resources with saferwall (`ParseVersionResources`, keys `Comments`, `FileDescription`, `ProductName`) and match "Inno Setup" ignoring case.
  - Else scan the file for `rDlPtS`. Read it in chunks, not the whole multi-GB file. The signature lives in the first few MB, so scanning the first 8 MiB is enough.
  - Use the same `recover` guard as `parseImportsAndProduct`.
- [ ] **Step 4: Run the tests and see them pass.**

### Task 2: Export the symlink check from `download`

**Files:**
- Modify: `internal/download/extract.go`
- Test: `internal/download/download_test.go`

**Interfaces:**
- Produces: `func VerifySymlinks(root string) error`. This is the current `verifySymlinks`, renamed. `Extract` keeps using it.

- [ ] **Step 1:** Rename the function, fix its call sites and doc comment, and add `TestVerifySymlinksRejectsEscape`. It covers a link to `../x` and an absolute link, and both must fail.
- [ ] **Step 2:** Run `go test ./internal/download -v`. All tests must pass.

### Task 3: GOG info and safe titles

**Files:**
- Create: `internal/install/inno.go` (with license header)
- Test: `internal/install/inno_test.go`

**Interfaces:**
- Produces:
  - `type gogTask struct{ Path, Arguments, WorkingDir string }`
  - `func gogInfo(dir string) (title string, task gogTask, ok bool, err error)`. It reads the first `goggame-*.info` in `dir`. The JSON fields are `name` and `playTasks[]` with `isPrimary`, `type`, `path`, `arguments` and `workingDir`. It picks the task with `isPrimary == true && type == "FileTask"`. `ok` is false when there is no file or no such task. Broken JSON gives an error.
  - `func safeTitle(s string) string`. It replaces `/ \ : * ? " < > |` and control characters with a space, collapses runs of spaces, and trims spaces and dots. If the result is empty, it returns "".

- [ ] **Step 1: Write the failing tests.**
  - `TestGogInfoPrimaryTask` checks title "DOOM II" and path "DOOM II.exe".
  - `TestGogInfoNoFile` checks `ok == false` and no error.
  - `TestGogInfoNoPrimary` checks `ok == false`.
  - `TestGogInfoBadJSON` checks that an error is returned.
  - `TestSafeTitle` is table-driven: `"Ötzi: Teil 2/3"` becomes `"Ötzi Teil 2 3"`, `"  ..x.. "` becomes `"x"` (leading and trailing dots and spaces are trimmed; Windows does not allow trailing dots), `"../.."` becomes `""`, and `"Ünïcödé"` stays unchanged.
- [ ] **Step 2:** Run them and see them fail.
- [ ] **Step 3:** Implement both functions.
- [ ] **Step 4:** Run them and see them pass.

### Task 4: Inno flow in `install.Run`, CLI flag and texts

**Files:**
- Modify: `internal/install/inno.go`, `internal/install/install.go`, `internal/cli/install.go`, `internal/ui/messages.go`
- Test: `internal/install/install_test.go`, `internal/install/inno_test.go`

**Interfaces:**
- Consumes: `peinfo.IsInnoSetup` (Task 1), `download.VerifySymlinks` (Task 2), and `gogInfo`/`safeTitle` (Task 3).
- Produces:
  - `type Options struct { RunInstaller bool; LookPath func(string) (string, error) }`. A nil `LookPath` means `exec.LookPath`.
  - `func Run(ctx context.Context, d launch.Deps, setup, name string, choose func([]string) (string, error), opts Options) (apps.App, error)`. This is the new signature, and every caller is updated.
  - `func unpackInno(ctx context.Context, tool, setup, prefixDir, name string, log io.Writer) (winPath string, opts []string, err error)`. It returns the Windows path when `gogInfo` found one. Otherwise it returns the candidate exe list for `choose`.
  - New `ui` texts:
    - `MsgInstallUnpacking(setup, name string) string`
    - `ErrInnoextractMissing() error`. It mentions `brew install innoextract` and `--run-installer`.
    - `ErrInnoUnsupported(version string) error`
    - `ErrInstallTargetExists(path string) error`
    - `ErrInnoNoApp() error`, for when there is no `app/` folder after unpacking.
- Flow inside `run()`, after `launch.Prepare`:
  1. If `!opts.RunInstaller` and `peinfo.IsInnoSetup(setup)` is true, take the Inno path. Otherwise take the old Wine path unchanged.
  2. On the Inno path:
     - Look up the tool. If it is missing, return `ErrInnoextractMissing`.
     - Run `--list --silent`. A non-zero exit returns `ErrInnoUnsupported(<first line of --version>)`.
     - Create the temporary folder, extract, and check that `<tmp>/app` exists.
     - Run `VerifySymlinks(<tmp>/app)`.
     - Get the title from `gogInfo(<tmp>/app)`, else `safeTitle(name)`.
     - The target is `drive_c/GOG Games/<title>`. If it exists, return `ErrInstallTargetExists`.
     - `os.Rename` the app folder to the target and remove the temporary folder. A `defer` removes the temporary folder on every error.
  3. Program selection:
     - With a GOG task, the Windows path is `C:\GOG Games\<title>\<path with \>`.
     - Without one, collect the `*.exe` files in the target's top folder, without `unins*`/`uninstall*` and without the helper names `UnityCrashHandler32.exe`, `UnityCrashHandler64.exe`, `dxsetup.exe` and `vcredist*.exe`. Then call `choose` with the sorted list. If there is exactly one, take it without asking.
     - If a GOG task has non-empty `Arguments`, write one line to the log.
  4. Register the app as today.
  - The innoextract stdout and stderr go to the install log. `cmd.Dir` is the setup's folder.
- Test helper: `fakeInnoextract(t) (dir string)`. It writes an executable `innoextract` shell script, and the test puts that `dir` into `Options.LookPath`. The script's behavior is controlled through environment variables:
  - `FAKEINNO_LIST_EXIT` sets the exit code of `--list`.
  - `FAKEINNO_TREE` is a directory whose contents are copied to `<output-dir>/app`.
  - `FAKEINNO_EXIT` sets the exit code of the extraction.
  - `FAKEINNO_LOG` is where argv is logged.
  - The script prints `innoextract 1.9` for `--version`.
  - The test setup file must make `IsInnoSetup` true. Write the `rDlPtS` bytes after a minimal PE.

- [ ] **Step 1: Write the failing tests.**
  - `TestInstallInnoGOG`: the tree has `goggame-1.info` and `DOOM II.exe`. The app is `C:\GOG Games\DOOM II\DOOM II.exe`, and the file exists in the prefix. The fake log shows `--exclude-temp --output-dir` inside `drive_c`. No temporary folder is left. The fake wine log shows no setup run.
  - `TestInstallInnoNoInfoChoose`: there is no info file and the tree has `a.exe`, `b.exe` and `unins000.exe`. `choose` gets `[...a.exe, ...b.exe]`.
  - `TestInstallInnoTargetExists`: a second install with the same title returns `ErrInstallTargetExists`, and no temporary folder is left.
  - `TestInstallInnoSymlinkEscape`: the tree contains `link -> ../../outside`. The result is an error, no app is registered, and nothing is moved.
  - `TestInstallInnoMissingTool`: `LookPath` returns an error. The result is `ErrInnoextractMissing`.
  - `TestInstallInnoUnsupported`: `FAKEINNO_LIST_EXIT=1`. The error text contains "1.9".
  - `TestInstallInnoExtractFails`: `FAKEINNO_EXIT=2`. The result is an error, no temporary folder is left, and no app is registered.
  - `TestInstallInnoRunInstallerFlag`: `RunInstaller: true` takes the Wine path, and the fake wine log shows the setup.
  - Existing tests are updated to the new `Run` signature, with `Options{}`. Their behavior is unchanged.
- [ ] **Step 2:** Run `go test ./internal/install -v` and see the new tests fail.
- [ ] **Step 3:** Implement the flow, the `ui` texts and the CLI flag:
  - `cmd.Flags().Bool("run-installer", false, "run the setup program in Wine, even for Inno Setup (GOG) installers")`
  - Pass `install.Options{RunInstaller: ...}`.
- [ ] **Step 4:** Run all tests, `go vet ./...` and `gofmt -l .`. All must be clean.

### Task 5: `doctor` innoextract check

**Files:**
- Modify: `internal/doctor/doctor.go`, `internal/doctor/system_darwin.go`, `internal/doctor/system_other.go`, `internal/ui/messages.go`
- Test: `internal/doctor/doctor_test.go`

**Interfaces:**
- Produces:
  - The `System` interface gets a new method `Innoextract() (version string, ok bool)`. On darwin it uses `exec.LookPath` plus the first line of `innoextract --version`. The fake systems in the tests implement it.
  - `ui.DoctorNameInnoextract = "innoextract"`, `ui.DoctorInnoextractOK(version)`, `ui.DoctorInnoextractMissing` ("only needed for GOG installers"), and `ui.DoctorInnoextractFix` ("brew install innoextract").
- The check is `checkInnoextract(sys)`. It returns OK with the version when found, else **Warn** (never Fail) with the fix text. Add it to the list in `Run` after `checkD3DMetal`.

- [ ] **Step 1:** Write the failing tests: `TestInnoextractFound` (OK, the detail contains "1.9") and `TestInnoextractMissing` (Warn, the fix contains "brew install innoextract").
- [ ] **Step 2:** Run them and see them fail.
- [ ] **Step 3:** Implement the check.
- [ ] **Step 4:** Run them and see them pass. Also run `GOOS=darwin GOARCH=arm64 go build ./cmd/...`.

### Task 6: Docs

**Files:**
- Modify: `README.md` (the `install` section) and `docs/superpowers/specs/2026-11-28-windoof-design.md` (section 6.4)

- [ ] **Step 1:** In the README `install` section:
  - Add a GOG paragraph. It covers what happens, `brew install innoextract`, that the `-N.bin` parts must be next to the setup, `--run-installer`, and where the game lands (`C:\GOG Games\<Title>`).
- [ ] **Step 2:** In spec 6.4, add one paragraph: Inno Setup installers are unpacked with innoextract (see `2026-11-29-gog-innoextract-design.md`), and `--run-installer` keeps the old way.
- [ ] **Step 3:** Run the German-text grep from CLAUDE.md on the changed files. It must find nothing.

---

**Checked by hand on a real Mac (after all tasks):**
- `brew install innoextract`, then `windoof doctor` shows innoextract with its version.
- `windoof install ~/Downloads/setup_doom_ii_*.exe --name doom2-gog` registers `C:\GOG Games\DOOM II\DOOM II.exe`.
- `windoof run doom2-gog` starts the game.
