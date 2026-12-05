// WinDoof
// Copyright (C) 2026  Marcel Joachim Kloubert
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

// Package ui holds all user-facing message strings of windoof,
// so that internationalization can be added later.
package ui

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Backend detection reasons.
const (
	ReasonNoGraphicsImport = "no known graphics library imported"
	// ReasonUnity is used for Unity games whose UnityPlayer.dll loads Direct3D at run time.
	ReasonUnity          = "Unity game (UnityPlayer.dll), uses Direct3D 11"
	ReasonImportTableBad = "import table not readable: falling back to wined3d"
)

// ReasonImports names the import that selected a backend.
func ReasonImports(dll string) string { return "imports " + dll }

// ReasonNotPE explains the wined3d fallback for a non-PE file.
func ReasonNotPE(name string) string {
	return "no valid Windows file (" + name + "): falling back to wined3d"
}

// ReasonSibling prefixes a reason with the sibling file it came from.
func ReasonSibling(file, reason string) string { return file + ": " + reason }

// Config errors.
func ErrUnknownBackend(s string) error {
	return fmt.Errorf("unknown graphics backend %q (allowed: auto, d3dmetal, dxmt, dxvk, wined3d, vulkan)", s)
}

func ErrSettingsFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }

// Fix entry errors.
const (
	ErrEntryNoID = "entry without ID"
	MsgNoMatch   = "no match key (sha256, exe or steam_appid)"
)

func ErrEntryMinWindoof(id, v string) error {
	return fmt.Errorf("entry %s: min_windoof %q must look like 1.2.3", id, v)
}
func ErrEntryGatedNoMinWindoof(id string) error {
	return fmt.Errorf("entry %s: entries in gated/ need min_windoof", id)
}
func ErrEntryDuplicateGated(id string) error {
	return fmt.Errorf("entry %s: ID already used outside gated/", id)
}
func ErrEntryNoMatch(id string) error { return fmt.Errorf("entry %s: %s", id, MsgNoMatch) }
func ErrEntryBadAppID(id string) error {
	return fmt.Errorf("entry %s: steam_appid must not be negative", id)
}
func ErrEntryAnticheat(id, v string) error {
	return fmt.Errorf("entry %s: anticheat %q is not allowed (use eac or battleye)", id, v)
}
func ErrEntryEnvNotAllowed(id, k string) error {
	return fmt.Errorf("entry %s: environment variable %q is not allowed", id, k)
}
func ErrEntryOverrideNotAllowed(id, dll, v string) error {
	return fmt.Errorf("entry %s: DLL override %q=%q is not allowed", id, dll, v)
}
func ErrEntryReservedID(id, prefix string) error {
	return fmt.Errorf("entry %s: IDs that start with %q are reserved for windoof", id, prefix)
}
func ErrEntryGameFilesNeedsAppID(id string) error {
	return fmt.Errorf("entry %s: game_files needs steam_appid", id)
}
func ErrEntryGameFilesComponent(id, ref string) error {
	return fmt.Errorf("entry %s: game_files component %q is not valid or has no game_files", id, ref)
}
func ErrGameFilesComponent(ref string, err error) error {
	return fmt.Errorf("game_files component %s: %w", ref, err)
}
func ErrGameFilesRef(ref string) error {
	return fmt.Errorf("game_files component %q is not in the index or has no game_files", ref)
}
func ErrEntryWrap(id string, err error) error { return fmt.Errorf("entry %s: %w", id, err) }

// Game files that windoof places into a Steam game folder.
func ErrGameFilePath(to string) error {
	return fmt.Errorf("game file path %q is not a safe relative path", to)
}
func ErrGameFileDup(to string) error { return fmt.Errorf("game file path %q is listed twice", to) }
func ErrGameFileOutside(to string) error {
	return fmt.Errorf("game file %q would be outside the game folder", to)
}
func ErrGameFileSymlink(path string) error {
	return fmt.Errorf("%s is a symbolic link; windoof does not change it", path)
}
func ErrGameFileNotRegular(path string) error {
	return fmt.Errorf("%s is not a regular file; windoof does not change it", path)
}
func ErrGameFilesStore(path string) error {
	return fmt.Errorf("%s is a symbolic link or not a folder; windoof does not use it", path)
}
func ErrSteamInstallDir(dir string) error {
	return fmt.Errorf("the game folder name %q in the app manifest is not a safe folder name; windoof does not change this game", dir)
}
func ErrGameFilesDupComponent(ref string) error {
	return fmt.Errorf("game_files component %q is listed twice", ref)
}
func ErrGameFileBackup(path string) error {
	return fmt.Errorf("the backup %s is missing or was changed; the game file stays as it is", path)
}

// Download and extraction.
func DownloadProgress(done, total int64) string {
	if total > 0 {
		return fmt.Sprintf("Download: %d of %d MiB (%d %%)\n", done>>20, total>>20, done*100/total)
	}
	return fmt.Sprintf("Download: %d MiB\n", done>>20)
}

func ErrDownloadStatus(url, status string) error {
	return fmt.Errorf("download of %s failed: %s", url, status)
}
func ErrDownloadHash(url, got, want string) error {
	return fmt.Errorf("checksum of %s does not match (got %s, want %s)", url, got, want)
}
func ErrDownload(url string, err error) error {
	return fmt.Errorf("download of %s failed: %w", url, err)
}
func ErrExtractExists(dest string) error {
	return fmt.Errorf("target directory already exists: %s", dest)
}
func ErrExtractFormat(archive string) error {
	return fmt.Errorf("unknown archive format: %s", archive)
}
func ErrExtractUnsafePath(name string) error {
	return fmt.Errorf("unsafe path in archive: %q", name)
}
func ErrExtractUnsafeLink(name, target string) error {
	return fmt.Errorf("unsafe link in archive: %q -> %q", name, target)
}
func ErrExtractRootEmpty(root string) error {
	return fmt.Errorf("archive has no directory %q", root)
}
func ErrExtract(archive string, err error) error {
	return fmt.Errorf("extracting %s failed: %w", archive, err)
}

// Index errors and notes.
var (
	ErrNoIndex    = errors.New("index not available and no local cache (run `windoof fixes update` with an internet connection)")
	ErrNoIndexKey = errors.New("no public index key configured (set WINDOOF_INDEX_PUBKEY)")
)

var ErrIndexSignature = errors.New("index signature is invalid")

// MsgIndexOffline warns that the index could not be updated.
func MsgIndexOffline(cause error) string {
	return "index update failed, using local cache: " + cause.Error()
}

// MsgIndexBadSignature warns that the downloaded index was rejected.
func MsgIndexBadSignature(cause error) string {
	return "the downloaded index has an invalid signature and was not used; using local cache: " + cause.Error()
}

func ErrIndexSHA(what, sha string) error {
	return fmt.Errorf("%s: invalid SHA-256 checksum %q", what, sha)
}
func ErrIndexName(what, v string) error {
	return fmt.Errorf("%s: invalid name or version %q (use A-Z, a-z, 0-9, \".\", \"_\", \"+\" and \"-\"; no leading dot)", what, v)
}
func ErrIndexPath(what, p string) error {
	return fmt.Errorf("%s: path %q must be relative and must not contain \"..\"", what, p)
}
func ErrIndexGameFilesDup(what, to string) error {
	return fmt.Errorf("%s: game_files target %q is used twice", what, to)
}
func ErrIndexGameFilesDefault(what string) error {
	return fmt.Errorf("%s: a component with game_files must not be default", what)
}
func ErrIndexFromRuntimeTo(what, to string) error {
	return fmt.Errorf("%s: prefix_from_runtime target %q must be \"x86_64/<name>.dll\" or \"i386/<name>.dll\"", what, to)
}
func ErrIndexFromRuntimeClash(what, to string) error {
	return fmt.Errorf("%s: prefix_from_runtime target %q has the same name as a prefix DLL of this component", what, to)
}
func IndexWhatRuntime(id string) string { return "runtime " + id }
func IndexWhatComponent(name, ver string) string {
	return "component " + name + " " + ver
}
func IndexWhatDep(verb string) string     { return "dependency " + verb }
func IndexWhatSteam() string              { return "steam" }
func IndexWhatProfile(name string) string { return "profile " + name }
func ErrIndexSteamURL(what, url string) error {
	return fmt.Errorf("%s: the download URL %q must start with https://", what, url)
}
func ErrIndexRevision(what string, rev int) error {
	return fmt.Errorf("%s: revision %d must not be negative", what, rev)
}
func ErrIndexWindowsVersion(what, v string) error {
	return fmt.Errorf("%s: unknown Windows version %q", what, v)
}
func ErrIndexProfileEmpty(what string) error {
	return fmt.Errorf("%s: the component list is empty", what)
}
func ErrIndexProfileNoDefault(what, name string) error {
	return fmt.Errorf("%s: component %q has no entry with default = true", what, name)
}
func ErrIndexProfileComponent(what, name string) error {
	return fmt.Errorf("%s: component %q is not in the index", what, name)
}
func ErrIndexProfileKey(what, key string) error {
	return fmt.Errorf("%s: unknown key %q (a filter needs a component of the profile)", what, key)
}
func ErrIndexProfileFilter(what, comp, key string) error {
	return fmt.Errorf("%s: filter for %s: unknown or bad key %q (use prefix_dlls and overrides, both lists of text)", what, comp, key)
}
func ErrIndexProfileDLL(what, comp, dll string) error {
	return fmt.Errorf("%s: filter for %s: %q must be a plain file name like \"d3d9.dll\"", what, comp, dll)
}
func ErrIndexProfileDup(what string) error { return fmt.Errorf("%s: the name is used twice", what) }

// Profiles in launch.
func ErrProfileUnknown(name string) error {
	return fmt.Errorf("graphics profile %q is not in the index; run `windoof fixes update`", name)
}
func MsgRunProfile(name string) string          { return "profile " + name }
func MsgRunProfileReason() string               { return "the prefix uses a fixed graphics profile" }
func ErrIndexFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }
func ErrIndexKeyFormat(err error) error {
	return fmt.Errorf("public index key is invalid: %w", err)
}
func ErrIndexHTTP(url, status string) error {
	return fmt.Errorf("fetching %s failed: %s", url, status)
}

// Fixes update and windoof-sign output.
func MsgFixesUpdated(n int) string { return fmt.Sprintf("index updated: %d fix entries", n) }

const MsgSignUsage = "usage: windoof-sign keygen <out> | windoof-sign sign <key> <file>"

func ErrSignBadKey(path string) error { return fmt.Errorf("%s: invalid private key", path) }
func ErrSignKeyExists(path string) error {
	return fmt.Errorf("%s already exists; remove it first or choose another name (keys are never overwritten)", path)
}

// MsgIndexSkipped warns that index entries were skipped while loading.
func MsgIndexSkipped(n int, first error) string {
	return fmt.Sprintf("index: %d entries skipped: %v", n, first)
}

// MsgFixesNeedNewer tells that some fixes need a newer windoof.
func MsgFixesNeedNewer(ids []string) string {
	return fmt.Sprintf("some fixes need a newer windoof: %s. Update windoof to use them.", strings.Join(ids, ", "))
}

// Runtimes.
func ErrRuntimeUnknown(spec string) error {
	return fmt.Errorf("unknown runtime %q (see `windoof runtime list`)", spec)
}
func ErrRuntimeNoDefault() error {
	return errors.New("no default runtime: set one with `windoof runtime use <id>`")
}
func ErrRuntimePathNotAbs(spec string) error {
	return fmt.Errorf("runtime path must be absolute: %q", spec)
}
func ErrRuntimeNoWine(dir string) error {
	return fmt.Errorf("no executable bin/wine found in %s", dir)
}
func ErrRuntimeNotInstalled(id string) error {
	return fmt.Errorf("runtime %q is not installed (install it with `windoof runtime install %s`)", id, id)
}
func ErrRuntimeInUse(id string, prefixes []string) error {
	return fmt.Errorf("runtime %q is used by prefixes: %s (use --force to remove it anyway)", id, strings.Join(prefixes, ", "))
}
func ErrRuntimeFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }

const (
	MsgRuntimeListHeader = "ID\tINSTALLED\tDEFAULT\tROSETTA NEEDED"
	MsgYes               = "yes"
	MsgInstalledMark     = "✓"
	MsgDefaultMark       = "*"
)

func MsgRuntimeInstalled(id string) string { return "runtime installed: " + id }
func MsgRuntimeDefault(id string) string   { return "default runtime for new prefixes: " + id }
func MsgRuntimeRemoved(id string) string   { return "runtime removed: " + id }

// Components and GPTK.
var ErrD3DMetalMissing = errors.New("D3DMetal is not imported (run `windoof setup-gptk` with the Game Porting Toolkit)")

func ErrComponentUnknown(name, ver string) error {
	return fmt.Errorf("component %s %q is not in the index", name, ver)
}
func ErrComponentPath(p string) error {
	return fmt.Errorf("component path must be relative and stay inside its directory: %q", p)
}
func ErrComponentFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }
func ErrUnsupportedFileType(path string) error {
	return fmt.Errorf("%s: unsupported file type (only folders, files and symlinks can be copied)", path)
}

// Windows shortcut (.lnk) and PE file errors.
var (
	ErrLnkNotLink   = errors.New("not a Windows shortcut file")
	ErrLnkTruncated = errors.New("Windows shortcut file is damaged or cut off")
	ErrLnkNoTarget  = errors.New("Windows shortcut has no usable target")
	ErrPEImports    = errors.New("import table not readable")
)

func ErrGPTKNotFound() error {
	return errors.New("no Game Porting Toolkit found: pass a folder or .dmg to `windoof setup-gptk`")
}
func ErrGPTKNoFramework(src string) error {
	return fmt.Errorf("%s does not contain redist/lib/external/D3DMetal.framework", src)
}
func ErrGPTKVersion(err error) error {
	return fmt.Errorf("cannot read the D3DMetal version: %w", err)
}
func ErrGPTKMount(src string, err error) error {
	return fmt.Errorf("mounting %s failed: %w", src, err)
}
func ErrGPTKDarwinOnly() error { return errors.New("setup-gptk works only on macOS") }

func MsgGPTKImported(ver, dir string) string {
	return fmt.Sprintf("D3DMetal %s imported to %s", ver, dir)
}

// Backend choice.
var ErrBackendUnsupported = errors.New("this Wine runtime cannot use D3DMetal (choose another runtime or backend; see `windoof setup-gptk`)")

// ReasonExplicit is the reason for a backend the user asked for.
func ReasonExplicit(backend string) string { return "backend " + backend + " was requested" }

// ReasonFallback extends a reason with the fallback that was used.
func ReasonFallback(reason, from, to string) string {
	return reason + "; " + from + " is not usable here, using " + to + " instead"
}

// Prefixes.
func ErrPrefixName(n string) error {
	return fmt.Errorf("invalid prefix name %q (use a-z, 0-9, \".\", \"_\" and \"-\"; at most 64 characters)", n)
}

// ErrStep marks the failure of a Wine or tool step. The output of the step
// is in the log file.
var ErrStep = errors.New("step failed")

type stepError struct {
	msg string
	err error
}

func (e *stepError) Error() string { return e.msg }
func (e *stepError) Unwrap() []error {
	if e.err == nil {
		return []error{ErrStep}
	}
	return []error{ErrStep, e.err}
}

func ErrPrefixStep(step string, err error) error {
	return &stepError{fmt.Sprintf("prefix step %s failed: %v", step, err), err}
}

// WithLog adds the log path to the error of a failed step. Other errors
// are returned as they are.
func WithLog(err error, logPath string) error {
	if errors.Is(err, ErrStep) {
		return fmt.Errorf("%w (details in the log: %s)", err, logPath)
	}
	return err
}
func ErrNoDepInstallerSettings(verb string) error {
	return fmt.Errorf("the settings need the dependency %s, but no installer is available", verb)
}
func ErrNoDepInstaller(id string) error {
	return fmt.Errorf("fix %s needs dependencies, but no installer is available", id)
}

func ErrRegBadChars(key, name string) error {
	return fmt.Errorf("registry value %q in %q has control characters or brackets", name, key)
}
func ErrRegBadDword(key, name, v string) error {
	return fmt.Errorf("registry value %q in %q: %q is not a valid REG_DWORD number", name, key, v)
}
func ErrRegKeyDenied(key, name string) error {
	return fmt.Errorf("registry key %q (value %q) is not allowed", key, name)
}
func ErrRegType(t string) error { return fmt.Errorf("registry type %q is not allowed", t) }

// Dependencies.
// ErrUnknownVerb is the base error for a verb that nothing can install.
var ErrUnknownVerb = errors.New("unknown dependency")

func ErrUnknownVerbNamed(verb string) error {
	return fmt.Errorf("%w %q (not in the index, and winetricks is not installed)", ErrUnknownVerb, verb)
}

// MsgDepServerWaitTimeout is logged when a dependency installer is done but
// other programs (such as Steam) still run in the prefix.
func MsgDepServerWaitTimeout(verb string, wait time.Duration) string {
	return fmt.Sprintf("dependency %s: the installer is done, but programs still run in the prefix after %s. Going on without waiting for them.", verb, wait)
}

// MsgRunSteamWindowsVersion is printed when `windoof run --prefix steam`
// would change the Windows version of the whole Steam prefix.
const MsgRunSteamWindowsVersion = "warning: windoof does not change the Windows version of the whole Steam prefix. Per-game Windows versions in the Steam prefix come from `windoof steam sync`."

func ErrDepStep(verb, step string, err error) error {
	return &stepError{fmt.Sprintf("dependency %s: %s failed: %v", verb, step, err), err}
}

// ErrIndexDepUnpack means a dependency entry uses unpack_args in a way that
// cannot work.
func ErrIndexDepUnpack(verb string) error {
	return fmt.Errorf("index: dependency %s: unpack_args needs kind exe, no extract, a run file and \"{dir}\" in one of the args", verb)
}
func ErrDepRunPath(verb, run string) error {
	return fmt.Errorf("dependency %s: run path %q must be relative and stay inside the archive", verb, run)
}
func MsgDepInstalled(verb string) string  { return "dependency installed: " + verb }
func MsgDepInstalling(verb string) string { return "installing dependency: " + verb }

var (
	ErrTargetNotFound = errors.New("program not found")
	ErrRuntimeFrozen  = errors.New("the runtime of an existing prefix does not change")
)

func ErrTargetNotFoundNamed(target string) error {
	return fmt.Errorf("%w: %q is neither an .exe, .msi, .bat or .cmd file nor an installed app (see `windoof list`)", ErrTargetNotFound, target)
}
func ErrRuntimeFrozenFor(name, have, want string) error {
	return fmt.Errorf("%w: prefix %s uses %s, not %s (use `windoof upgrade %s --runtime %s` to switch)", ErrRuntimeFrozen, name, have, want, name, want)
}
func ErrWinPathInvalid(p string) error {
	return fmt.Errorf("not a usable Windows path: %q (expected for example C:\\Games\\game.exe)", p)
}
func ErrWinPathNotFound(p string, err error) error {
	return fmt.Errorf("Windows path %q not found: %w", p, err)
}
func ErrAppsFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }

func MsgRunRuntime(id string) string  { return "Runtime:  " + id }
func MsgRunPrefix(name string) string { return "Prefix:   " + name }
func MsgRunDetected(arch, reason string) string {
	return "Detected: " + arch + ", " + reason
}
func MsgRunBackend(b string) string { return "Backend:  " + b }
func MsgRunFixes(n int) string {
	if n == 1 {
		return "Fixes:    1 entry applied"
	}
	return fmt.Sprintf("Fixes:    %d entries applied", n)
}
func MsgRunLog(path string) string { return "Log:      " + path }
func MsgFixUpdateAvailable(name string) string {
	return "A newer fix is available for this prefix: run `windoof upgrade " + name + " --fixes` to apply it"
}
func MsgExitCode(code int) string { return fmt.Sprintf("the program ended with exit code %d", code) }

// Install and prefix commands.
func ErrPrefixMissing(name string) error {
	return fmt.Errorf("prefix %q does not exist (create it with `windoof install` or `windoof run --prefix`)", name)
}
func ErrNameNotFound(name string) error {
	return fmt.Errorf("%q is neither an app nor a prefix (see `windoof list`)", name)
}
func ErrInstallNeedsSetup() error {
	return errors.New("give a setup file, or use --exe to set the program of an installed app")
}
func ErrChooseNeedsExe(name string) error {
	return fmt.Errorf("cannot ask which program to register for %q without a terminal: install again and pass --exe 'C:\\path\\program.exe'", name)
}
func ErrShellProgram(p string) error {
	return fmt.Errorf("unknown program %q (use winecfg, regedit, cmd or explorer)", p)
}

func MsgInstallRunning(setup, prefix string) string {
	return "Running " + setup + " in prefix " + prefix
}
func MsgInstallRegistered(name, winPath string) string {
	return "Registered app " + name + ": " + winPath + " (start it with `windoof run " + name + "`)"
}
func MsgInstallChoose() string { return "Several new programs were found. Which one starts the app?" }
func MsgInstallChooseNone() string {
	return "No program to start was found."
}
func MsgInstallAskPath() string {
	return "Windows path of the program (for example C:\\Games\\game.exe): "
}
func MsgInstallAskNumber(n int) string {
	return fmt.Sprintf("Number (1-%d): ", n)
}

// Inno Setup (GOG) installers.
func MsgInstallUnpacking(setup, prefix string) string {
	return "Unpacking " + setup + " with innoextract into prefix " + prefix
}

var errInnoextractMissing = errors.New("this is an Inno Setup (GOG) installer, but innoextract was not found: install it with `brew install innoextract`, or pass --run-installer to run the setup in Wine")

// ErrInnoextractMissing means innoextract is not in PATH.
func ErrInnoextractMissing() error { return errInnoextractMissing }

// ErrInnoUnsupported is a step error, so that the error names the log with
// the output of innoextract.
func ErrInnoUnsupported(version string) error {
	return &stepError{fmt.Sprintf("%s cannot read this Inno Setup installer: install a newer innoextract (`brew upgrade innoextract`), or pass --run-installer to run the setup in Wine", version), nil}
}

var errInstallCancelled = errors.New("installation stopped (Ctrl-C); nothing was registered")

// ErrInstallCancelled means the user stopped `windoof install`.
func ErrInstallCancelled() error { return errInstallCancelled }

// ErrInnoUnsafeLink means the unpacked installer has a link that leaves the game folder.
func ErrInnoUnsafeLink(err error) error {
	return fmt.Errorf("the installer contains an unsafe link: %w", err)
}
func ErrGogDirUnsafe(path string) error {
	return fmt.Errorf("%s is not a normal folder; remove or rename it and try again", path)
}
func ErrInnoCheck(err error) error {
	return fmt.Errorf("cannot check whether the setup is an Inno Setup installer: %w", err)
}

// ErrTargetExists means the install target folder is already there.
var ErrTargetExists = errors.New("target folder exists")

func ErrInstallTargetExists(path string) error {
	return fmt.Errorf("%w: %s", ErrTargetExists, path)
}

var errInnoNoApp = errors.New("innoextract found no program files (no app folder) in the installer")

// ErrInnoNoApp means there is no app folder after unpacking.
func ErrInnoNoApp() error { return errInnoNoApp }
func ErrInnoNoTitle(name string) error {
	return fmt.Errorf("cannot make a folder name for the game from %q", name)
}
func MsgInnoArguments(args string) string {
	return "windoof: the GOG play task has arguments that are not used: " + args
}

const (
	MsgListHeader = "NAME\tKIND\tRUNTIME\tLAST USED\tAPP EXE"
	MsgListEmpty  = "No prefixes yet."
	MsgNoLogs     = "No logs yet."
)

func PromptConfirmRemove(name string) string {
	return "Remove prefix " + name + " with all its data and logs? [y/N] "
}

// MsgRemoveSteamWarning is the confirm prompt of `rm` for the Steam prefix.
func MsgRemoveSteamWarning(name string) string {
	return "Remove prefix " + name + "? This deletes Steam with ALL installed Steam games, their local saves and the logs. " +
		"Saves in Steam Cloud stay in your Steam account. [y/N] "
}
func MsgRemoveAborted() string      { return "Nothing was removed." }
func MsgRemoved(name string) string { return "Removed prefix " + name }
func MsgKilled(name string) string  { return "Stopped Wine in prefix " + name }

var ErrNoBackup = errors.New("there is no backup to restore")

// ErrLocked means another process holds a lock file.
var ErrLocked = errors.New("the file is locked by another process")

// ErrPrefixRunning means a program still runs in the prefix.
var ErrPrefixRunning = errors.New("the program is still running")

func ErrPrefixRunningNamed(name string) error {
	return fmt.Errorf("%w in prefix %s; close it or run `windoof kill %s` first", ErrPrefixRunning, name, name)
}

// ErrAfterBackup adds the rollback hint to an error that happened after the
// backup of an upgrade was written.
func ErrAfterBackup(err error, name string) error {
	return fmt.Errorf("%w (run `windoof upgrade %s --rollback` to restore)", err, name)
}

func ErrBackupRemove(path string, err error) error {
	return fmt.Errorf("cannot remove %s: %w", path, err)
}
func ErrBackupPath(p string) error {
	return fmt.Errorf("backup path %q must be relative and stay inside the prefix", p)
}
func ErrBackupBroken(dir string, err error) error {
	return fmt.Errorf("backup %s is damaged: %w", dir, err)
}

const (
	MsgUpgradeFixesNoExe   = "fixes skipped: no program was started in this prefix yet (or it is gone)"
	MsgUpgradeFixesNoMatch = "fixes skipped: no fix matches the last program"
	MsgUpgradeSteamFixes   = "fixes skipped: in the Steam prefix, `windoof steam sync` applies the fixes"
)

// ErrUpgradeSteamFixes means `upgrade --fixes` was used on the Steam prefix.
var ErrUpgradeSteamFixes = errors.New("`windoof upgrade --fixes` does not work for the Steam prefix; run `windoof steam sync` instead")

// MsgUpgradeServerWaitTimeout is logged when programs that wineboot started
// (autostart programs such as Steam) still run after the upgrade waited.
func MsgUpgradeServerWaitTimeout(wait time.Duration) string {
	return fmt.Sprintf("upgrade: wineboot is done, but programs still run in the prefix after %s (autostart programs such as Steam). Stopping them.", wait)
}

func MsgUpgradeProfile(name string) string { return "profile " + name + ": taken again from the index" }
func MsgUpgradeProfileNoIndex(name string) string {
	return "profile " + name + ": the index is not available; the pinned profile stays"
}
func MsgUpgradeProfileGone(name string) string {
	return "profile " + name + ": not in the index; the pinned profile stays"
}

func MsgUpgradeBackup(dir string) string { return "backup: " + dir }
func MsgUpgradeRuntime(from, to string) string {
	return "runtime: " + from + " -> " + to
}
func MsgUpgradeComponent(name, from, to string) string {
	return "component " + name + ": " + from + " -> " + to
}
func MsgUpgradeComponentSame(name, ver string) string {
	return "component " + name + ": already " + ver
}
func MsgUpgradeFix(id string, rev int) string {
	return fmt.Sprintf("fix %s: applied again (revision %d)", id, rev)
}
func MsgRolledBack(name string) string { return "Restored the last backup of prefix " + name }

// Doctor check names, details and fix texts.
const (
	DoctorNameMacOS        = "macOS"
	DoctorNameAppleSilicon = "Apple Silicon"
	DoctorNameRosetta      = "Rosetta 2"
	DoctorNameRuntimes     = "Runtimes"
	DoctorNameD3DMetal     = "D3DMetal"
	DoctorNameKosmicKrisp  = "KosmicKrisp"
	DoctorNameInnoextract  = "innoextract"
	DoctorNameQuarantine   = "Quarantine"
	DoctorNameDisk         = "Free disk space"
	DoctorNameSteam        = "Steam"

	DoctorAppleSiliconOK     = "yes"
	DoctorAppleSiliconFail   = "windoof needs an Apple Silicon Mac"
	DoctorRosettaOK          = "installed"
	DoctorRosettaNotNeeded   = "not needed by the default runtime"
	DoctorRosettaFail        = "the default runtime needs Rosetta 2, but it is not installed"
	DoctorRosettaUnknown     = "not installed; the default runtime is not known yet (no index), and the current Wine builds need Rosetta 2"
	DoctorRosettaFix         = "softwareupdate --install-rosetta --agree-to-license"
	DoctorRuntimesNone       = "no runtime installed yet; the default runtime is downloaded on the first run"
	DoctorD3DMetalOK         = "imported"
	DoctorD3DMetalWarn       = "not imported; D3DMetal is not downloaded by windoof"
	DoctorD3DMetalFix        = "windoof setup-gptk"
	DoctorKosmicKrispOK      = "available; it is downloaded on the first DXVK or Vulkan game"
	DoctorKosmicKrispWarn    = "the index has no KosmicKrisp build yet; DXVK and Vulkan games use wined3d for now"
	DoctorKosmicKrispNone    = "the default runtime does not use DXVK"
	DoctorInnoextractMissing = "not found; only needed for GOG installers"
	DoctorInnoextractFix     = "brew install innoextract"
	DoctorQuarantineNone     = "nothing to clear"
	DoctorSteamNone          = "not set up (optional)"
	DoctorSteamNoState       = "the Steam prefix folder is there, but prefix.json is missing"
	DoctorSteamNoExe         = "the Steam prefix is there, but steam.exe is missing"
	DoctorSteamNoApp         = "installed, but the Mac app is missing"
	DoctorSteamFix           = "windoof steam setup"
	DoctorSteamOutdatedFix   = "windoof upgrade steam"
)

func DoctorInnoextractOK(version string) string { return version }
func DoctorMacOSOK(v string) string             { return v }
func DoctorMacOSTooOld(v string) string {
	return v + " is too old; macOS 26 or newer is needed"
}
func DoctorMacOSUnknown(err error) string { return "cannot read the macOS version: " + err.Error() }
func DoctorRuntimesOK(ids []string) string {
	return fmt.Sprintf("%d installed (%s)", len(ids), strings.Join(ids, ", "))
}
func DoctorQuarantineCleared(n int) string {
	return fmt.Sprintf("removed the quarantine flag from %d folder(s)", n)
}
func DoctorQuarantineFailed(dir string, err error) string {
	return fmt.Sprintf("cannot clear the quarantine flag of %s: %v", dir, err)
}
func DoctorSteamOK(app string) string { return "installed; app: " + app }
func DoctorSteamBroken(err error) string {
	return "cannot read the Steam prefix: " + err.Error()
}
func DoctorSteamOutdated(missing []string) string {
	return "the graphics profile of the steam prefix is old; missing: " + strings.Join(missing, ", ")
}
func DoctorSteamKind(kind string) string {
	return fmt.Sprintf("the prefix steam is not a Steam prefix (kind %q)", kind)
}
func DoctorSteamKindFix() string      { return "windoof rm steam, then windoof steam setup" }
func DoctorDiskOK(free string) string { return free + " free" }
func DoctorDiskLow(free string) string {
	return free + " free; at least 10 GiB are recommended"
}
func DoctorDiskUnknown(err error) string { return "cannot read the free disk space: " + err.Error() }
func DoctorFailed(n int) error {
	return fmt.Errorf("%d check(s) failed", n)
}

var ErrDoctorOnlyMacOS = errors.New("only macOS")

func DoctorIndexUnavailable(err error) string {
	return "warning: the index is not available, some checks are limited: " + err.Error()
}

// Steam file errors.
const (
	ErrVDFTooBig       = "Steam file is too big"
	ErrVDFDepth        = "Steam file is nested too deep"
	ErrVDFUnterminated = "Steam file ends too early"
	ErrVDFUnexpected   = "Steam file has an unexpected character"
)

func ErrSteamFile(path string, err error) error { return fmt.Errorf("%s: %w", path, err) }
func ErrSteamManifestField(field string) error {
	return fmt.Errorf("Steam app manifest has no valid %s", field)
}

// Steam appinfo errors.
var (
	ErrAppinfoFormat = errors.New("Steam appinfo file has an unknown format")
	ErrAppinfoNoApp  = errors.New("Steam appinfo file has no entry for this app")
	ErrAppinfoBroken = errors.New("Steam appinfo file is broken")
)

// Steam game exe errors.
var (
	ErrSteamUnsafePath = errors.New("Steam game path is not safe")
	ErrSteamNoExe      = errors.New("no game exe found")
)

func ErrSteamGameExe(appid int, err error) error {
	return fmt.Errorf("Steam app %d: %w", appid, err)
}

// Per-program (AppDefaults) settings errors.
func ErrAppDefaultsExe(exe string) error {
	return fmt.Errorf("program name %q is not a plain .exe file name", exe)
}
func ErrAppDefaultsDLL(dll string) error {
	return fmt.Errorf("DLL name %q is not allowed in a DLL override", dll)
}
func ErrAppDefaultsMode(dll, mode string) error {
	return fmt.Errorf("DLL override %q=%q is not allowed", dll, mode)
}
func ErrAppDefaultsVersion(v string) error {
	return fmt.Errorf("unknown Windows version %q", v)
}
func ErrAppDefaults(exe string, err error) error {
	return fmt.Errorf("settings for program %s: %w", exe, err)
}

// Steam setup and sync.
var (
	ErrSteamNoIndexEntry = errors.New("the index has no Steam entry; run `windoof fixes update` and try again")
	ErrSteamNotInstalled = errors.New("Steam is not installed; run `windoof steam setup` first")
	ErrSteamSetupNoExe   = errors.New("the Steam setup did not install steam.exe")
)

// ErrNotSteamPrefix means the prefix "steam" exists but has another kind.
var ErrNotSteamPrefix = errors.New("not a Steam prefix")

func ErrSteamPrefixKind(name, kind string) error {
	return fmt.Errorf("prefix %s is %w (kind %q); remove it with `windoof rm %s` first", name, ErrNotSteamPrefix, kind, name)
}
func ErrSteamSetupCleanup(path string, err error) error {
	return fmt.Errorf("could not remove the Steam setup copy %s: %w", path, err)
}
func ErrSteamPrefixNoState(dir string) error {
	return fmt.Errorf("the Steam prefix %s has a Steam library but no prefix.json; windoof does not touch it. Move the library away first", dir)
}
func ErrSteamSetupStep(err error) error { return ErrPrefixStep("SteamSetup.exe", err) }
func ErrSteamSync(err error) error      { return fmt.Errorf("Steam sync: %w", err) }
func ErrSteamSyncApp(appid int, name string, err error) error {
	return fmt.Errorf("Steam sync of app %d (%s): %w", appid, name, err)
}
func ErrSteamSyncFlush(err error) error {
	return fmt.Errorf("Steam sync could not save the registry before the backup: %w", err)
}

func MsgSteamDownloading() string { return "Downloading the Steam setup ..." }
func MsgSteamInstalling(prefix string) string {
	return "Installing Steam into prefix " + prefix + " ..."
}
func MsgSteamInstalled(dir string) string { return "Steam is installed in " + dir }
func MsgSteamFixApplied(appid int, name, fixID string, revision int) string {
	return fmt.Sprintf("Fix %s (revision %d) is set for %s (%d)", fixID, revision, name, appid)
}

// Steam open, run and stop.
var (
	ErrSteamNoGame        = errors.New("no installed Steam game matches")
	ErrSteamAmbiguousGame = errors.New("more than one installed Steam game matches")
	ErrSteamClientMissing = errors.New("steam.exe is missing; run `windoof steam setup` to repair Steam")
)

func ErrSteamNoGameFor(query string) error {
	return fmt.Errorf("%w %q; see `windoof steam list`", ErrSteamNoGame, query)
}

// ErrSteamAmbiguous lists the games that match. Each item is one game, for
// example "32360 The Secret of Monkey Island".
func ErrSteamAmbiguous(list []string) error {
	return fmt.Errorf("%w; use the AppID:\n  %s", ErrSteamAmbiguousGame, strings.Join(list, "\n  "))
}
func MsgSteamGameItem(appid int, name string) string { return fmt.Sprintf("%d %s", appid, name) }
func ErrSteamStart(err error) error                  { return ErrPrefixStep("steam.exe", err) }

func MsgSteamStarting() string { return "Starting Steam ..." }
func MsgSteamRaise() string    { return "Steam is already open. Bringing it to the front ..." }
func MsgSteamStartingSilent() string {
	return "Steam is not running. Starting it in the background ..."
}
func MsgSteamProfileOutdated(missing []string) string {
	return "The graphics profile of the steam prefix is old. Run `windoof upgrade steam` to add: " + strings.Join(missing, ", ")
}
func MsgSteamEnded() string { return "Steam has ended." }
func MsgSteamRunGame(appid int, name string) string {
	return fmt.Sprintf("Starting %s (%d) ...", name, appid)
}
func MsgSteamApplaunch(appid int) string {
	return fmt.Sprintf("The game exe is not known. Asking Steam to start app %d ...", appid)
}
func MsgSteamAnticheat(kind string) string {
	return "warning: this game uses anti-cheat (" + kind + "). It may not start under Wine, and online play may be blocked."
}
func MsgSteamStopping() string   { return "Stopping Steam ..." }
func MsgSteamNotRunning() string { return "Steam is not running." }
func MsgSteamStopForce() string {
	return "Steam did not stop in time. Closing all programs in the Steam prefix, also running games ..."
}
func MsgSteamNotReady(wait time.Duration) string {
	return fmt.Sprintf("warning: Steam is not ready after %s. Starting the game anyway; it may not find Steam.", wait)
}
func MsgSteamSetupWaitTimeout(wait time.Duration) string {
	return fmt.Sprintf("Steam setup: programs of the installer still run after %s. Going on without them.", wait)
}
func MsgSteamAppRemoved(app string) string { return "Removed the Mac app " + app }
func MsgSteamAppRemoveFailed(app string, err error) string {
	return "warning: could not remove the Mac app " + app + ": " + err.Error()
}
func MsgSteamAppForeignKept(app string) string {
	return "note: " + app + " was not created by windoof. It was left as it is."
}
func MsgSteamSyncFlushTimeout() string {
	return "Steam sync: Wine did not save the registry in time. The backup may miss the newest changes."
}

// Mac app bundle.
var (
	ErrMacAppForeign  = errors.New("an app that windoof did not create is already there; it was not changed")
	ErrMacAppBadName  = errors.New("the app name is not valid")
	ErrMacAppBadEnv   = errors.New("the variable name for the app is not valid")
	ErrMacAppCodesign = errors.New("could not sign the app")
	ErrMacAppRestore  = errors.New("could not put the old app back")
)

// Steam commands.
const (
	MsgSteamListHeader    = "APPID\tNAME\tFIX\tSTART\tNOTE"
	MsgSteamListEmpty     = "No installed Steam games found."
	MsgSteamStartSteam    = "steam"
	MsgSteamStartRun      = "windoof steam run"
	MsgSteamChangesHeader = "Last fix changes:"
)

func MsgSteamNoteAnticheat(kind string) string { return "anti-cheat (" + kind + "), may not run" }

// MsgSteamNoteHeld is the NOTE of a fix that `windoof upgrade steam
// --rollback` undid. Sync applies it again only in a newer revision.
func MsgSteamNoteHeld(rev int) string {
	return fmt.Sprintf("revision %d undone by rollback; waits for a newer one", rev)
}

// MsgSteamNoteD3DMetal is the NOTE of a fix that asks for D3DMetal.
const MsgSteamNoteD3DMetal = "d3dmetal is not supported in the Steam prefix"

// NoteSteamGameFilesUserChanged is the NOTE of a game whose game files
// were changed by the user. Sync leaves them alone; deleting them brings
// windoof's files back at the next sync.
const NoteSteamGameFilesUserChanged = "game files changed by you; delete them to get windoof's files back"

// NoteSteamGameFilesPending is the NOTE of a game whose fix wants game
// files that are not in place yet.
const NoteSteamGameFilesPending = "game files: will be set at next sync"

// MsgSteamGameFilesPlaced is printed when sync put n game files of windoof
// into the folder of a game.
func MsgSteamGameFilesPlaced(appid int, name string, n int) string {
	return fmt.Sprintf("Put %d game files of windoof into %s (%d)", n, name, appid)
}

// MsgSteamGameFilesRestored is printed when sync gave n game files of a game
// back to the game (original files put back or windoof's files removed).
func MsgSteamGameFilesRestored(appid int, name string, n int) string {
	return fmt.Sprintf("Gave %d game files back to %s (%d)", n, name, appid)
}

// MsgSteamListFix is the FIX column: the fix ID, the applied revision (0:
// not applied yet) and the revision in the index.
func MsgSteamListFix(id string, applied, rev int) string {
	return fmt.Sprintf("%s r%d/%d", id, applied, rev)
}

// MsgSteamD3DMetalWarn is printed when a game's fix asks for D3DMetal.
func MsgSteamD3DMetalWarn(appid int, name, fixID string) string {
	return fmt.Sprintf("warning: fix %s of %s (%d) asks for d3dmetal. The Steam prefix does not support it; the game uses the graphics of the Steam profile.", fixID, name, appid)
}
func MsgSteamChange(at time.Time, appid int, fixID string, from, to int) string {
	return fmt.Sprintf("%s  app %d: fix %s, revision %d -> %d", at.Local().Format("2006-01-02 15:04"), appid, fixID, from, to)
}
func MsgSteamSynced(games, withFix int) string {
	return fmt.Sprintf("Sync done: %d installed games, %d with a fix.", games, withFix)
}
func MsgSteamAppCreated(app string) string { return "Created the Mac app " + app }
func MsgSteamAppSignWarn(err error) string {
	return "warning: " + err.Error() + ". The app may still work; if macOS blocks it, run `windoof steam setup` again."
}
