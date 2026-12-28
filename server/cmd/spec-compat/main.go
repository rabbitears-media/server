// Command spec-compat fails when a schema the previous release's spec defines
// requires a property it did not require then. A client generated from the
// newer spec would refuse the older server's responses, which omit it.
//
// It reads api/openapi.yaml and, through git, the same file at the latest
// v<version> tag below its info.version, or at -base.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

const specPath = "api/openapi.yaml"

func main() {
	base := flag.String("base", "", "the release tag to compare with (default: the latest v* tag below the spec's version)")
	flag.Parse()
	if err := run(*base); err != nil {
		fmt.Fprintln(os.Stderr, "spec-compat:", err)
		os.Exit(1)
	}
}

func run(base string) error {
	current, err := os.ReadFile(specPath)
	if err != nil {
		return err
	}
	if base == "" {
		version, err := specVersion(current)
		if err != nil {
			return err
		}
		out, err := exec.Command("git", "tag", "--list", "v*").Output()
		if err != nil {
			return fmt.Errorf("listing tags: %w", err)
		}
		if base = previousTag(strings.Fields(string(out)), version); base == "" {
			return fmt.Errorf("no v* tag below %s to compare with; fetch the release tags (git fetch --tags)", version)
		}
	}
	previous, err := exec.Command("git", "show", base+":./"+specPath).Output() //nolint:gosec // a tag git listed, or -base
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return fmt.Errorf("reading %s at %s: %w", specPath, base, err)
	}
	added, err := addedRequired(previous, current)
	if err != nil {
		return err
	}
	if len(added) > 0 {
		return fmt.Errorf("required since %s, which older servers may omit; make them optional and default them in clients:\n  %s",
			base, strings.Join(added, "\n  "))
	}
	return nil
}

func load(data []byte) (*openapi3.T, error) {
	return openapi3.NewLoader().LoadFromData(data)
}

func specVersion(data []byte) (string, error) {
	doc, err := load(data)
	if err != nil {
		return "", err
	}
	return doc.Info.Version, nil
}

// previousTag is the highest v<major>.<minor>.<patch> tag below version, or "".
func previousTag(tags []string, version string) string {
	below, ok := parseVersion(version)
	if !ok {
		return ""
	}
	var best string
	var bestV [3]int
	for _, tag := range tags {
		v, ok := parseVersion(strings.TrimPrefix(tag, "v"))
		if !ok || !strings.HasPrefix(tag, "v") || slices.Compare(v[:], below[:]) >= 0 {
			continue
		}
		if best == "" || slices.Compare(v[:], bestV[:]) > 0 {
			best, bestV = tag, v
		}
	}
	return best
}

func parseVersion(s string) ([3]int, bool) {
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || strconv.Itoa(n) != p {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// addedRequired names, as Schema.property, each property a schema of previous
// requires in current but did not in previous. Inline object schemas nested
// in properties and items count as part of their schema; a $ref is checked
// as its own component.
func addedRequired(previous, current []byte) ([]string, error) {
	prev, err := load(previous)
	if err != nil {
		return nil, fmt.Errorf("previous spec: %w", err)
	}
	cur, err := load(current)
	if err != nil {
		return nil, fmt.Errorf("current spec: %w", err)
	}
	var added []string
	for name, was := range prev.Components.Schemas {
		if is, ok := cur.Components.Schemas[name]; ok {
			added = compare(name, was.Value, is.Value, added)
		}
	}
	slices.Sort(added)
	return added, nil
}

func compare(path string, was, is *openapi3.Schema, added []string) []string {
	if was == nil || is == nil {
		return added
	}
	for _, p := range is.Required {
		if !slices.Contains(was.Required, p) {
			added = append(added, path+"."+p)
		}
	}
	for name, w := range was.Properties {
		if i, ok := is.Properties[name]; ok && w.Ref == "" && i.Ref == "" {
			added = compare(path+"."+name, w.Value, i.Value, added)
		}
	}
	if was.Items != nil && is.Items != nil && was.Items.Ref == "" && is.Items.Ref == "" {
		added = compare(path+"[]", was.Items.Value, is.Items.Value, added)
	}
	return added
}
