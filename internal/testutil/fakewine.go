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

// Package testutil holds helpers for tests of other packages.
package testutil

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
)

// fakeScript logs every call as one JSON line to $FAKEWINE_LOG. It is POSIX sh.
// Arguments with newlines are not supported.
//
// If $FAKEWINE_ON_RUN is set and one argument ends in .exe (any case), the
// script runs it with `sh -c`; the arguments of the call are "$@" there.
//
// If $FAKEWINE_ON_SERVER is set, every call of wineserver runs it with
// `sh -c` (for example to make `wineserver -w` hang).
//
// If $FAKEWINE_STDERR is set, every call prints it to stderr. If
// $FAKEWINE_EXE_EXIT is set, calls with an argument that ends in .exe or .msi
// exit with it (other calls use $FAKEWINE_EXIT).
//
// If $FAKEWINE_REG_DIR is set, `regedit /S Z:\...` copies the imported file
// to $FAKEWINE_REG_DIR/<n>.reg (n counts from 1).
const fakeScript = `#!/bin/sh
if [ -n "$FAKEWINE_STDERR" ]; then
	printf '%s\n' "$FAKEWINE_STDERR" >&2
fi
tab=$(printf '\t')
esc() {
	printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' -e "s/$tab/\\\\t/g"
}
if [ -n "$FAKEWINE_LOG" ]; then
	line='{"argv":['
	sep=
	for a in "$@"; do
		line="$line$sep\"$(esc "$a")\""
		sep=,
	done
	line="$line],\"env\":{"
	sep=
	for v in WINEPREFIX WINEARCH WINEDLLOVERRIDES VK_DRIVER_FILES CX_LIBVULKAN CX_ACTIVE_GRAPHICS_BACKEND SteamAppId SteamGameId; do
		if eval "[ -n \"\${$v+x}\" ]"; then
			eval "val=\$$v"
			line="$line$sep\"$v\":\"$(esc "$val")\""
			sep=,
		fi
	done
	line="$line},\"cwd\":\"$(esc "$(pwd)")\"}"
	printf '%s\n' "$line" >> "$FAKEWINE_LOG"
fi
if [ "$1" = wineboot ] && [ -n "$WINEPREFIX" ]; then
	mkdir -p "$WINEPREFIX/drive_c/windows/system32" "$WINEPREFIX/drive_c/windows/syswow64"
	: > "$WINEPREFIX/system.reg"
fi
if [ -n "$FAKEWINE_REG_DIR" ] && [ "$1" = regedit ] && [ "$2" = /S ]; then
	src=$(printf '%s' "$3" | sed -e 's/^[Zz]://' -e 's|\\|/|g')
	mkdir -p "$FAKEWINE_REG_DIR"
	n=$(($(ls "$FAKEWINE_REG_DIR" | wc -l) + 1))
	cp "$src" "$FAKEWINE_REG_DIR/$n.reg"
fi
if [ -n "$FAKEWINE_ON_SERVER" ]; then
	case "$0" in
	*/wineserver) sh -c "$FAKEWINE_ON_SERVER" fakewine "$@" ;;
	esac
fi
if [ -n "$FAKEWINE_ON_RUN" ]; then
	for a in "$@"; do
		case "$a" in
		*.[eE][xX][eE])
			sh -c "$FAKEWINE_ON_RUN" fakewine "$@"
			break
			;;
		esac
	done
fi
if [ -n "$FAKEWINE_EXE_EXIT" ]; then
	for a in "$@"; do
		case "$a" in
		*.[eE][xX][eE]|*.[mM][sS][iI])
			exit "$FAKEWINE_EXE_EXIT"
			;;
		esac
	done
fi
exit "${FAKEWINE_EXIT:-0}"
`

// FakeRuntime creates bin/wine and bin/wineserver (shell scripts) in dir and
// returns a runtime that points to them.
func FakeRuntime(t *testing.T, dir string) wdruntime.Runtime {
	t.Helper()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"wine", "wineserver"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fakeScript), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return wdruntime.Runtime{
		ID: "fake", Dir: dir, WineBin: "bin/wine", WineserverBin: "bin/wineserver",
		Arch: "x86_64",
		Caps: index.Capabilities{Backends: []config.Backend{config.WineD3D, config.DXVK, config.Vulkan}},
	}
}

// WineCall is one logged call of the fake wine or wineserver.
type WineCall struct {
	Argv []string
	Env  map[string]string
	Cwd  string
}

// ReadWineLog reads the log written by the fake wine scripts.
func ReadWineLog(t *testing.T, path string) []WineCall {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var calls []WineCall
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var c WineCall
		if err := dec.Decode(&c); err != nil {
			t.Fatalf("bad wine log: %v", err)
		}
		calls = append(calls, c)
	}
	return calls
}
