# CLAUDE.md — WinDoof

WinDoof (`windoof`) is a Go CLI that runs Windows games and apps on Apple Silicon macOS, in the spirit of Valve's Proton / umu-launcher. One command (`windoof run Game.exe`) hides runtime download, prefix setup, graphics backend choice and per-title fixes.

windoof is an **orchestrator**. It does not build Wine. It downloads third-party Wine builds and graphics layers (DXMT, DXVK + KosmicKrisp) and uses D3DMetal from the user's own Apple GPTK. All sources, checksums, capabilities and file layouts come from a **signed index**. The Go code stays generic.

Repository: https://github.com/mkloubert/windoof-on-mac-poc (Go module `github.com/mkloubert/windoof-on-mac-poc`). The index lives in a separate repo: https://github.com/mkloubert/windoof-index (`index.DefaultURL`).
The index *source* lives in `index/` (index.toml + fixes/, see `index/README.md`); it is packed and signed with `make index-tarball` / `make sign-index` and published as release assets of the index repo.

Read these before changing behavior:
- Spec (the authority): `docs/superpowers/specs/2026-11-28-windoof-design.md`
- v1 plan (history and rationale): `docs/superpowers/plans/2026-11-28-windoof-v1.md`
- User docs: `README.md`
- Quick reference wiki: `wiki/` (a clone of the GitHub wiki `windoof-on-mac-poc.wiki.git`, git-ignored here, see "Wiki" below)

If code, spec and this file disagree, the spec wins. Fix the code, or ask the user before you change the spec.

---

## Hard rules (never break these)

1. **No writing git.** Never run `git commit`, `add`, `push`, `branch`, `checkout -b`, `stash`, `reset`, `rebase`, `tag`, `config`, `worktree add`, or `init`. Read-only git (`status`, `diff`, `log`, `show`) is fine. Leave changes in the working tree and report what changed. This also applies to every subagent you start.
2. **License header on every own source file.**
   - The license is AGPL-3.0-or-later (`LICENSE`).
   - Every `.go` file, script and Makefile starts with the text of `LICENSE-HEADER.txt`, verbatim, as a comment: `//` in Go (a bare `//` for empty lines), `#` in Makefile and shell. Then one blank line.
   - Do not add the header to `.toml` testdata, `go.mod`, `go.sum` or docs.
   - Never edit `LICENSE` or `LICENSE-HEADER.txt`.
3. **Simple English everywhere.** Code, comments, test names, docs and all CLI output use short sentences and common words.
4. **User-facing strings live in `internal/ui/messages.go`.** Error texts, status lines and prompts go there. `ui` imports only the standard library. Other packages wrap errors with `%w` and add no new prose. Cobra `Use`/`Short`/flag help texts may stay in `internal/cli`.
5. **Never redistribute Apple binaries.** windoof never downloads D3DMetal. It only imports it from a GPTK the user provides (`windoof setup-gptk`).
6. **Download only what the signed index lists with a SHA-256.** The only exceptions are `--runtime path:/…` and `fixes/local/`. Never add a code path that downloads unverified data.
7. **Prefixes are frozen.**
   - A prefix keeps its runtime ID and pinned component versions until the user runs `windoof upgrade`.
   - An index update must never break an existing prefix. Locally installed pinned versions are used even if the index dropped them.
   - Never change the auto-prefix naming or hashing (`internal/prefix/name.go`) without a migration. Changing it orphans users' prefixes and saves.
8. **Fix entries from the index cannot run code.**
   - Fields are declarative only: no scripts.
   - `env` is checked against an allowlist, and the denylist (`DYLD_*`, `LD_*`, `WINEDLLPATH`, `PATH` …) always wins.
   - `dll_overrides` accepts modes only, never paths.
   - Registry values are shape-checked (no control characters, no `[`/`]` in keys or names), and autostart and persistence keys are denied.
   - If you add a fix field, add validation for it in `internal/fixes/validate.go` with tests.
   - User-owned files (`windoof.toml`, `config.toml`) are not restricted by the allowlist.
9. **Destructive actions need care.** Anything that calls `os.RemoveAll` must check its path first, using the safe-name and safe-relative checks in `internal/index`. Do not delete user data, prefixes or the build output without the user's OK.

---

## Build, test, run

```sh
export PATH=$HOME/sdk/go/bin:$HOME/go/bin:$PATH   # dev container: Go lives here
export GOFLAGS=-buildvcs=false                    # VCS stamping fails here (no commits yet)

go build ./...
go vet ./...
go test -count=1 ./...
gofmt -l .                                        # must print nothing
GOOS=darwin GOARCH=arm64 go build ./cmd/...       # the real target must compile

make build      # dist/windoof for darwin/arm64; needs INDEX_PUBKEY unless VERSION=dev
make test
make index-tarball INDEX_DIR=index
make sign-index SIGN_KEY=<path to .key> INDEX_FILE=index.tar.gz
```

- Development and CI run on **Linux**. Every package except the `*_darwin.go` files must build and pass its tests on Linux and macOS.
- Darwin-only behavior goes behind small interfaces or functions (`doctor.System`, `cloneTree`, `MountDMG`/`PlutilVersion`), so the logic can be tested on Linux.
- Tests never call real Wine. They use `internal/testutil.FakeRuntime`: shell scripts `bin/wine` and `bin/wineserver` that log argv and env as JSON lines to `$FAKEWINE_LOG`.
  - `FAKEWINE_EXIT` sets the exit code.
  - `FAKEWINE_STDERR` sets the stderr text.
  - `FAKEWINE_ON_RUN` runs a hook for `.exe` arguments.
- Anything that needs real Wine, a real Mac or real GPTK is checked by hand. See plan Task 15. Say clearly when something is "compiled, not run".

---

## Architecture map

```
cmd/windoof          main: wires internal/cli, exits with the Windows program's exit code
cmd/windoof-sign     keygen (never overwrites) + ed25519 signing of index.tar.gz

internal/paths       data layout (~/Library/Application Support/windoof, WINDOOF_HOME), flock helpers, LockShared
internal/ui          ALL user-facing strings
internal/config      Settings + Merge (layer order), config.toml (Global), windoof.toml
internal/fixes       fix entry schema, Validate (allowlists/denylists), DB.Lookup (local > index; sha > name)
internal/peinfo      PE arch, imports (saferwall/pe; stdlib ImportedLibraries is a stub), product name
internal/backend     Detect (imports → backend), Choose (capabilities + availability + fallback chain), Components
internal/download    verified Fetch (cache by sha), atomic Extract (tar.gz/tar.xz/zip, symlink-escape safe)
internal/index       signed index: manifests, capabilities, Updater (24h throttle, offline cache, signature check)
internal/runtime     Runtime, Sources (index, path:), Store (Ensure/Load/Install/Remove)
internal/component   graphics components, runtime overlays (.complete marker), prefix DLL install, GPTK import
internal/wine        Env → environment (strips inherited WINE*/DYLD_*), Command/Server, ZPath, InstallerResult, Log
internal/prefix      names (AutoName/ValidName), State (prefix.json), Manager, locks (prefix, running, idle), Create, ApplyStateful/ApplyUserSettings, RegFile, Backup/Rollback
internal/deps        dependency verbs from the index (+ winetricks fallback)
internal/apps        apps.json registry (name → prefix + Windows path), WinToUnix
internal/lnk         minimal MS-SHLLINK parser (never panics)
internal/launch      `run` end to end: Prepare, EnsureRuntime, OpenLog, Run
internal/install     installer flow with Start Menu/Desktop shortcut diff (skips uninstallers)
internal/upgrade     explicit prefix upgrade with backup; refuses while the program runs
internal/doctor      environment checks (System interface; darwin impl in system_darwin.go)
internal/cli         cobra commands, shared wiring (deps_wiring.go), name resolution (names.go)
internal/testutil    FakeRuntime, ReadWineLog
```

Key flows:
- **`run`** follows spec section 6.2.
  - Resolve the target, pick the prefix, look up the fix entry, then merge settings.
  - Merge order: defaults < config.toml defaults < fix entry < windoof.toml < CLI flags.
  - Ensure the runtime (existing prefix: same ID, reinstalled if missing), then ensure the prefix.
  - Choose the backend, then set up components (pinned versions, overlay, prefix DLLs on every run).
  - Apply stateful fixes once per revision, plus user deps and windows_version.
  - Release the prefix lock, hold the shared "running" lock, start the program, and pass its exit code through.
- **Locking:**
  - The prefix lock (`<prefix>.lock`) covers prepare, install, deps and upgrade.
  - The running lock (`<prefix>.running`) is shared while a program runs. `upgrade`, `--rollback` and `rm` refuse while it is held. `kill` does not.
  - The shared data lock (`Root/.install.lock`) covers runtime and component installs, overlays, GPTK import and the index swap.
  - `apps.json.lock` covers registry writes.
  - Never take the shared lock inside another region that already holds it.
- **Path forms:** the program wine starts is passed as a unix path. File paths passed as *arguments* to Windows programs (`msiexec /i`, `cmd /c`, `regedit /S`) use `wine.ZPath` (`Z:\…`).
- **Logs:** wine and tool output goes to `logs/<prefix>/<stamp>.log`. Step errors name the log path, and only the 10 newest logs are kept.

---

## How to extend (patterns to follow)

These are the expected ways to grow windoof. Prefer them over new mechanisms.

- **New runtime source** (own Wine builds, ARM64/FEX builds without Rosetta, …): implement `runtime.Source`, or add manifests to the index. Describe what the source can do in `Capabilities`. Do not special-case runtimes in `launch`.
- **New graphics backend:** add a `config.Backend` constant, map it in `backend.Components` and in the fallback chain in `backend.Choose`, and describe its files in the index (`prefix_dlls`, `runtime_files`, `env`, `overrides`). Per-backend file layouts belong in index data, not Go code.
- **New fix field:** extend `config.Settings` or `fixes.Entry`, and validate it in `fixes.Validate`. Decide whether it is *stateless* (applied every run, `Entry.Stateless`) or *stateful* (applied once and recorded with a revision in `prefix.State`). Document it in the README.
- **New dependency verb:** index data only (`[[dep]]`, several entries per verb run in order). No Go change.
- **New command:** one file in `internal/cli`. Reuse `newLaunchDeps` / `newLocalDeps` and `resolvePrefix`. Commands that do not need the network must not load the index (use `newLocalDeps`). Print the main output to `cmd.OutOrStdout()` and warnings to stderr.
- **Steam (planned Phase 2, spec 6.13):** write its own short design first. The outline is a shared persistent `steam` prefix, `windoof steam install`, and `windoof steam run <appid>`, with fix lookup by `steam_appid`. Build it on `launch`/`prefix`, not beside them.
- **Translations:** keep all strings in `ui`. A future i18n layer replaces the `ui` constants and functions. Do not scatter translated text elsewhere.

Flexible (your judgment, keep it consistent): internal names, file splits inside a package, test helpers, log formats, CLI table layout, and new `ui` wording, as long as it stays simple English.

Not flexible without asking the user: the hard rules above, the index trust model (signature + SHA-256), the data directory layout, the prefix naming scheme, and the meaning of existing CLI commands and flags.

---

## Working style for this repo

- Keep changes focused. Write tests first for behavior changes, and keep them on the fake runtime. Test edge cases: paths with spaces, umlauts and other Unicode, concurrent runs, interrupted downloads, bad index data and non-PE files.
- Before you claim something is done: `gofmt -l .`, `go vet ./...` and `go test -count=1 ./...` must be clean. The darwin cross-build must compile. Every new file needs the license header, and the grep for German text must return nothing.
- Report honestly what was only compiled and what was run, and what still needs a real Mac.
- The user communicates in German. Answer the user in German, but write code and docs in English.

## Wiki

`wiki/` is the GitHub wiki of this repo (its own git repo, `git@github.com:mkloubert/windoof-on-mac-poc.wiki.git`). It is a quick reference in simple English: commands, settings, fixes, Steam, graphics, runtimes, data directory, troubleshooting, and one page per game.

- **After every change, check whether the wiki needs an update.** This covers code changes (commands, flags, settings, fix fields, paths, behavior), index changes (runtimes, components, fixes) and things learned while helping the user (a game problem, its cause, its fix or workaround, settings the user must set by hand, ways to collect evidence).
- New game knowledge goes on the game's page `Game-<Name>.md` (layout in `Games.md`). Add the game to `Home.md`, `Games.md` and `_Sidebar.md`. Each new symptom also gets a row in `Troubleshooting.md`.
- Write only what is checked: say "not tested yet" for anything not confirmed on a real Mac.
- Page names are file names with `-` for spaces. Links use `[text](Page-Name)`.
- The no-git-writes rule applies to `wiki/` too. Leave changes in its working tree and tell the user which pages changed.
