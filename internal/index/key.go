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
	"crypto/ed25519"
	"encoding/base64"
	"os"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// DefaultURL is the location of the signed index archive.
const DefaultURL = "https://github.com/mkloubert/windoof-index/releases/latest/download/index.tar.gz"

// DefaultPublicKeyB64 is the base64 ed25519 public key; set via ldflags.
var DefaultPublicKeyB64 = ""

// ParsePublicKey decodes a base64 ed25519 public key. An empty string yields
// ui.ErrNoIndexKey.
func ParsePublicKey(b64 string) (ed25519.PublicKey, error) {
	if b64 == "" {
		return nil, ui.ErrNoIndexKey
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, ui.ErrIndexKeyFormat(err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, ui.ErrIndexKeyFormat(os.ErrInvalid)
	}
	return ed25519.PublicKey(raw), nil
}

// KeyFromEnv returns the key from WINDOOF_INDEX_PUBKEY, else DefaultPublicKeyB64.
func KeyFromEnv() (ed25519.PublicKey, error) {
	if v := os.Getenv("WINDOOF_INDEX_PUBKEY"); v != "" {
		return ParsePublicKey(v)
	}
	return ParsePublicKey(DefaultPublicKeyB64)
}
