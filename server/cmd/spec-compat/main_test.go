package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const released = `openapi: 3.1.0
info:
  title: t
  version: 1.2.0
  x-client-floors: { ios: "1.0.0", roku: "1.0.0" }
paths:
  /things:
    get:
      operationId: listThings
      parameters:
        - { name: q, in: query, schema: { type: string } }
        - { name: old, in: query, deprecated: true, schema: { type: string } }
        - { name: limit, in: query, schema: { type: integer } }
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Me" }
        "404": { description: missing }
    post:
      operationId: makeThing
      requestBody:
        content:
          application/json:
            schema: { $ref: "#/components/schemas/Me" }
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  note: { type: string }
                  made: { type: boolean }
  /gone:
    get:
      operationId: oldThing
      deprecated: true
      responses: { "200": { description: ok } }
components:
  schemas:
    A: { type: object, properties: { a: { type: string } } }
    B: { type: object, properties: { b: { type: string } } }
    Kind: { type: string, enum: [a, b] }
    Me:
      type: object
      required: [id]
      properties:
        id: { type: string }
        at: { type: string, format: date-time }
        kind: { type: string, enum: [a, b] }
        size: { type: string, enum: [s, m], deprecated: true }
        legacy: { type: string, deprecated: true }
        name: { type: string }
        owner: { $ref: "#/components/schemas/A" }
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
	repoFrom(t, released, current, tags...)
}

// repoFrom is repo with base as the released spec.
func repoFrom(t *testing.T, base, current string, tags ...string) {
	t.Helper()
	repoWith(t, base, current, "", shape, tags...)
}

// repoWith is repoFrom with the replica's shape released as baseShape, or
// not at all when it is "", and currentShape in the working tree.
func repoWith(t *testing.T, base, current, baseShape, currentShape string, tags ...string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...) //nolint:gosec // this test's own arguments
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(path, data string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write(specPath, base)
	if baseShape != "" {
		write(shapePath, baseShape)
	}
	git("add", "-A")
	git("-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "release")
	for _, tag := range tags {
		git("tag", tag)
	}
	write(specPath, current)
	write(shapePath, currentShape)
	t.Chdir(dir)
}

func TestRequiringAPropertyAnExistingSchemaHadFails(t *testing.T) {
	repo(t, next(t,
		"required: [id]", "required: [id, name]",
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
		"id: { type: string }", "id: { type: string }\n        nick: { type: string }",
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

// raise lifts ios's floor, which a removal of something deprecated needs.
var raise = []string{`ios: "1.0.0"`, `ios: "1.1.0"`}

func TestBreakingChangesFail(t *testing.T) {
	for _, c := range []struct {
		name    string
		replace []string
		want    string
	}{
		{"removed operation", []string{"    post:\n      operationId: makeThing", "    patch:\n      operationId: makeThing"},
			"makeThing: operation removed; keep it and mark it deprecated: true"},
		{"removed path", append([]string{"  /things:", "  /stuff:"}, raise...), "listThings: operation removed"},
		{"removed deprecated operation, floor kept", []string{"  /gone:", "  /went:"},
			"oldThing: operation removed while a client floor stays; raise a floor"},
		{"removed property", append([]string{"        name: { type: string }\n", ""}, raise...), "Me.name: property removed"},
		{"removed deprecated property, floor kept", []string{"        legacy: { type: string, deprecated: true }\n", ""},
			"Me.legacy: property removed while a client floor stays"},
		{"removed nested property", []string{"            dark: { type: boolean }", "            light: { type: boolean }"},
			"Me.prefs.dark: property removed"},
		{"a floor only added", []string{"  /gone:", "  /went:", `roku: "1.0.0"`, `roku: "1.0.0", vega: "2.0.0"`},
			"oldThing: operation removed while a client floor stays"},
		{"changed type", append([]string{"id: { type: string }", "id: { type: integer }"}, raise...),
			"Me.id: type changed from string to integer; add a new field and deprecate this one"},
		{"changed format", []string{"format: date-time", "format: date"}, "Me.at: type changed from string (date-time) to string (date)"},
		{"changed item type", []string{"              title: { type: string }", "              title: { type: number }"},
			"Me.rows[].title: type changed"},
		{"changed $ref", []string{`owner: { $ref: "#/components/schemas/A" }`, `owner: { $ref: "#/components/schemas/B" }`},
			"Me.owner: changed from #/components/schemas/A to #/components/schemas/B"},
		{"changed parameter type", []string{"name: limit, in: query, schema: { type: integer }", "name: limit, in: query, schema: { type: string }"},
			"listThings query limit: type changed from integer to string"},
		{"removed enum value", []string{"kind: { type: string, enum: [a, b] }", "kind: { type: string, enum: [a, c] }"},
			"Me.kind = b: enum value removed"},
		{"removed enum value of a component", []string{"Kind: { type: string, enum: [a, b] }", "Kind: { type: string, enum: [b] }"},
			"Kind = a: enum value removed"},
		{"removed enum value of a deprecated property, floor kept", []string{"enum: [s, m], deprecated: true", "enum: [s], deprecated: true"},
			"Me.size = m: enum value removed while a client floor stays"},
		{"new required parameter", []string{"      parameters:\n", "      parameters:\n        - { name: must, in: query, required: true, schema: { type: string } }\n"},
			"listThings query must: new required parameter; make it optional with a default"},
		{"parameter became required", []string{"name: q, in: query,", "name: q, in: query, required: true,"},
			"listThings query q: parameter became required"},
		{"removed parameter", append([]string{"name: q, in: query", "name: query, in: query"}, raise...),
			"listThings query q: parameter removed; keep it and mark it deprecated: true"},
		{"removed deprecated parameter, floor kept", []string{"name: old, in: query", "name: older, in: query"},
			"listThings query old: parameter removed while a client floor stays"},
		{"request body became required", []string{"      requestBody:\n", "      requestBody:\n        required: true\n"},
			"makeThing request body: became required; make it optional"},
		{"changed response $ref", []string{`application/json:
              schema: { $ref: "#/components/schemas/Me" }
        "404"`, `application/json:
              schema: { $ref: "#/components/schemas/A" }
        "404"`},
			"listThings 200 response: changed from #/components/schemas/Me to #/components/schemas/A"},
		{"removed inline response property", []string{"                  note: { type: string }\n", ""},
			"makeThing 200 response.note: property removed"},
		{"changed inline response property type", []string{"made: { type: boolean }", "made: { type: string }"},
			"makeThing 200 response.made: type changed from boolean to string"},
		{"removed response content", []string{`application/json:
              schema: { $ref: "#/components/schemas/Me" }
        "404"`, `text/plain:
              schema: { type: string }
        "404"`},
			"listThings 200 response application/json: response content removed"},
		{"removed success response", []string{`"200":
          description: ok
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Me" }
        "404"`, `"204":
          description: ok
        "404"`},
			"listThings 200 response: response removed"},
		{"type change despite deprecation and a raised floor", append([]string{"legacy: { type: string,", "legacy: { type: integer,"}, raise...),
			"Me.legacy: type changed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo(t, next(t, c.replace...), "v1.2.0")
			err := run("")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one containing %q", err, c.want)
			}
		})
	}
}

func TestCompatibleChangesPass(t *testing.T) {
	for _, c := range []struct {
		name    string
		replace []string
	}{
		{"added path and operation", []string{"  /gone:", "  /new:\n    get:\n      operationId: fresh\n      responses: { \"200\": { description: ok } }\n  /gone:",
			"    post:\n      operationId: makeThing", "    delete:\n      operationId: dropThing\n      responses: { \"204\": { description: ok } }\n    post:\n      operationId: makeThing"}},
		{"added optional parameter", []string{"      parameters:\n", "      parameters:\n        - { name: sort, in: query, schema: { type: string } }\n"}},
		{"added enum value", []string{"kind: { type: string, enum: [a, b] }", "kind: { type: string, enum: [a, b, c] }"}},
		{"removed deprecated operation, floor raised", append([]string{"  /gone:", "  /went:"}, raise...)},
		{"removed deprecated property, floor raised", append([]string{"        legacy: { type: string, deprecated: true }\n", ""}, raise...)},
		{"removed deprecated parameter, floor raised", append([]string{"name: old, in: query", "name: older, in: query"}, raise...)},
		{"removed enum value of a deprecated property, floor raised", append([]string{"enum: [s, m], deprecated: true", "enum: [s], deprecated: true"}, raise...)},
		{"added response property, code and content type", []string{"                  made: { type: boolean }", "                  made: { type: boolean }\n                  extra: { type: string }",
			`"404": { description: missing }`, `"409": { description: clash }`}},
		{"removed error response", []string{"        \"404\": { description: missing }\n", ""}},
		{"inline schema moved into a component", []string{"kind: { type: string, enum: [a, b] }", `kind: { $ref: "#/components/schemas/Kind" }`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo(t, next(t, c.replace...), "v1.2.0")
			if err := run(""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestARemovalPassesWhenTheReleaseHadNoFloors(t *testing.T) {
	old := strings.Replace(released, `  x-client-floors: { ios: "1.0.0", roku: "1.0.0" }`+"\n", "", 1)
	repoFrom(t, old, next(t, "  /gone:", "  /went:"), "v1.2.0")
	if err := run(""); err != nil {
		t.Fatal(err)
	}
	repoFrom(t, old, next(t, "  /things:", "  /stuff:"), "v1.2.0")
	if err := run(""); err == nil || !strings.Contains(err.Error(), "listThings: operation removed") {
		t.Fatalf("an undeprecated removal: err = %v", err)
	}
}

const shape = `# generated
table	item	id	BLOB	1
table	item	title	TEXT	0
table	shown_credit	credit_id	BLOB	1
table	shown_credit	note	TEXT	0
table	tag	item_id	BLOB	1
table	tag	name	TEXT	2
view	item_shown	item_id		0
view	item_shown	title		0
`

// retired is shape with shown_credit, which the replica lists as
// deprecated, a view.
var retired = strings.NewReplacer("table\tshown_credit\tcredit_id\tBLOB\t1", "view\tshown_credit\tcredit_id\tBLOB\t0",
	"table\tshown_credit\tnote", "view\tshown_credit\tnote").Replace(shape)

func TestReplicaShapeBreaksFail(t *testing.T) {
	for _, c := range []struct {
		name, from, to, want string
	}{
		{"column removed", "table\titem\ttitle\tTEXT\t0\n", "", "replica table column item.title: removed; keep it"},
		{"table removed", "table\ttag\titem_id\tBLOB\t1\ntable\ttag\tname\tTEXT\t2\n", "", "replica table column tag.name: removed"},
		{"view column removed", "view\titem_shown\ttitle\t\t0\n", "", "replica view column item_shown.title: removed"},
		{"type changed", "item\ttitle\tTEXT", "item\ttitle\tINTEGER", `item.title: type changed from "TEXT" to "INTEGER"`},
		{"key changed", "tag\tname\tTEXT\t2", "tag\tname\tTEXT\t0", "tag.name: primary-key position changed from 2 to 0"},
		{"view became a table", "view\titem_shown\ttitle", "table\titem_shown\ttitle", "item_shown.title: changed from a view to a table"},
		{"table not deprecated became a view", "table\ttag\titem_id\tBLOB\t1\ntable\ttag\tname\tTEXT\t2", "view\ttag\titem_id\tBLOB\t0\nview\ttag\tname\tTEXT\t0",
			"tag.item_id: changed from a table to a view"},
		{"deprecated table gone", "table\tshown_credit\tcredit_id\tBLOB\t1\ntable\tshown_credit\tnote\tTEXT\t0\n", "",
			"replica table column shown_credit.credit_id: removed"},
		{"deprecated table kept, key changed", "shown_credit\tcredit_id\tBLOB\t1", "shown_credit\tcredit_id\tBLOB\t0",
			"shown_credit.credit_id: primary-key position changed from 1 to 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(shape, c.from) {
				t.Fatalf("shape has no %q", c.from)
			}
			repoWith(t, released, next(t), shape, strings.Replace(shape, c.from, c.to, 1), "v1.2.0")
			err := run("")
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "raise a floor") {
				t.Fatalf("err = %v, want one containing %q and how to fix it", err, c.want)
			}
		})
	}
}

// A deprecated table's view must still answer every column it had, of its
// type.
func TestADeprecatedTablesViewKeepsItsColumns(t *testing.T) {
	for _, c := range []struct{ name, from, to, want string }{
		{"column left out", "view\tshown_credit\tnote\tTEXT\t0\n", "", "replica table column shown_credit.note: removed"},
		{"type changed", "shown_credit\tcredit_id\tBLOB", "shown_credit\tcredit_id\t", `shown_credit.credit_id: type changed from "BLOB" to ""`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(retired, c.from) {
				t.Fatalf("shape has no %q", c.from)
			}
			repoWith(t, released, next(t), shape, strings.Replace(retired, c.from, c.to, 1), "v1.2.0")
			if err := run(""); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "to a view") {
				t.Fatalf("err = %v, want one containing %q alone", err, c.want)
			}
		})
	}
}

func TestReplicaShapeChangesPass(t *testing.T) {
	for _, c := range []struct {
		name, base, current string
		raise               bool
	}{
		{"column added", shape, shape + "table\titem\tyear\tINTEGER\t0\n", false},
		{"table added", shape, shape + "table\tgenre\tid\tBLOB\t1\n", false},
		{"deprecated table became a view", shape, retired, false},
		{"deprecated view kept", retired, retired, false},
		{"column removed with a raised floor", shape, strings.Replace(shape, "table\titem\ttitle\tTEXT\t0\n", "", 1), true},
		{"release without a shape file", "", strings.Replace(shape, "table\titem\ttitle\tTEXT\t0\n", "", 1), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var replace []string
			if c.raise {
				replace = raise
			}
			repoWith(t, released, next(t, replace...), c.base, c.current, "v1.2.0")
			if err := run(""); err != nil {
				t.Fatal(err)
			}
		})
	}
}
