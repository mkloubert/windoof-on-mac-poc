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

// Package download fetches hash-verified files and extracts archives atomically.
package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Fetcher downloads files into a content-addressed cache.
type Fetcher struct {
	Client   *http.Client
	CacheDir string
	Progress io.Writer // optional, receives line-based progress
}

func fileSHA(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Fetch returns CacheDir/<sha256hex>, downloading url first if no valid cached copy exists.
func (f Fetcher) Fetch(ctx context.Context, url, sha256hex string) (string, error) {
	want := strings.ToLower(sha256hex)
	if err := os.MkdirAll(f.CacheDir, 0o755); err != nil {
		return "", err
	}
	final := filepath.Join(f.CacheDir, want)
	if got, err := fileSHA(final); err == nil {
		if got == want {
			return final, nil
		}
		os.Remove(final)
	}
	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", ui.ErrDownload(url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", ui.ErrDownload(url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ui.ErrDownloadStatus(url, resp.Status)
	}
	// A unique name, so that parallel downloads do not write the same file.
	out, err := os.CreateTemp(f.CacheDir, want+".*.part")
	if err != nil {
		return "", err
	}
	part := out.Name()
	h := sha256.New()
	pw := &progressWriter{w: io.MultiWriter(out, h), out: f.Progress, total: resp.ContentLength}
	_, err = io.Copy(pw, resp.Body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return "", ui.ErrDownload(url, err)
	}
	pw.report()
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(part)
		return "", ui.ErrDownloadHash(url, got, want)
	}
	if err := os.Rename(part, final); err != nil {
		os.Remove(part)
		return "", err
	}
	return final, nil
}

type progressWriter struct {
	w        io.Writer
	out      io.Writer
	total    int64
	done     int64
	lastStep int64
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	if step := p.done >> 22; step > p.lastStep { // every 4 MiB
		p.lastStep = step
		p.report()
	}
	return n, err
}

func (p *progressWriter) report() {
	if p.out != nil {
		io.WriteString(p.out, ui.DownloadProgress(p.done, p.total))
	}
}
