# Steam webhelper fix: design addendum

Addendum to `2026-11-30-steam-design.md` (the Steam design). It fixes the
black Steam window found in the first hand test on a Mac.

## Intent

Steam's window stays black under Wine on macOS. Steam starts, logs in to
its servers and creates its windows, but nothing is drawn. The user must
see and use the Steam UI (path A of the Steam design). Without that fix,
the Mac app is useless.

## Facts this design rests on (hand test 2026-11-29)

- The window is black with windoof's profile (DXMT, DXVK, KosmicKrisp)
  **and** with plain Wine (`cx26.3.0-5-vk`, no overlay, no env). So the
  graphics layers are not the cause.
- Steam already starts its browser (`steamwebhelper.exe`, CEF 126) with
  `--disable-gpu --disable-gpu-compositing` (from `-cef-disable-gpu`). It
  is still black.
- Chromium draws in a separate process (the GPU process) into a window that
  the browser process owns. Wine's macOS driver cannot show what one
  process draws into a window of another process. (Same cause as the
  Wayland driver bug 56014 in Wine's bug tracker.)
- `--in-process-gpu` moves that drawing into the browser process.
- `steam.exe -cef-in-process-gpu` does **not** reach the browser. The
  `webhelper.txt` start line has no `--in-process-gpu`.
- Test with the `winmm.dll` proxy of homecla/sommelier (release
  `steam-webhelper-v1`, AGPL-3.0-or-later): the window is **visible**.
  - The proxy is installed as `system32\winmm.dll`, with Wine's own
    `winmm.dll` as `system32\winmm_orig.dll`.
  - It is turned on only for `steamwebhelper.exe` through
    `HKCU\Software\Wine\AppDefaults\steamwebhelper.exe\DllOverrides`
    `winmm = native,builtin`.
  - `WINEDEBUG=+loaddll` shows `WINMM.dll … native` and
    `winmm_orig.dll … builtin` in the webhelper processes. Other programs
    keep loading Wine's builtin `winmm.dll`.

## Goals

- Steam's UI is drawn, through the normal `windoof steam open` / Mac app
  path, with no manual step.
- Steam's own files stay unchanged, so Steam can update itself.
- It survives a Wine prefix update (`wineboot -u` puts Wine's builtin
  `winmm.dll` back into `system32`).
- The binary comes from our own build with a published SHA-256 (hard
  rule 6). No third-party binary in the index.

## Non-goals

- No fix for other CEF or Electron launchers (Epic, EA, Ubisoft). The same
  proxy could serve them later, but not in this addendum.
- No change to Wine itself (no patch in `windoof-wine`'s Wine build).

## Approaches considered

1. **Wrapper exe** (notpop/steam-on-m1-wine): rename `steamwebhelper.exe`
   and put a small starter exe in its place that adds the flags. This
   changes Steam's files. Steam checks its file sizes at every start
   ("Verifying file sizes only"), so it would likely repair the file and
   undo the fix. **Rejected.**
2. **`winmm.dll` proxy for `steamwebhelper.exe` only** (as sommelier does,
   our own code). This changes no Steam file and works per exe through
   AppDefaults. It is proven in the hand test. **Chosen.**
3. **A Wine patch** in `windoof-wine` (a hack in the loader for
   `steamwebhelper.exe`, like Proton does). This needs a new Wine build
   and release for every change, and it binds the fix to our runtime.
   **Rejected for now.**

## Design

### 1. The proxy DLL (`windoof-wine` repo)

- New folder `steamfix/`. It holds our own C source `winmm-proxy.c`, a
  generated `winmm.def`, a build script and a test program. All files carry
  the AGPL header. The README names homecla/sommelier as the idea this
  follows.
- Behavior, in `DllMain` on `DLL_PROCESS_ATTACH`:
  - The exe's base name is `steamwebhelper.exe` (case-insensitive).
  - Its command line has no `--type=`, so it is the main browser process,
    not a child.
  - Its command line has no `--in-process-gpu` yet.
  - Only then does it add ` --in-process-gpu` to the command line, so that
    `GetCommandLineW` and `GetCommandLineA` return the new line.
  - Wine caches the command line pointer, so it is not enough to change
    the PEB. The builder finds a way that works under Wine and documents
    it.
  - In every other case it does nothing.
- Every export of Wine's `winmm.dll` is forwarded to `winmm_orig.<name>`.
  The `.def` file is generated from Wine's `winmm.spec` of the Wine version
  we ship. The script is in the repo, so it can be run again for a new
  Wine.
- 64-bit (`x86_64`) only. `steamwebhelper.exe` is in `bin\cef\cef.win64`,
  so it is 64-bit.
- New workflow `steamfix.yml`. It is started by hand and runs on a
  **GitHub-hosted Ubuntu runner**, not the user's Mac. It:
  1. builds with `x86_64-w64-mingw32-gcc`,
  2. runs the test program under Ubuntu's Wine. A copy named
     `steamwebhelper.exe` must print a command line with
     `--in-process-gpu`. A copy with `--type=renderer` and a copy named
     `other.exe` must print their line unchanged.
  3. publishes the release `whfix-<n>` with `winmm.dll` and its `.sha256`.

### 2. Index data (index v11)

- New component:
  ```toml
  [[component]]
  name = "steam-webhelper"
  version = "whfix-1"
  source = "url"
  url = "https://github.com/mkloubert/windoof-wine/releases/download/whfix-1/windoof-steam-webhelper-whfix-1.tar.xz"
  sha256 = "<from the release>"
  root = "steam-webhelper"
  default = true
  prefix_dlls = { x86_64 = ["x86_64-windows/winmm.dll"] }
  prefix_from_runtime = [ { from = "lib/wine/x86_64-windows/winmm.dll", to = "x86_64/winmm_orig.dll" } ]
  ```
- New generic component field `prefix_from_runtime`. It copies a file of
  the runtime into the prefix's `system32` (`x86_64`) or `syswow64`
  (`i386`) under a new name, on every run, like `prefix_dlls`.
  - `from` must be a safe relative path inside the runtime.
  - `to` is `<arch>/<base name>`. The base name is a plain DLL file name
    and must not be the name of a `prefix_dlls` file of the same
    component.
  - The field is validated in `internal/index`.
  - `RestorePrefixDLLs` handles these files too: when the component is not
    used, they are removed if they are byte-identical to the runtime file.
- Profile `steam`: `components = ["dxmt", "dxvk", "kosmickrisp",
  "steam-webhelper"]`, with no filter for the new member.
- `[steam].registry` gets the AppDefaults value and `revision = 2`:
  ```toml
  { key = 'HKEY_CURRENT_USER\Software\Wine\AppDefaults\steamwebhelper.exe\DllOverrides', name = "winmm", type = "REG_SZ", value = "native,builtin" }
  ```
  `CheckRegValue` allows it: AppDefaults is not on the deny list.

### 3. windoof

- No Steam-specific Go code for the DLL. The profile path installs it on
  every Steam start, because profile members go through
  `installComponents`.
- Existing steam prefixes are frozen (hard rule 7). The pinned profile has
  no `steam-webhelper`. The user runs `windoof upgrade steam` once, which
  re-pins the profile from the index (built in Task 9). The README and the
  `steam open` path say so:
  - When the pinned profile lacks a component that the index profile has,
    `steam open` prints one hint line to stderr: "run `windoof upgrade
    steam`".
  - It does not change the prefix itself.
- `[steam].registry` revision 2 is applied by the normal sync, with a
  backup first (as in the Steam design, section 4).
- `doctor`, Steam check: Warn when the steam prefix has no
  `steam-webhelper` pinned. The fix hint is `windoof upgrade steam`.
- README, Steam section: one paragraph on the black window and this fix,
  and that Steam's files are not changed.

### 4. Cleanup of the hand-test install

The test files from sommelier
(`system32\winmm.dll`, `winmm_orig.dll`, `winmm.dll.windoof-backup`) are
overwritten by windoof's own files on the next run. The backup file stays
and the user may delete it. The README does not mention it, because this
was only the developer's test.

## Risks

- **Wine changes winmm's exports.** Then the generated `.def` no longer
  matches, and an export is missing or forwards to nothing. Mitigation: the
  workflow checks the `.def` against the `winmm.spec` of the Wine version in
  `windoof-wine`, and a new Wine release needs a new `whfix` release.
- **A Steam or CEF update drops `--in-process-gpu`, or draws in another
  child process.** Then the window is black again. The webhelper log names
  the flags, so this is easy to see. The fallback is approach 1 or 3.
- **CEF's command-line parsing moves before `winmm` is loaded.** Then the
  flag comes too late. Today it works, as the hand test shows.

## Left to the builder

- How exactly to make `GetCommandLineW` and `GetCommandLineA` return the
  new line under Wine (PEB plus kernelbase's cached copies, or a hook).
- The `.def` generator script.
- The tarball layout (`steam-webhelper/x86_64-windows/winmm.dll` plus the
  license and README).

## Must be tested by hand on a Mac

1. Undo the sommelier test install (or leave it), then run `windoof
   upgrade steam` on the existing steam prefix. Then `steam open`: the
   window must be visible.
2. Fresh `windoof steam setup` in a new data dir (`WINDOOF_HOME`): the
   window must be visible with no extra step.
3. After a Steam client update (Steam restarts itself), the window must
   still be visible.
4. Another program in the steam prefix (a game) still loads Wine's
   builtin `winmm.dll`. Check with `WINEDEBUG=+loaddll` that it shows
   `builtin`.
