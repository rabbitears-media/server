// Command go-open-source adds the Go modules compiled into the server, and Go itself, to the
// web build's open-source.json, which the admin's Credits lists. It reads module sources from the
// module cache, so it needs no network once the modules are downloaded.
package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/licensecheck"
)

// entry is one element of open-source.json, shaped as web-ui's OpenSourcePackage.
type entry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	Text    string `json:"text"`
}

// The release archives build for these systems without cgo; the packages compiled in differ by
// system, so the list is their union.
var systems = []string{"linux", "darwin"}

// goLicense is the Go distribution's license, which a toolchain does not always carry.
//
//go:embed go-license.txt
var goLicense string

// licenseFiles are a module's license files, the first present being its license.
var licenseFiles = []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "COPYING", "UNLICENSE"}

func main() {
	file := flag.String("merge", "", "the open-source.json to add the modules to, in place")
	flag.Parse()
	if *file == "" || flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: go-open-source -merge open-source.json ./path/to/main")
		os.Exit(2)
	}
	if err := run(*file, flag.Arg(0)); err != nil {
		fmt.Fprintln(os.Stderr, "go-open-source:", err)
		os.Exit(1)
	}
}

func run(file, pkg string) error {
	found, err := goModules(".", pkg)
	if err != nil {
		return err
	}
	return merge(file, found)
}

// goModules lists the modules whose packages main (a package of the module in dir) compiles in,
// and Go, each with its license, ordered by name.
func goModules(dir, main string) ([]entry, error) {
	dirs := map[[2]string]string{}
	for _, goos := range systems {
		out, err := goTool(dir, []string{"GOOS=" + goos, "CGO_ENABLED=0"}, "list", "-deps", "-json=Module", main)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for dec.More() {
			var p struct {
				Module *struct {
					Path, Version, Dir string
					Main               bool
				}
			}
			if err := dec.Decode(&p); err != nil {
				return nil, err
			}
			if m := p.Module; m != nil && !m.Main {
				dirs[[2]string{m.Path, m.Version}] = m.Dir
			}
		}
	}
	version, err := goEnv("GOVERSION")
	if err != nil {
		return nil, err
	}

	var found []entry
	add := func(name, version, text string) error {
		id, err := licenseID(text)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		found = append(found, entry{name, version, id, text})
		return nil
	}
	if err := add("Go", version, goLicense); err != nil {
		return nil, err
	}
	for k, d := range dirs {
		text, err := licenseText(d)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k[0], err)
		}
		if err := add(k[0], k[1], text); err != nil {
			return nil, err
		}
	}
	sortEntries(found)
	return found, nil
}

// licenseText is dir's license file, then its NOTICE when it has one, which Apache-2.0 asks
// to be kept with it.
func licenseText(dir string) (string, error) {
	for _, name := range licenseFiles {
		b, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // a module cache path go list named
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		text := string(b)
		if n, err := os.ReadFile(filepath.Join(dir, "NOTICE")); err == nil { //nolint:gosec // a module cache path go list named
			text += "\n\n" + string(n)
		}
		return text, nil
	}
	return "", fmt.Errorf("no license file (one of %s)", strings.Join(licenseFiles, ", "))
}

// licenseID names the SPDX licenses text holds, joined with AND when it holds several.
func licenseID(text string) (string, error) {
	var ids []string
	for _, m := range licensecheck.Scan([]byte(text)).Match {
		if !slices.Contains(ids, m.ID) {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return "", errors.New("the license is not one licensecheck recognizes")
	}
	return strings.Join(ids, " AND "), nil
}

// merge adds extra to the entries in file, replacing any of the same name and version, and
// leaves them ordered by name, so running it again changes nothing.
func merge(file string, extra []entry) error {
	b, err := os.ReadFile(file) //nolint:gosec // the build's own output path
	if err != nil {
		return err
	}
	var all []entry
	if err := json.Unmarshal(b, &all); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	all = slices.DeleteFunc(all, func(e entry) bool {
		return slices.ContainsFunc(extra, func(x entry) bool { return x.Name == e.Name && x.Version == e.Version })
	})
	all = append(all, extra...)
	sortEntries(all)
	b, err = json.Marshal(all)
	if err != nil {
		return err
	}
	return os.WriteFile(file, b, 0o644) //nolint:gosec // served to browsers as a static file
}

func sortEntries(es []entry) {
	slices.SortFunc(es, func(a, b entry) int {
		return cmp.Or(cmpFold(a.Name, b.Name), cmpFold(a.Version, b.Version))
	})
}

func cmpFold(a, b string) int {
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

func goEnv(key string) (string, error) {
	out, err := goTool(".", nil, "env", key)
	return strings.TrimSpace(string(out)), err
}

func goTool(dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...) //nolint:gosec // fixed go subcommands from this program
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
