# GOG installers with innoextract: design

Status: approved in chat on 2026-11-29 (short design for one feature).
Extends spec section 6.4 (`install`). If this file and the main spec
disagree, update the main spec with a link to this file.

## Intent

GOG offline installers (`setup_<game>_<version>.exe` plus `-1.bin`, `-2.bin`,
...) are Inno Setup installers. Running them in Wine often fails. For example,
the 32-bit DOOM II installer hit a stack overflow. The files inside are
plain game files, so the installer does not need to run at all: `innoextract`
can unpack them directly. `windoof install` should do this by itself, so
installing a GOG game is as simple as installing anything else.

## Goals

- `windoof install setup_game.exe --name game` detects an Inno Setup
  installer, unpacks it with innoextract into the prefix, and registers the
  game. The user does not need any extra flag.
- The game's main exe is found without asking, from GOG's
  `goggame-<id>.info` file.
- `--run-installer` keeps the old way (run the setup in Wine) for the rare
  installer that must really run.

## Non-goals

- Downloading from GOG, GOG Galaxy, or logins.
- Running the installer's scripts (registry keys, redistributables in
  `__redist`). Games that need them get `deps` through fixes, as today.
- Non-GOG Inno Setup installers get the same treatment, but there is no
  promise that they work. Some need their setup logic, and for those the user
  passes `--run-installer`.

## Anti-goals

- Never unpack outside the prefix. Never follow paths or symlinks out of the
  target folder.
- Never run innoextract on a file that is not an Inno Setup installer.

## Approaches considered

1. **innoextract from PATH (Homebrew), like the winetricks fallback.**
   (chosen for now) innoextract publishes no macOS binaries. Homebrew has a
   bottle (`brew install innoextract`). windoof finds it with `LookPath`, the
   same way as winetricks. `doctor` reports whether it is there.
2. **innoextract as an index component.** This matches rule 6 best and needs
   no Homebrew. But we would have to build and publish a static macOS binary
   ourselves (boost, liblzma), for example in windoof-wine. *Later*: the
   lookup order then becomes "index component, then PATH".
3. **Our own Inno Setup unpacker in Go.** This would need no extra tool, but
   it is a large format with many versions, compressions and encryption.
   Rejected.

Change from the chat proposal: the proposal said "innoextract from the
index". Because no official macOS binary exists, version 1 uses PATH only, and
the index component comes later (approach 2).

## Design

### Detection

`install` treats the setup as Inno Setup when both checks pass:
1. The file is a PE file, and its version resource (Comments, FileDescription
   or ProductName) contains "Inno Setup", or the file contains the Inno
   loader signature. This check is cheap, needs no tool and is done in
   `peinfo`.
2. `innoextract --list --silent <setup>` exits with 0. This is the final
   check, because it also tells whether this innoextract version can read
   the installer. Newer GOG installers may need a newer innoextract.

If check 1 passes but innoextract is missing, `install` stops with a clear
message: install it with `brew install innoextract`, or pass
`--run-installer`. If check 1 passes but check 2 fails (unsupported Inno
version), it stops with a message that says the innoextract version, and
gives the same two choices.

### Unpacking

- Run `innoextract --silent --exclude-temp --output-dir <tmp>/out <setup>`. The
  `-N.bin` parts must be next to the setup. innoextract finds them itself.
- `<tmp>` is a new folder inside the prefix (`drive_c/.windoof-unpack-*`), on
  the same file system, so the move at the end is a rename.
- innoextract 1.9 puts the `{app}` files directly into the output folder,
  next to folders for other Inno constants (`tmp`, `commonappdata`,
  `userappdata`, `sys`, `win`, ...). Older versions put them into `app/`.
  So the game is every top-level entry that is not a known Inno constant
  folder. If the only such entry is a folder `app`, that folder is the game.
  The constant folders are ignored and deleted. (Found in the hand test with
  the GOG DOOM II installer on 2026-11-29.)
- Before the move, walk the game root and reject absolute symlinks and any
  symlink that points outside the game root (the same rule as
  `download.Extract`).
- The target is `drive_c/GOG Games/<Title>`. Title is the `name` from
  `goggame-*.info`, cleaned to a safe folder name, or the app name if there
  is no info file. If the target already exists, `install` stops (no
  overwrite).
- The prefix lock is held the whole time (`launch.Prepare` as today), and the
  output goes to the install log.

### Finding the program

- Read `goggame-*.info` (JSON) in the target folder. Take the play task with
  `isPrimary: true` and `type: "FileTask"`, and register its `path`
  (relative to the game folder) as the app's Windows path. Its `arguments`
  and `workingDir` are not used in version 1. The App register has no field
  for arguments. They are noted in the log.
- If there is no info file or no usable task: collect the `.exe` files in the
  top folder of the game, without uninstallers, `unins*.exe` and known helper
  names. Then use the existing `choose` callback (one option means no
  question).

### CLI and texts

- `windoof install <setup> --name <name> [--run-installer] [--exe <path>]`.
  `--exe` still wins over what was found.
- New `ui` strings: unpack status line, "innoextract not found" with the brew
  hint, "unsupported Inno Setup version", "target folder exists".
- `doctor`: new check "innoextract". It is OK when found (with its version)
  and a Warn when missing ("only needed for GOG installers").

### Code layout

- `internal/peinfo`: `IsInnoSetup(path) (bool, error)`.
- `internal/install/inno.go`: `unpackInno(ctx, tool, setup, prefixDir, name, log)`,
  `gogInfo(dir)`, `safeTitle(s)`, symlink check.
- `install.Run` gets an options struct (`RunInstaller bool`, the innoextract
  `LookPath`) instead of more parameters.
- Tests run with a fake `innoextract` shell script, like `FakeRuntime`. It
  writes a small `app/` tree for given inputs. There are tests for: a GOG
  installer with an info file, no info file plus several exes, the target
  folder already there, a symlink out of the tree, innoextract missing,
  innoextract failing, a non-Inno exe still going the old way, and titles
  with umlauts, spaces and slashes.

## Left to the builder

- The exact Inno signature bytes for check 1, and which version-resource
  fields to read.
- The list of helper exe names to skip.
- Wording of the `ui` strings (simple English).
