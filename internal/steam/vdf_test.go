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

package steam_test

import (
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
)

const acfSample = `"AppState"
{
	"appid"		"32360"
	"Universe"		"1"
	// a comment
	"name"		"The Secret of Monkey Island™ Special Edition"
	"StateFlags"		"4"
	"installdir"		"The Secret of Monkey Island"
	"UserConfig"
	{
		"language"		"german"
		"quote"		"say \"hi\" C:\\x"
	}
}
`

func TestParseTextACF(t *testing.T) {
	kv, err := steam.ParseText(strings.NewReader(acfSample))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := kv.Get("appstate", "APPID"); !ok || v.Value != "32360" {
		t.Fatalf("appid: %v %v", v, ok)
	}
	if v, ok := kv.Get("AppState", "name"); !ok || v.Value != "The Secret of Monkey Island™ Special Edition" {
		t.Fatalf("name: %q", v.Value)
	}
	if v, ok := kv.Get("AppState", "UserConfig", "quote"); !ok || v.Value != `say "hi" C:\x` {
		t.Fatalf("quote: %q", v.Value)
	}
	if _, ok := kv.Get("AppState", "nope"); ok {
		t.Fatal("found missing key")
	}
}

func TestParseTextLimits(t *testing.T) {
	deep := strings.Repeat(`"a" {`, 65) + strings.Repeat("}", 65)
	if _, err := steam.ParseText(strings.NewReader(deep)); err == nil {
		t.Fatal("depth 65 must fail")
	}
	ok := strings.Repeat(`"a" {`, 64) + strings.Repeat("}", 64)
	if _, err := steam.ParseText(strings.NewReader(ok)); err != nil {
		t.Fatalf("depth 64: %v", err)
	}
	for _, in := range []string{`"abc`, `"a" {`, `"a" "b`, `}`, `"a"`, `"a\`} {
		if _, err := steam.ParseText(strings.NewReader(in)); err == nil {
			t.Fatalf("expected error for %q", in)
		}
	}
	big := strings.NewReader(`"a" "` + strings.Repeat("x", 16<<20) + `"`)
	if _, err := steam.ParseText(big); err == nil {
		t.Fatal("too big input must fail")
	}
}
