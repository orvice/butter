// Package licenses keeps the texts that have to ship with the app: its own
// license, and those of what is linked into it. They are in resources, which
// mygo build copies into the bundle.
//
// After a change of the dependencies: make licenses
package licenses

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the files")

const resources = "../../resources/"

type module struct {
	Path, Version, Dir string
	Replace            *module
	Main               bool
}

// linked are the modules that the app contains on either architecture.
func linked(t *testing.T) []module {
	t.Helper()
	found := map[string]module{}
	for _, arch := range []string{"arm64", "amd64"} {
		cmd := exec.Command("go", "list", "-deps", "-json=Module", "./cmd/butter-desktop")
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH="+arch, "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		for dec := json.NewDecoder(bytes.NewReader(out)); ; {
			var p struct{ Module *module }
			if err := dec.Decode(&p); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			// Butter's own modules are under its own license.
			if m := p.Module; m != nil && !m.Main && !strings.HasPrefix(m.Path, "go.orx.me/apps/butter") {
				found[m.Path] = *m
			}
		}
	}
	var out []module
	for _, m := range found {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b module) int { return strings.Compare(a.Path, b.Path) })
	return out
}

const octicons = `MIT License

Copyright (c) GitHub Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`

// notices has every license and notice of the linked modules.
func notices(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("Butter Desktop contains the software below, under these licenses.\n")
	section := func(name, text string) {
		fmt.Fprintf(&b, "\n%s\n%s\n\n%s\n", strings.Repeat("=", 78), name, strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")))
	}
	for _, m := range linked(t) {
		var files []string
		entries, err := os.ReadDir(m.Dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := strings.ToUpper(e.Name())
			if !e.IsDir() && (strings.HasPrefix(name, "LICENSE") || strings.HasPrefix(name, "LICENCE") || strings.HasPrefix(name, "COPYING") || strings.HasPrefix(name, "NOTICE")) {
				files = append(files, e.Name())
			}
		}
		if len(files) == 0 {
			t.Fatalf("%s has no license: add it by hand", m.Path)
		}
		for _, f := range files {
			text, err := os.ReadFile(filepath.Join(m.Dir, f))
			if err != nil {
				t.Fatal(err)
			}
			section(m.Path+" "+m.Version+" ("+f+")", string(text))
			if m.Path == "golang.org/x/sys" && f == "LICENSE" {
				// Not every installation of Go has its license.
				section("The Go standard library and runtime", string(text))
			}
		}
	}
	section("Octicons, in github.com/egoist/mygo/ui/markdown (https://github.com/primer/octicons)", octicons)
	return b.Bytes()
}

func TestTheLicensesShip(t *testing.T) {
	own, err := os.ReadFile("../../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{"LICENSE.txt": own, "THIRD_PARTY_LICENSES.txt": notices(t)} {
		if *update {
			if err := os.WriteFile(resources+name, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if have, err := os.ReadFile(resources + name); err != nil || !bytes.Equal(have, want) {
			t.Errorf("resources/%s is not up to date (%v): run make licenses in desktop/", name, err)
		}
	}
}

// mygo build ignores a key that it does not know.
func TestTheConfigurationHasNoTypos(t *testing.T) {
	raw, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Name, Identifier, Version, Copyright, Main, Out string
		ResourcesExclude                                []string
		MacOS                                           struct {
			MinimumSystemVersion string
			InfoPlist            map[string]any
			Notarize             struct{ KeychainProfile string }
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&config); err != nil {
		t.Fatal(err)
	}
	// What is installed is found again by these.
	if config.Name != "Butter Desktop" || config.Identifier != "dev.orvice.butterDesktop" {
		t.Errorf("the app is %q, %q now", config.Name, config.Identifier)
	}
	notes, err := os.ReadFile("../../RELEASE_NOTES.md")
	if err != nil || !strings.Contains(string(notes), "Butter Desktop "+config.Version+"\n") {
		t.Errorf("RELEASE_NOTES.md is not of %s (%v)", config.Version, err)
	}
}
