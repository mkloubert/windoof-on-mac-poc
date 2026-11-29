# WinDoof
# Copyright (C) 2026  Marcel Joachim Kloubert
#
# This program is free software: you can redistribute it and/or modify
# it under the terms of the GNU Affero General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# This program is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU Affero General Public License for more details.
#
# You should have received a copy of the GNU Affero General Public License
# along with this program.  If not, see <http://www.gnu.org/licenses/>.

VERSION ?= dev
# Base64 ed25519 public key that verifies the index. A release build
# (VERSION other than dev) needs it.
INDEX_PUBKEY ?=
# Private key file for "make sign-index".
SIGN_KEY ?=
# A leading "~/" is not expanded by the shell in "make VAR=~/...", so do it here.
SIGN_KEY_FILE = $(patsubst ~/%,$(HOME)/%,$(SIGN_KEY))
# Folder with index.toml and fixes/ for "make index-tarball".
INDEX_DIR ?= index
# The index archive that "make index-tarball" writes and "make sign-index" signs.
INDEX_FILE ?= index.tar.gz

LDFLAGS = -X main.version=$(VERSION) -X github.com/mkloubert/windoof-on-mac-poc/internal/index.DefaultPublicKeyB64=$(INDEX_PUBKEY)

.PHONY: build test index-tarball sign-index

build:
	@if [ -z "$(INDEX_PUBKEY)" ] && [ "$(VERSION)" != "dev" ]; then \
		echo "error: INDEX_PUBKEY is empty; a release build needs it: make build VERSION=$(VERSION) INDEX_PUBKEY=<base64 public key>"; \
		exit 1; \
	fi
	GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/windoof ./cmd/windoof

test:
	go test ./...

# Packs $(INDEX_DIR)/index.toml and $(INDEX_DIR)/fixes/ into $(INDEX_FILE).
index-tarball:
	@test -f "$(INDEX_DIR)/index.toml" || { echo "error: $(INDEX_DIR)/index.toml not found (set INDEX_DIR=<folder>)"; exit 1; }
	COPYFILE_DISABLE=1 tar -czf "$(INDEX_FILE)" -C "$(INDEX_DIR)" index.toml $$(test -d "$(INDEX_DIR)/fixes" && echo fixes)

# Writes $(INDEX_FILE).sig next to the index archive.
sign-index:
	@test -n "$(SIGN_KEY)" || { echo "usage: make sign-index SIGN_KEY=<key file> [INDEX_FILE=<index.tar.gz>]"; exit 1; }
	go run ./cmd/windoof-sign sign "$(SIGN_KEY_FILE)" "$(INDEX_FILE)"
