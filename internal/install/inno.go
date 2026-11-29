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

package install

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/peinfo"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// gogDir is the folder in drive_c that holds unpacked GOG games.
const gogDir = "GOG Games"

// innoTool returns the path of innoextract when setup must be unpacked with
// it, or "" when setup runs in Wine. It fails when setup is an Inno Setup
// installer but innoextract is missing or cannot read it.
func innoTool(ctx context.Context, setup string, o Options, log io.Writer) (string, error) {
	if o.RunInstaller || strings.EqualFold(filepath.Ext(setup), ".msi") {
		return "", nil
	}
	isInno, err := peinfo.IsInnoSetup(setup)
	if err != nil {
		return "", ui.ErrInnoCheck(err)
	}
	if !isInno {
		return "", nil
	}
	look := o.LookPath
	if look == nil {
		look = exec.LookPath
	}
	tool, err := look("innoextract")
	if err != nil {
		return "", ui.ErrInnoextractMissing()
	}
	// The file list is long and not useful, so only stderr goes to the log.
	cmd := innoCmd(ctx, tool, setup, io.Discard, log, "--list", "--silent", setup)
	if err := cmd.Run(); err != nil {
		// A Ctrl-C also stops innoextract with an exit error. That is not
		// an old innoextract.
		if cerr := ctx.Err(); cerr != nil {
			return "", cerr
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return "", ui.ErrPrefixStep("innoextract --list", err)
		}
		return "", ui.ErrInnoUnsupported(innoVersion(ctx, tool))
	}
	return tool, nil
}

// innoCmd builds an innoextract call that runs in the folder of setup, so
// that innoextract finds the -N.bin parts next to it.
func innoCmd(ctx context.Context, tool, setup string, stdout, stderr io.Writer, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir = filepath.Dir(setup)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd
}

// innoVersion returns the first line of `innoextract --version`.
func innoVersion(ctx context.Context, tool string) string {
	b, err := exec.CommandContext(ctx, tool, "--version").Output()
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if err != nil || line == "" {
		return "innoextract"
	}
	return line
}

// unpackInno unpacks setup into drive_c/GOG Games/<title> of the prefix and
// then calls finish. winPath is the program from the GOG info file. When
// there is none, opts holds the sorted Windows paths of the exe files in the
// game folder. When a step after the move fails, the game folder is moved
// back into the temporary folder, so that it is removed and a new try works.
func unpackInno(ctx context.Context, tool, setup, prefixDir, name string, log io.Writer, finish func(winPath string, opts []string) error) error {
	drive := filepath.Join(prefixDir, "drive_c")
	tmp, err := os.MkdirTemp(drive, ".windoof-unpack-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		return err
	}
	cmd := innoCmd(ctx, tool, setup, log, log, "--silent", "--exclude-temp", "--output-dir", out, setup)
	if err := cmd.Run(); err != nil {
		return ui.ErrPrefixStep("innoextract", err)
	}
	// A stop (Ctrl-C) can come just when innoextract ends. Then the files
	// may be incomplete, so they are not moved.
	if err := ctx.Err(); err != nil {
		return err
	}
	app, err := gameRoot(tmp, out)
	if err != nil {
		return err
	}
	if err := download.VerifySymlinks(app); err != nil {
		return ui.ErrInnoUnsafeLink(err)
	}
	gogTitle, task, ok, err := gogInfo(app)
	if err != nil {
		return err
	}
	title := safeTitle(gogTitle)
	if title == "" {
		title = safeTitle(name)
	}
	if title == "" {
		return ui.ErrInnoNoTitle(name) // a valid prefix name is never empty here
	}
	gog := filepath.Join(drive, gogDir)
	if err := makeGogDir(gog); err != nil {
		return err
	}
	target := filepath.Join(gog, title)
	if _, err := os.Lstat(target); err == nil {
		return ui.ErrInstallTargetExists(target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(app, target); err != nil {
		return err
	}
	winPath, opts, err := findProgram(prefixDir, title, target, task, ok, log)
	if err == nil {
		err = finish(winPath, opts)
	}
	if err != nil {
		if rerr := os.Rename(target, app); rerr != nil {
			return errors.Join(err, rerr)
		}
		// Remove the GOG Games folder when it is empty now. Os.Remove fails
		// on a folder with other games, which is what we want.
		_ = os.Remove(filepath.Dir(target))
	}
	return err
}

// makeGogDir makes the GOG Games folder when it is not there. It fails when
// the path is a link or not a folder, so that no game is moved out of the
// prefix.
func makeGogDir(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return ui.ErrGogDirUnsafe(dir)
	}
	return nil
}

// innoConstDirs are the folders that innoextract makes for Inno Setup
// constants, in lower case. They hold files for the system, not the game.
var innoConstDirs = map[string]bool{
	"tmp": true, "commonappdata": true, "userappdata": true, "localappdata": true,
	"sys": true, "syswow64": true, "win": true, "fonts": true,
	"userdocs": true, "commondocs": true, "userdesktop": true, "commondesktop": true,
	"userstartmenu": true, "commonstartmenu": true, "userprograms": true, "commonprograms": true,
	"userstartup": true, "commonstartup": true, "group": true, "sendto": true,
	"userfavorites": true, "commonfavorites": true, "usertemplates": true, "commontemplates": true,
	"cf": true, "cf32": true, "cf64": true, "pf": true, "pf32": true, "pf64": true,
	"dao": true, "sd": true, "src": true,
}

// gameRoot returns the folder with the game files from the innoextract
// output in out. Old versions put them in out/app. New versions put them in
// the top of out, next to the folders for Inno constants. In that case the
// game entries are moved into tmp/game.
func gameRoot(tmp, out string) (string, error) {
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	var game []os.DirEntry
	for _, e := range entries {
		if !innoConstDirs[strings.ToLower(e.Name())] {
			game = append(game, e)
		}
	}
	if len(game) == 0 {
		return "", ui.ErrInnoNoApp()
	}
	root := filepath.Join(tmp, "game")
	if len(game) == 1 && strings.EqualFold(game[0].Name(), "app") {
		root = filepath.Join(out, game[0].Name())
	} else {
		if err := os.Mkdir(root, 0o755); err != nil {
			return "", err
		}
		for _, e := range game {
			if err := os.Rename(filepath.Join(out, e.Name()), filepath.Join(root, e.Name())); err != nil {
				return "", err
			}
		}
	}
	if fi, err := os.Lstat(root); err != nil || !fi.IsDir() {
		return "", ui.ErrInnoNoApp()
	}
	return root, nil
}

// findProgram returns the GOG task program when its file exists, or else the
// sorted exe files in the top folder of the game.
func findProgram(prefixDir, title, target string, task gogTask, ok bool, log io.Writer) (string, []string, error) {
	base := `C:\` + gogDir + `\` + title + `\`
	if ok {
		if task.Arguments != "" {
			io.WriteString(log, ui.MsgInnoArguments(task.Arguments)+"\n")
		}
		win := base + strings.ReplaceAll(task.Path, "/", `\`)
		if p, err := apps.WinToUnix(prefixDir, win); err == nil {
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				return win, nil, nil
			}
		}
	}
	exes, err := gameExes(target)
	for i, e := range exes {
		exes[i] = base + e
	}
	return "", exes, err
}

// gameExes returns the sorted names of the exe files in the top folder of a
// game, without uninstallers and known helper programs.
func gameExes(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		n := strings.ToLower(e.Name())
		if !e.Type().IsRegular() || filepath.Ext(n) != ".exe" || isHelperExe(n) {
			continue
		}
		out = append(out, e.Name())
	}
	slices.Sort(out)
	return out, nil
}

// isHelperExe reports whether the lower-case file name n is an uninstaller
// or a helper that is not the game.
func isHelperExe(n string) bool {
	for _, p := range []string{"unins", "uninstall", "vcredist"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return slices.Contains([]string{"unitycrashhandler32.exe", "unitycrashhandler64.exe", "dxsetup.exe"}, n)
}

// gogTask is the main play task from a GOG info file.
type gogTask struct {
	Path, Arguments, WorkingDir string
}

type gogInfoFile struct {
	Name      string `json:"name"`
	PlayTasks []struct {
		IsPrimary  bool   `json:"isPrimary"`
		Type       string `json:"type"`
		Path       string `json:"path"`
		Arguments  string `json:"arguments"`
		WorkingDir string `json:"workingDir"`
	} `json:"playTasks"`
}

// gogInfo reads the first goggame-*.info file in dir. ok is false when
// there is no such file or no primary file task.
func gogInfo(dir string) (title string, task gogTask, ok bool, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "goggame-*.info"))
	if err != nil || len(files) == 0 {
		return "", gogTask{}, false, err
	}
	sort.Strings(files)
	data, err := os.ReadFile(files[0])
	if err != nil {
		return "", gogTask{}, false, err
	}
	var info gogInfoFile
	if err := json.Unmarshal(data, &info); err != nil {
		return "", gogTask{}, false, err
	}
	for _, t := range info.PlayTasks {
		if t.IsPrimary && t.Type == "FileTask" {
			return info.Name, gogTask{Path: t.Path, Arguments: t.Arguments, WorkingDir: t.WorkingDir}, true, nil
		}
	}
	return info.Name, gogTask{}, false, nil
}

// safeTitle makes a title usable as one folder name. It returns "" when
// nothing usable is left.
func safeTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.Trim(s, " .")
}
