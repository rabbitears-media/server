// Command spec-compat fails when api/openapi.yaml breaks a client built for
// the previous release's spec: a schema requires more, an operation needs a
// new parameter or body, something existing changes type, or something is
// removed. A removal passes only when the removed thing was deprecated and a
// client floor (info.x-client-floors) rises in the same change, so no client
// still served reads or calls it.
//
// It also fails when the replica loses or changes a table, view or column
// the release shipped, unless a client floor rises in the same change. A
// table may become a deprecated view with the same columns.
//
// It reads api/openapi.yaml and internal/replica/shape.txt and, through git,
// the same files at the latest v<version> tag below the spec's info.version,
// or at -base. A release without a shape file has no replica shape to keep.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/rabbitears-media/server/server/internal/replica"
)

const specPath = "api/openapi.yaml"

// floorsExt is the info extension holding each client's floor.
const floorsExt = "x-client-floors"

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
	previous, err := show(base, specPath)
	if err != nil {
		return err
	}
	shape, err := os.ReadFile(shapePath)
	if err != nil {
		return err
	}
	var previousShape []byte
	if exec.Command("git", "cat-file", "-e", base+":./"+shapePath).Run() == nil { //nolint:gosec // a tag git listed, or -base
		if previousShape, err = show(base, shapePath); err != nil {
			return err
		}
	}
	broken, err := breaks(previous, current, previousShape, shape)
	if err != nil {
		return err
	}
	if len(broken) > 0 {
		return fmt.Errorf("incompatible with clients built for %s; since %s:\n  %s", base, base, strings.Join(broken, "\n  "))
	}
	return nil
}

func show(base, path string) ([]byte, error) {
	out, err := exec.Command("git", "show", base+":./"+path).Output() //nolint:gosec // a tag git listed, or -base
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("reading %s at %s: %w", path, base, err)
	}
	return out, nil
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

// breaks describes each way current breaks a client built for previous.
// Inline schemas nested in properties and items count as part of their
// schema; a $ref is checked as its own component. previousShape is nil when
// the release had no replica shape file.
func breaks(previous, current, previousShape, currentShape []byte) ([]string, error) {
	prev, err := load(previous)
	if err != nil {
		return nil, fmt.Errorf("previous spec: %w", err)
	}
	cur, err := load(current)
	if err != nil {
		return nil, fmt.Errorf("current spec: %w", err)
	}
	raised, err := floorRaised(prev, cur)
	if err != nil {
		return nil, err
	}
	shapeOut, err := shapeBreaks(previousShape, currentShape, raised, replica.Deprecated())
	if err != nil {
		return nil, err
	}
	c := &checker{raised: raised, out: shapeOut}
	for name, was := range prev.Components.Schemas {
		if is, ok := cur.Components.Schemas[name]; ok {
			c.schema(name, was.Value, is.Value)
		}
	}
	for path, item := range prev.Paths.Map() {
		for method, op := range item.Operations() {
			c.operation(method, path, item, op, cur.Paths.Value(path))
		}
	}
	slices.Sort(c.out)
	return c.out, nil
}

// floorRaised reports whether some client's floor is higher in cur than in
// prev, or prev has no floors.
func floorRaised(prev, cur *openapi3.T) (bool, error) {
	was, err := floors(prev)
	if err != nil || was == nil {
		return was == nil, err
	}
	is, err := floors(cur)
	if err != nil {
		return false, err
	}
	for name, v := range is {
		if w, ok := was[name]; ok && slices.Compare(v[:], w[:]) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func floors(doc *openapi3.T) (map[string][3]int, error) {
	raw, ok := doc.Info.Extensions[floorsExt]
	if !ok {
		return nil, nil
	}
	table, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not a map", floorsExt)
	}
	out := make(map[string][3]int, len(table))
	for name, v := range table {
		s, _ := v.(string)
		parsed, ok := parseVersion(s)
		if !ok {
			return nil, fmt.Errorf("%s.%s: %v is not a version", floorsExt, name, v)
		}
		out[name] = parsed
	}
	return out, nil
}

type checker struct {
	raised bool
	out    []string
}

func (c *checker) fail(what, problem, instead string) {
	c.out = append(c.out, what+": "+problem+"; "+instead)
}

// removed fails a removal unless the thing was deprecated and a floor rose.
func (c *checker) removed(what, kind string, deprecated bool) {
	switch {
	case deprecated && c.raised:
	case deprecated:
		c.fail(what, kind+" removed while a client floor stays", "raise a floor in info."+floorsExt+" in the same change")
	default:
		c.fail(what, kind+" removed", "keep it and mark it deprecated: true; remove it only in a change that raises a client floor")
	}
}

// schema compares an inline schema or component; a $ref beneath is compared
// as its own component.
func (c *checker) schema(path string, was, is *openapi3.Schema) {
	if was == nil || is == nil {
		return
	}
	if !slices.Equal(was.Type.Slice(), is.Type.Slice()) || was.Format != is.Format {
		c.fail(path, fmt.Sprintf("type changed from %s to %s", typeName(was), typeName(is)),
			"add a new field and deprecate this one")
	}
	if len(is.Enum) > 0 {
		for _, v := range was.Enum {
			if !slices.ContainsFunc(is.Enum, func(x any) bool { return reflect.DeepEqual(x, v) }) {
				c.removed(fmt.Sprintf("%s = %v", path, v), "enum value", was.Deprecated)
			}
		}
	}
	for _, p := range is.Required {
		if !slices.Contains(was.Required, p) {
			c.fail(path+"."+p, "newly required, which older servers and clients may omit", "make it optional and default it")
		}
	}
	for name, w := range was.Properties {
		i, ok := is.Properties[name]
		if !ok {
			c.removed(path+"."+name, "property", w.Value != nil && w.Value.Deprecated)
			continue
		}
		c.ref(path+"."+name, w, i)
	}
	if was.Items != nil && is.Items != nil {
		c.ref(path+"[]", was.Items, is.Items)
	}
}

func (c *checker) ref(path string, was, is *openapi3.SchemaRef) {
	switch {
	case was.Ref != "" && is.Ref != "" && was.Ref != is.Ref:
		c.fail(path, "changed from "+was.Ref+" to "+is.Ref, "add a new field and deprecate this one")
	case was.Ref == "" || is.Ref == "":
		// Moving an inline schema into a component, or back, changes
		// nothing a client sees unless the schema itself changes.
		c.schema(path, was.Value, is.Value)
	}
}

func typeName(s *openapi3.Schema) string {
	name := strings.Join(s.Type.Slice(), "|")
	if name == "" {
		name = "untyped"
	}
	if s.Format != "" {
		name += " (" + s.Format + ")"
	}
	return name
}

func (c *checker) operation(method, path string, item *openapi3.PathItem, was *openapi3.Operation, isItem *openapi3.PathItem) {
	what := method + " " + path
	if was.OperationID != "" {
		what = was.OperationID
	}
	var is *openapi3.Operation
	if isItem != nil {
		is = isItem.GetOperation(method)
	}
	if is == nil {
		c.removed(what, "operation", was.Deprecated)
		return
	}
	wasParams, isParams := params(item, was), params(isItem, is)
	for key, w := range wasParams {
		i, ok := isParams[key]
		if !ok {
			c.removed(what+" "+key, "parameter", w.Deprecated)
			continue
		}
		if i.Required && !w.Required {
			c.fail(what+" "+key, "parameter became required", "make it optional with a default")
		}
		if w.Schema != nil && i.Schema != nil {
			c.ref(what+" "+key, w.Schema, i.Schema)
		}
	}
	for key, i := range isParams {
		if _, ok := wasParams[key]; !ok && i.Required {
			c.fail(what+" "+key, "new required parameter", "make it optional with a default")
		}
	}
	wasBody, isBody := body(was), body(is)
	if isBody != nil && isBody.Required && (wasBody == nil || !wasBody.Required) {
		c.fail(what+" request body", "became required", "make it optional")
	}
	if w, i := jsonSchema(wasBody), jsonSchema(isBody); w != nil && i != nil {
		c.ref(what+" request body", w, i)
	}
	c.responses(what, was, is)
}

// responses compares each response, by code and content type, that was had:
// a client that reads it must still find it, shaped as before. A removed
// error response is not a break.
func (c *checker) responses(what string, was, is *openapi3.Operation) {
	for code, w := range was.Responses.Map() {
		where := what + " " + code + " response"
		i := is.Responses.Value(code)
		if i == nil || i.Value == nil {
			// A failure the server no longer answers with is not read as one.
			if strings.HasPrefix(code, "2") {
				c.removed(where, "response", false)
			}
			continue
		}
		if w.Value == nil {
			continue
		}
		for typ, wm := range w.Value.Content {
			im := i.Value.Content[typ]
			switch {
			case im == nil:
				c.removed(where+" "+typ, "response content", false)
			case wm.Schema != nil && im.Schema != nil:
				c.ref(where, wm.Schema, im.Schema)
			}
		}
	}
}

// params are an operation's parameters, its path's included, by "in name".
func params(item *openapi3.PathItem, op *openapi3.Operation) map[string]*openapi3.Parameter {
	out := map[string]*openapi3.Parameter{}
	for _, list := range []openapi3.Parameters{item.Parameters, op.Parameters} {
		for _, p := range list {
			if p.Value != nil {
				out[p.Value.In+" "+p.Value.Name] = p.Value
			}
		}
	}
	return out
}

func body(op *openapi3.Operation) *openapi3.RequestBody {
	if op.RequestBody == nil {
		return nil
	}
	return op.RequestBody.Value
}

func jsonSchema(b *openapi3.RequestBody) *openapi3.SchemaRef {
	if b == nil {
		return nil
	}
	if m := b.Content.Get("application/json"); m != nil {
		return m.Schema
	}
	return nil
}
