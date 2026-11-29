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

func ErrEntryNoMatch(id string) error { return fmt.Errorf("entry %s: %s", id, MsgNoMatch) }
func ErrEntryEnvNotAllowed(id, k string) error {
	return fmt.Errorf("entry %s: environment variable %q is not allowed", id, k)
}
func ErrEntryOverrideNotAllowed(id, dll, v string) error {
	return fmt.Errorf("entry %s: DLL override %q=%q is not allowed", id, dll, v)
}
func ErrEntryRegType(id, t string) error {
	return fmt.Errorf("entry %s: registry type %q is not allowed", id, t)
}
func ErrEntryWrap(id string, err error) error { return fmt.Errorf("entry %s: %w", id, err) }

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
func IndexWhatRuntime(id string) string { return "runtime " + id }
func IndexWhatComponent(name, ver string) string {
	return "component " + name + " " + ver
}
func IndexWhatDep(verb string) string           { return "dependency " + verb }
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

// ErrEntryRegKey is returned for registry keys that could start code later.
func ErrEntryRegKey(id, key, name string) error {
	return fmt.Errorf("entry %s: registry key %q (value %q) is not allowed", id, key, name)
}

func ErrRegBadChars(key, name string) error {
	return fmt.Errorf("registry value %q in %q has control characters or brackets", name, key)
}
func ErrRegBadDword(key, name, v string) error {
	return fmt.Errorf("registry value %q in %q: %q is not a valid REG_DWORD number", name, key, v)
}

// Dependencies.
// ErrUnknownVerb is the base error for a verb that nothing can install.
var ErrUnknownVerb = errors.New("unknown dependency")

func ErrUnknownVerbNamed(verb string) error {
	return fmt.Errorf("%w %q (not in the index, and winetricks is not installed)", ErrUnknownVerb, verb)
}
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
)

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
