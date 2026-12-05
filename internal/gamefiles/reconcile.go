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

package gamefiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// planned is one checked path of a Reconcile call.
type planned struct {
	to, path string
	exists   bool
	want     Want   // only for wanted paths
	sha      string // SHA-256 of want.Src
}

// Reconcile brings the game folder in line with want (spec 5.4 steps 1-4).
// dir is the ledger and backup folder of the game (see Dir). library and
// buildID describe the game now; they are stored in the ledger when the
// call succeeds. All paths are checked before the first change. A file the
// user changed is left alone and listed in Result.UserChanged.
func Reconcile(gameDir, library, buildID, dir string, want []Want) (Result, error) {
	var res Result
	root, err := resolveRoot(gameDir)
	if err != nil {
		return res, err
	}
	if clean := filepath.Clean(dir); filepath.Base(filepath.Dir(clean)) == rootName {
		if err := checkStoreRoot(filepath.Dir(clean)); err != nil {
			return res, err
		}
	}
	l, err := LoadLedger(dir)
	if err != nil {
		return res, err
	}

	// Check every path before anything changes.
	var wanted, unwanted []planned
	seen := map[string]bool{}
	seenFold := map[string]bool{} // macOS file systems ignore case
	for _, w := range want {
		if err := checkRel(w.To); err != nil {
			return res, err
		}
		// checkRel allows clean paths only, so no path.Clean here.
		fold := strings.ToLower(w.To)
		if seenFold[fold] {
			return res, ui.ErrGameFileDup(w.To)
		}
		seenFold[fold] = true
		seen[w.To] = true
		sha, err := hashFile(w.Src)
		if err != nil {
			return res, err
		}
		p, ex, err := target(root, w.To, false)
		if err != nil {
			return res, err
		}
		wanted = append(wanted, planned{to: w.To, path: p, exists: ex, want: w, sha: sha})
	}
	var gone []string
	for to := range l.Files {
		if !seen[to] {
			gone = append(gone, to)
		}
	}
	slices.Sort(gone)
	for _, to := range gone {
		p, ex, err := target(root, to, false)
		if err != nil {
			return res, err
		}
		unwanted = append(unwanted, planned{to: to, path: p, exists: ex})
	}

	r := reconciler{root: root, dir: dir, l: l, buildID: buildID, res: &res}
	r.removeTemps(append(slices.Clone(wanted), unwanted...))
	r.l.Library = library
	if r.l.BuildID == "" {
		// First call: store the build ID with the first save, so that a
		// stop during this call cannot make a user edit look like a
		// game update later.
		r.l.BuildID = buildID
	}
	for _, p := range wanted {
		if err := r.wanted(p); err != nil {
			return res, err
		}
	}
	for _, p := range unwanted {
		if err := r.unwanted(p); err != nil {
			return res, err
		}
	}

	r.l.BuildID = buildID
	if len(r.l.Files) == 0 {
		return res, removeLedgerDir(dir)
	}
	return res, r.save()
}

type reconciler struct {
	root, dir, buildID string
	l                  Ledger
	res                *Result
}

// saveHook lets tests stop a run right before (after == false) or right
// after (after == true) a ledger save. It is nil in normal runs.
var saveHook func(after bool) error

func (r *reconciler) save() error {
	if saveHook != nil {
		if err := saveHook(false); err != nil {
			return err
		}
	}
	if err := saveLedger(r.dir, r.l); err != nil {
		return err
	}
	if saveHook != nil {
		return saveHook(true)
	}
	return nil
}

// wanted handles one wanted path (steps 1-3).
func (r *reconciler) wanted(p planned) error {
	e, has := r.l.Files[p.to]
	cur := ""
	if p.exists {
		var err error
		if cur, err = hashFile(p.path); err != nil {
			return err
		}
	}
	keep := Entry{Component: p.want.Component, SHA256: p.sha, OriginalSHA256: e.OriginalSHA256}

	switch {
	case cur == p.sha:
		// Step 1: windoof's file is in place.
		if has {
			if e != keep {
				r.l.Files[p.to] = keep
				return r.save()
			}
			return nil
		}
		// No entry: the game ships the same file, or an earlier run
		// stopped before it saved the ledger. Keep an original either way,
		// so that dropping the file later never deletes a game file.
		orig, err := r.backupSHA(p.to)
		if err != nil {
			return err
		}
		if orig == "" {
			if orig, err = r.backup(p.to, p.path); err != nil {
				return err
			}
		}
		keep.OriginalSHA256 = orig
		r.l.Files[p.to] = keep
		return r.save()

	case !p.exists:
		// Step 2: the file is missing. A backup without a ledger entry is
		// left from a run that stopped early; keep it as the original, so
		// the only copy of an original is never lost.
		if !has {
			orig, err := r.backupSHA(p.to)
			if err != nil {
				return err
			}
			keep.OriginalSHA256 = orig
		}
		return r.place(p, keep)

	case has && e.mine(cur):
		// windoof's file of an older component version, or of a run
		// that stopped while it placed a new version.
		keep.PrevSHA256 = cur
		return r.place(p, keep)

	case has && e.OriginalSHA256 != "" && cur == e.OriginalSHA256:
		// Step 3 a: Steam put its original back ("verify"). If the backup
		// is gone or changed, take the file in the game as the backup
		// again before windoof's file goes over it.
		bsha, err := r.backupSHA(p.to)
		if err != nil {
			return err
		}
		if bsha != e.OriginalSHA256 {
			if keep.OriginalSHA256, err = r.backup(p.to, p.path); err != nil {
				return err
			}
		}
		return r.place(p, keep)

	case !has, r.buildID != r.l.BuildID:
		// Step 3 b: first placement. Step 3 c: a game update brought a
		// new original. Both back up the file as the original.
		orig, err := r.backup(p.to, p.path)
		if err != nil {
			return err
		}
		keep.OriginalSHA256 = orig
		return r.place(p, keep)

	default:
		// Step 3 d: the user changed the file. Leave it alone.
		r.res.UserChanged = append(r.res.UserChanged, p.to)
		if !e.UserChanged {
			e.UserChanged = true
			r.l.Files[p.to] = e
			return r.save()
		}
		return nil
	}
}

// place records windoof's file in the ledger and then copies it into the
// game folder. The ledger is saved first: if the run stops between the two
// steps, the next pass finds an entry and the original (step 3 a or step
// 2), never windoof's file without an entry. When windoof's file of an
// older version is in the game, e.PrevSHA256 names it until the copy is
// done.
func (r *reconciler) place(p planned, e Entry) error {
	dst, _, err := target(r.root, p.to, true)
	if err != nil {
		return err
	}
	e.SHA256 = p.sha
	e.UserChanged = false
	r.l.Files[p.to] = e
	if err := r.save(); err != nil {
		return err
	}
	got, err := copyAtomic(p.want.Src, dst)
	if err != nil {
		return err
	}
	r.res.Placed = append(r.res.Placed, p.to)
	if got != p.sha || e.PrevSHA256 != "" {
		// Record what is there now. got differs from p.sha only when
		// the source changed since it was hashed.
		e.SHA256 = got
		e.PrevSHA256 = ""
		r.l.Files[p.to] = e
		return r.save()
	}
	return nil
}

// unwanted handles one placed path that is no longer wanted (step 4).
func (r *reconciler) unwanted(p planned) error {
	e := r.l.Files[p.to]
	if !p.exists && e.OriginalSHA256 != "" {
		// The file is gone: put the original back, so that the backup
		// is never the only copy that gets deleted.
		if err := r.restore(p.to); err != nil {
			return err
		}
	}
	if p.exists {
		cur, err := hashFile(p.path)
		if err != nil {
			return err
		}
		if e.mine(cur) {
			if e.OriginalSHA256 != "" {
				if err := r.restore(p.to); err != nil {
					return err
				}
			} else {
				if err := os.Remove(p.path); err != nil {
					return err
				}
				r.res.Removed = append(r.res.Removed, p.to)
			}
		}
	}
	// Drop the entry first, then the backup. A stop in between leaves a
	// backup without an entry, which is kept (see removeLedgerDir), never
	// an entry whose backup is gone.
	delete(r.l.Files, p.to)
	if err := r.save(); err != nil {
		return err
	}
	return r.removeBackup(p.to)
}

// restore copies the backup of to back into the game folder. The backup
// must still have the recorded SHA-256.
func (r *reconciler) restore(to string) error {
	e := r.l.Files[to]
	bp, err := r.backupPath(to, false)
	if err != nil {
		return ui.ErrGameFileBackup(filepath.Join(r.dir, origDir, filepath.FromSlash(to)))
	}
	if sha, err := hashFile(bp); err != nil || sha != e.OriginalSHA256 {
		return ui.ErrGameFileBackup(bp)
	}
	dst, _, err := target(r.root, to, true)
	if err != nil {
		return err
	}
	if _, err := copyAtomic(bp, dst); err != nil {
		return err
	}
	r.res.Restored = append(r.res.Restored, to)
	return nil
}

// removeTemps removes temp files that a stopped run left behind. It looks
// only in the folders of the checked targets in the game folder, in the
// ledger folder and in the matching folders below <dir>/orig. Only regular
// files whose name starts with tempPrefix go; symlinks and folders stay.
// Errors are ignored: a leftover temp file does no harm.
func (r *reconciler) removeTemps(ps []planned) {
	dirs := map[string]bool{}
	if fi, err := os.Lstat(r.dir); err == nil && fi.IsDir() {
		dirs[filepath.Clean(r.dir)] = true
	}
	for _, p := range ps {
		// p.path has a resolved parent inside the game folder when the
		// parent exists.
		if d := filepath.Dir(p.path); inside(r.root, d) {
			dirs[d] = true
		}
		if bp, err := r.backupPath(p.to, false); err == nil {
			dirs[filepath.Dir(bp)] = true
		}
	}
	for d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if strings.HasPrefix(de.Name(), tempPrefix) && de.Type().IsRegular() {
				_ = os.Remove(filepath.Join(d, de.Name()))
			}
		}
	}
}

// backupPath is the path of the backup of to below <dir>/orig.
func (r *reconciler) backupPath(to string, create bool) (string, error) {
	orig := filepath.Join(r.dir, origDir)
	if create {
		if err := os.MkdirAll(orig, 0o755); err != nil {
			return "", err
		}
	}
	root, err := resolveRoot(orig)
	if err != nil {
		return "", err
	}
	p, _, err := target(root, to, create)
	return p, err
}

// backup copies the game file at src into the backup folder and returns
// its SHA-256.
func (r *reconciler) backup(to, src string) (string, error) {
	bp, err := r.backupPath(to, true)
	if err != nil {
		return "", err
	}
	return copyAtomic(src, bp)
}

// backupSHA returns the SHA-256 of an existing backup, or "".
func (r *reconciler) backupSHA(to string) (string, error) {
	bp, err := r.backupPath(to, false)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sha, err := hashFile(bp)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return sha, err
}

// removeBackup removes the backup of to and then the empty folders above
// it, up to and including <dir>/orig.
func (r *reconciler) removeBackup(to string) error {
	bp, err := r.backupPath(to, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.Remove(bp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	origRoot, err := resolveRoot(filepath.Join(r.dir, origDir))
	if err != nil {
		return nil
	}
	for d := filepath.Dir(bp); inside(origRoot, d); d = filepath.Dir(d) {
		// os.Remove fails on a folder that is not empty; that ends the walk.
		if os.Remove(d) != nil || d == origRoot {
			break
		}
	}
	return nil
}

// removeLedgerDir removes the ledger folder when it holds no entries any
// more. A backup that is still in orig/ (left from a run that stopped early)
// is never deleted here: then only the ledger file goes. The whole folder is
// removed only when dir has the shape of Dir (".windoof-gamefiles/<appid>"),
// is a real folder, and its parent is a real folder, too.
func removeLedgerDir(dir string) error {
	fi, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	clean := filepath.Clean(dir)
	shaped := appIDName(filepath.Base(clean)) && filepath.Base(filepath.Dir(clean)) == rootName
	if shaped {
		if err := checkStoreRoot(filepath.Dir(clean)); err != nil {
			return err
		}
	}
	keep, err := hasFiles(filepath.Join(clean, origDir))
	if err != nil {
		return err
	}
	if shaped && fi.IsDir() && !keep {
		if err := os.RemoveAll(clean); err != nil {
			return fmt.Errorf("%s: %w", clean, err)
		}
		return nil
	}
	if err := os.Remove(filepath.Join(clean, ledgerFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !keep {
		_ = os.Remove(filepath.Join(clean, origDir))
		_ = os.Remove(clean)
	}
	return nil
}

// hasFiles reports whether anything other than folders lies below dir.
// Symlinks are not followed; they count as files.
func hasFiles(dir string) (bool, error) {
	found := false
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return found, err
}

// checkStoreRoot refuses a ".windoof-gamefiles" folder that is a symlink
// or not a folder. A missing one is fine.
func checkStoreRoot(p string) error {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return ui.ErrGameFilesStore(p)
	}
	return nil
}

// Cleanup drops the ledger folders of games that are no longer installed
// (spec 5.4 step 5). A folder is dropped only when installed does not name
// the game, the ledger's library can be read (readable returns true) and
// the app manifest of the game is gone from that library. A folder is kept
// when its ledger names no library or when its name is not a plain AppID.
// Symlinks are never followed.
func Cleanup(prefixDir string, installed map[int]bool, readable func(lib string) bool) error {
	base := filepath.Join(prefixDir, rootName)
	if err := checkStoreRoot(base); err != nil {
		return err
	}
	entries, err := os.ReadDir(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, de := range entries {
		name := de.Name()
		if !de.IsDir() || de.Type()&fs.ModeSymlink != 0 || !appIDName(name) {
			continue
		}
		appid, err := strconv.Atoi(name)
		if err != nil || installed[appid] {
			continue
		}
		dir := filepath.Join(base, name)
		if filepath.Dir(dir) != filepath.Clean(base) || filepath.Base(dir) != name {
			continue
		}
		l, err := LoadLedger(dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		if l.Library == "" || !readable(l.Library) {
			continue
		}
		// The game counts as removed only when its manifest is gone from
		// the ledger's own library, too.
		manifest := filepath.Join(l.Library, "steamapps", "appmanifest_"+name+".acf")
		if _, err := os.Lstat(manifest); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
		}
	}
	return errors.Join(errs...)
}
