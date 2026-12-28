package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const released = `openapi: 3.1.0
info: { title: t, version: 1.2.0 }
paths: {}
components:
  schemas:
    Me:
      type: object
      required: [id]
      properties:
        id: { type: string }
        prefs:
          type: object
          properties:
            dark: { type: boolean }
        rows:
          type: array
          items:
            type: object
            properties:
              title: { type: string }
`

// next bumps the version and applies replace's old/new pairs to released.
func next(t *testing.T, replace ...string) string {
	t.Helper()
	spec := strings.Replace(released, "version: 1.2.0", "version: 1.3.0", 1)
	for ; len(replace) >= 2; replace = replace[2:] {
		if !strings.Contains(spec, replace[0]) {
			t.Fatalf("spec has no %q", replace[0])
		}
		spec = strings.Replace(spec, replace[0], replace[1], 1)
	}
	return spec
}

// repo makes a git repository whose api/openapi.yaml is released at each of
// tags, then current in the working tree, and moves into it.
func repo(t *testing.T, current string, tags ...string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...) //nolint:gosec // this test's own arguments
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(spec string) {
		if err := os.MkdirAll(filepath.Join(dir, "api"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, specPath), []byte(spec), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write(released)
	git("add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "release")
	for _, tag := range tags {
		git("tag", tag)
	}
	write(current)
	t.Chdir(dir)
}

func TestRequiringAPropertyAnExistingSchemaHadFails(t *testing.T) {
	repo(t, next(t,
		"required: [id]", "required: [id, name]",
		"id: { type: string }", "id: { type: string }\n        name: { type: string }",
		"          properties:\n            dark", "          required: [dark]\n          properties:\n            dark",
		"            properties:\n              title", "            required: [title]\n            properties:\n              title",
	), "v1.2.0")
	err := run("")
	if err == nil {
		t.Fatal("passed")
	}
	for _, want := range []string{"v1.2.0", "Me.name", "Me.prefs.dark", "Me.rows[].title"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %s: %v", want, err)
		}
	}
}

func TestOptionalAdditionsAndNewSchemasPass(t *testing.T) {
	repo(t, next(t,
		"id: { type: string }", "id: { type: string }\n        name: { type: string }",
		"required: [id]", "required: []",
		"    Me:", "    Fresh:\n      type: object\n      required: [a]\n      properties:\n        a: { type: string }\n    Me:",
	), "v1.2.0")
	if err := run(""); err != nil {
		t.Fatal(err)
	}
}

func TestItComparesWithTheLatestReleaseBelowTheSpecsVersion(t *testing.T) {
	// v1.3.0 is the working version's own tag and v1.10.0 a later one; both
	// would hide the added requirement.
	repo(t, next(t, "required: [id]", "required: [id, rows]"), "v1.1.9", "v1.2.0", "v1.3.0", "v1.10.0")
	if err := run(""); err == nil || !strings.Contains(err.Error(), "since v1.2.0") {
		t.Fatalf("err = %v, want one comparing with v1.2.0", err)
	}
}

func TestItFailsWithoutAReleaseToCompareWith(t *testing.T) {
	repo(t, next(t), "v1.3.0", "not-a-release")
	if err := run(""); err == nil || !strings.Contains(err.Error(), "no v* tag below 1.3.0") {
		t.Fatalf("err = %v", err)
	}
	if err := run("v9.9.9"); err == nil || !strings.Contains(err.Error(), "at v9.9.9") {
		t.Fatalf("a missing -base: err = %v", err)
	}
}

func TestPreviousTag(t *testing.T) {
	tags := []string{"v0.9.0", "v0.10.0", "v0.10.1-rc1", "0.10.2", "v0.11.0", "v0.10.01"}
	if got := previousTag(tags, "0.11.0"); got != "v0.10.0" {
		t.Errorf("got %q", got)
	}
	if got := previousTag(tags, "0.9.0"); got != "" {
		t.Errorf("got %q", got)
	}
}
