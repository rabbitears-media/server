package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoModulesListsOnlyWhatTheBinaryCompilesIn(t *testing.T) {
	got, err := goModules("testdata/app", ".")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(got))
	for i, p := range got {
		names[i] = p.Name + "@" + p.Version + " " + p.License
	}
	// example.com/unused is required but never imported; the main module is not a dependency.
	want := []string{"example.com/bsd@v1.2.0 BSD-3-Clause", "example.com/mit@v0.4.1 MIT", "Go@" + goVersion(t) + " BSD-3-Clause"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("modules %v, want %v", names, want)
	}
	if !strings.Contains(got[2].Text, "Redistribution and use") {
		t.Errorf("Go's text is not its LICENSE: %q", got[2].Text)
	}
	if !strings.Contains(got[0].Text, "Redistribution and use") || !strings.HasSuffix(got[0].Text, "NOTICE text\n") {
		t.Errorf("bsd's text is its LICENSE then its NOTICE: %q", got[0].Text)
	}
}

func TestGoModulesFailsOnALicenseItCannotName(t *testing.T) {
	_, err := goModules("testdata/appunknown", ".")
	if err == nil || !strings.Contains(err.Error(), "example.com/unknown") {
		t.Fatalf("err = %v, want one naming example.com/unknown", err)
	}
}

func TestMergeKeepsWhatIsThereOnceAndSortedByName(t *testing.T) {
	file := filepath.Join(t.TempDir(), "open-source.json")
	if err := os.WriteFile(file, []byte(`[{"name":"react","version":"19.0.0","license":"MIT","text":"r"},{"name":"Lucide","version":"1.0.0","license":"ISC","text":"l"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	extra := []entry{
		{Name: "golang.org/x/sync", Version: "v0.25.0", License: "BSD-3-Clause", Text: "s"},
		{Name: "Go", Version: "go1.27", License: "BSD-3-Clause", Text: "g"},
	}
	for range 2 {
		if err := merge(file, extra); err != nil {
			t.Fatal(err)
		}
	}
	var got []entry
	b, _ := os.ReadFile(file) //nolint:gosec // test temp path
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range got {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "Go,golang.org/x/sync,Lucide,react" {
		t.Errorf("names %v", names)
	}
}

func TestMergeFailsWithoutTheFile(t *testing.T) {
	if err := merge(filepath.Join(t.TempDir(), "gone.json"), nil); err == nil {
		t.Fatal("merged into a file that is not there")
	}
}

func goVersion(t *testing.T) string {
	t.Helper()
	v, err := goEnv("GOVERSION")
	if err != nil {
		t.Fatal(err)
	}
	return v
}
