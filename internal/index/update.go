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

package index

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const checkInterval = 24 * time.Hour

// Updater fetches, verifies and caches the signed index.
type Updater struct {
	URL       string
	PublicKey ed25519.PublicKey
	Layout    paths.Layout
	Get       func(ctx context.Context, url string) ([]byte, error)
	Now       func() time.Time
}

func httpGet(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ui.ErrIndexHTTP(url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// loadCache loads the cached index. A missing or unparseable index.toml is an
// error (cache miss); skipped entries are returned as a warning.
func (u Updater) loadCache() (*Index, string, error) {
	idx, fatal, errs := load(u.Layout.IndexDir(), u.Layout.LocalFixes())
	if fatal != nil {
		return nil, "", fatal
	}
	warn := ""
	if len(errs) > 0 {
		warn = ui.MsgIndexSkipped(len(errs), errs[0])
	}
	if ids := idx.Fixes.TooNew(); len(ids) > 0 {
		warn = joinWarn(warn, ui.MsgFixesNeedNewer(ids))
	}
	return idx, warn, nil
}

func joinWarn(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

// Ensure returns a usable index, refreshing it at most once per day unless
// force is set. The string is a warning (offline cache in use, skipped entries).
func (u Updater) Ensure(ctx context.Context, force bool) (*Index, string, error) {
	if len(u.PublicKey) != ed25519.PublicKeySize {
		return nil, "", ui.ErrNoIndexKey
	}
	now := time.Now
	if u.Now != nil {
		now = u.Now
	}
	cached, cwarn, cerr := u.loadCache()
	checked := filepath.Join(u.Layout.IndexDir(), ".checked")
	if !force && cerr == nil {
		if st, err := os.Stat(checked); err == nil && now().Sub(st.ModTime()) < checkInterval {
			return cached, cwarn, nil
		}
	}
	if err := u.refresh(ctx, now()); err != nil {
		if cerr == nil {
			warn := ui.MsgIndexOffline(err)
			if errors.Is(err, ui.ErrIndexSignature) {
				warn = ui.MsgIndexBadSignature(err)
			}
			return cached, joinWarn(warn, cwarn), nil
		}
		return nil, "", fmt.Errorf("%w: %v", ui.ErrNoIndex, err)
	}
	idx, warn, err := u.loadCache()
	if err != nil {
		return nil, "", err
	}
	return idx, warn, nil
}

func (u Updater) refresh(ctx context.Context, now time.Time) error {
	get := u.Get
	if get == nil {
		get = httpGet
	}
	body, err := get(ctx, u.URL)
	if err != nil {
		return err
	}
	sigB64, err := get(ctx, u.URL+".sig")
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigB64)))
	if err != nil || !ed25519.Verify(u.PublicKey, body, sig) {
		return ui.ErrIndexSignature
	}

	dir := u.Layout.IndexDir()
	if err := os.MkdirAll(u.Layout.Root, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(u.Layout.Root, "index-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(body)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}

	unlock, err := u.Layout.LockShared()
	if err != nil {
		return err
	}
	defer unlock()
	newDir, oldDir := dir+".new", dir+".old"
	os.RemoveAll(newDir)
	os.RemoveAll(oldDir)
	if err := download.Extract(tmp.Name(), newDir, ""); err != nil {
		return err
	}
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, oldDir); err != nil {
			os.RemoveAll(newDir)
			return err
		}
	}
	if err := os.Rename(newDir, dir); err != nil {
		os.Rename(oldDir, dir) // restore
		return err
	}
	os.RemoveAll(oldDir)
	checked := filepath.Join(dir, ".checked")
	if err := os.WriteFile(checked, nil, 0o644); err != nil {
		return err
	}
	return os.Chtimes(checked, now, now)
}
