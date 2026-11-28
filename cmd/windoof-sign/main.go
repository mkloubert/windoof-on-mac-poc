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

// Command windoof-sign creates ed25519 keys and signs index archives.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 2 && args[0] == "keygen":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		return writeKeys(args[1], priv, pub)
	case len(args) == 3 && args[0] == "sign":
		keyB64, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		raw, err := base64.StdEncoding.DecodeString(string(trim(keyB64)))
		if err != nil {
			return err
		}
		if len(raw) != ed25519.PrivateKeySize {
			return ui.ErrSignBadKey(args[1])
		}
		data, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		sig := ed25519.Sign(ed25519.PrivateKey(raw), data)
		return os.WriteFile(args[2]+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644)
	}
	return errors.New(ui.MsgSignUsage)
}

// createNew creates path for writing and fails if it exists.
func createNew(path string, mode os.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return nil, ui.ErrSignKeyExists(path)
	}
	return f, err
}

// writeKeys writes base.key and base.pub. It never overwrites a key: if
// one of the files exists, nothing is written.
func writeKeys(base string, priv ed25519.PrivateKey, pub ed25519.PublicKey) error {
	kf, err := createNew(base+".key", 0o600)
	if err != nil {
		return err
	}
	pf, err := createNew(base+".pub", 0o644)
	if err != nil {
		kf.Close()
		os.Remove(base + ".key")
		return err
	}
	_, err1 := kf.WriteString(base64.StdEncoding.EncodeToString(priv) + "\n")
	_, err2 := pf.WriteString(base64.StdEncoding.EncodeToString(pub) + "\n")
	return errors.Join(err1, err2, kf.Close(), pf.Close())
}

func trim(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}
