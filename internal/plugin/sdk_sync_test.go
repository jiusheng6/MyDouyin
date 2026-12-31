package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var updateSDK = flag.Bool("update-sdk", false, "rewrite the generated files of sdk/")

func TestPluginSDKArtifactsInSync(t *testing.T) {
	artifacts, err := sdkArtifacts()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "sdk")
	if *updateSDK {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, data := range artifacts {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, want := range artifacts {
		got, err := os.ReadFile(filepath.Join(dir, name))
		// A Windows checkout may have turned the line ends.
		if err != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			t.Errorf("sdk/%s is not what the plugin interface generates (%v); run:\n\t%s", name, err, sdkUpdateCommand)
		}
	}

	schema := manifestSchema(t)
	entries, err := fs.ReadDir(builtinFS, "builtin")
	if err != nil || len(entries) < 14 {
		t.Fatalf("builtin plugins = %d, %v", len(entries), err)
	}
	for _, de := range entries {
		raw, err := fs.ReadFile(builtinFS, "builtin/"+de.Name()+"/manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := schema.check(raw); err != nil {
			t.Errorf("%s: %v", de.Name(), err)
		}
	}
	for _, bad := range []string{
		`{"id":"a","name":"A"}`,
		`{"id":"a/b","name":"A","label":"A"}`,
		`{"id":"a","name":"A","label":"A","card_aspect":"1:1"}`,
		`{"id":"a","name":"A","label":"A","network":{"allowed_hosts":[]}}`,
		`{"id":"a","name":"A","label":"A","capabilities":["fly"]}`,
		`{"id":"a","name":"A","label":"A","apiVersion":99}`,
	} {
		if schema.check([]byte(bad)) == nil {
			t.Errorf("the schema takes %s", bad)
		}
	}
}

// jsonSchema checks a document against the keywords sdkManifestSchema writes.
type jsonSchema struct{ root map[string]any }

func manifestSchema(t *testing.T) jsonSchema {
	t.Helper()
	raw, err := sdkManifestSchema()
	if err != nil {
		t.Fatal(err)
	}
	var s jsonSchema
	if err := json.Unmarshal(raw, &s.root); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s jsonSchema) check(raw []byte) error {
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	return s.node("manifest", s.root, doc)
}

func (s jsonSchema) node(at string, schema map[string]any, v any) error {
	if ref, ok := schema["$ref"].(string); ok {
		def, ok := s.root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: %s leads nowhere", at, ref)
		}
		return s.node(at, def, v)
	}
	if enum, ok := schema["enum"].([]any); ok && !slices.Contains(enum, v) {
		return fmt.Errorf("%s: %v is not one of %v", at, v, enum)
	}
	switch v := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		if schema["type"] != "object" {
			return fmt.Errorf("%s: an object, want %v", at, schema["type"])
		}
		required, _ := schema["required"].([]any)
		for _, name := range required {
			if _, ok := v[name.(string)]; !ok {
				return fmt.Errorf("%s: lacks %s", at, name)
			}
		}
		for name, value := range v {
			prop, ok := props[name].(map[string]any)
			if !ok {
				return fmt.Errorf("%s: unknown field %s", at, name)
			}
			if err := s.node(at+"."+name, prop, value); err != nil {
				return err
			}
		}
	case []any:
		if schema["type"] != "array" {
			return fmt.Errorf("%s: an array, want %v", at, schema["type"])
		}
		for i, value := range v {
			if err := s.node(fmt.Sprintf("%s[%d]", at, i), schema["items"].(map[string]any), value); err != nil {
				return err
			}
		}
	case string:
		if schema["type"] != "string" {
			return fmt.Errorf("%s: a string, want %v", at, schema["type"])
		}
		if pattern, ok := schema["pattern"].(string); ok && !regexp.MustCompile(pattern).MatchString(v) {
			return fmt.Errorf("%s: %q does not match %s", at, v, pattern)
		}
	case float64:
		if schema["type"] != "integer" && schema["type"] != "number" {
			return fmt.Errorf("%s: a number, want %v", at, schema["type"])
		}
		if most, ok := schema["maximum"].(float64); ok && v > most {
			return fmt.Errorf("%s: %v is over %v", at, v, most)
		}
	case bool:
		if schema["type"] != "boolean" {
			return fmt.Errorf("%s: a boolean, want %v", at, schema["type"])
		}
	}
	return nil
}

// The choices written in the SDK are the ones checkPolicy names when it
// refuses a value.
func TestPluginSDKEnumsMatchPolicy(t *testing.T) {
	t.Parallel()
	const bad = "no-such-choice"
	for key, m := range map[string]Manifest{
		"Manifest.group":            {Group: bad},
		"Manifest.layout":           {Layout: bad},
		"NetworkPolicy.proxyPolicy": {Network: NetworkPolicy{ProxyPolicy: bad}},
		"ChannelSpec.kind":          {Channels: []ChannelSpec{{Kind: bad}}},
		"ChannelSpec.view":          {Channels: []ChannelSpec{{View: bad}}},
		"PlayerSpec.flow":           {Player: PlayerSpec{Flow: bad}},
		"PlayerSpec.fit":            {Player: PlayerSpec{Fit: bad}},
		"PlayerSpec.title":          {Player: PlayerSpec{Title: bad}},
	} {
		_, err := m.checkPolicy()
		if err == nil {
			t.Errorf("%s: checkPolicy took %q", key, bad)
			continue
		}
		_, known, _ := strings.Cut(err.Error(), "可用的值是 ")
		if want := strings.Join(sdkEnums()[key], "、"); known != want {
			t.Errorf("%s: the SDK lists %q, checkPolicy %q", key, want, known)
		}
	}
}

// Every hook the host looks for is in the SDK, called with the arguments the
// SDK gives it; host.env() and host.config() return the fields it gives them.
func TestPluginSDKMatchesRuntime(t *testing.T) {
	t.Parallel()
	var script strings.Builder
	for _, h := range sdkHooks {
		fmt.Fprintf(&script, "export function %s(...args) { throw new Error('ARGS:' + args.map((a) => typeof a).join()) }\n", h.name)
	}
	inst := loadTestPlugin(t, "", script.String(), nil, RuntimeConfig{}).(*scriptInstance)
	if got, want := len(inst.compiled.exported), reflect.TypeFor[pluginHooks]().NumField(); got != want || len(sdkHooks) != want {
		t.Errorf("the SDK has %d hooks, %d of them known to the host, which looks for %d", len(sdkHooks), got, want)
	}
	for _, h := range sdkHooks {
		var want []string
		for _, p := range h.params {
			_, typ, _ := strings.Cut(p, ": ")
			switch {
			case strings.Contains(typ, "=>"):
				typ = "function"
			case typ == "InteractAction":
				typ = "string"
			case typ != "string" && typ != "number" && typ != "boolean":
				typ = "object"
			}
			want = append(want, typ)
		}
		fn := reflect.ValueOf(h.fn)
		args := []reflect.Value{reflect.ValueOf(inst)}
		for i := 1; i < fn.Type().NumIn(); i++ {
			in := fn.Type().In(i)
			if in == reflect.TypeFor[context.Context]() {
				args = append(args, reflect.ValueOf(context.Background()))
			} else {
				args = append(args, reflect.Zero(in))
			}
		}
		out := fn.Call(args)
		err, _ := out[len(out)-1].Interface().(error)
		if err == nil {
			t.Errorf("%s was not called", h.name)
			continue
		}
		_, got, ok := strings.Cut(err.Error(), "ARGS:")
		got, _, _ = strings.Cut(got, "\n")
		if !ok || got != strings.Join(want, ",") {
			t.Errorf("%s takes (%s), the SDK says (%s): %v", h.name, got, strings.Join(want, ","), err)
		}
	}

	types, err := sdkTypes()
	if err != nil {
		t.Fatal(err)
	}
	ask := loadTestPlugin(t, `,"network":{"userAgent":"test"}`, `export function homeFeed() {
		return { sections: [host.env(), host.config()].map((o) => ({ id: "s", title: Object.keys(o).sort().join(), cards: [] })) };
	}`, nil, RuntimeConfig{})
	hf, err := ask.HomeFeed(context.Background(), "")
	if err != nil || len(hf.Sections) != 2 {
		t.Fatalf("homeFeed = %+v, %v", hf, err)
	}
	for i, name := range []string{"HostEnv", "HostConfig"} {
		_, body, _ := strings.Cut(string(types), "export interface "+name+" {\n")
		body, _, _ = strings.Cut(body, "\n}")
		var fields []string
		for _, f := range regexp.MustCompile(`(?m)^  (\w+)\??:`).FindAllStringSubmatch(body, -1) {
			fields = append(fields, f[1])
		}
		slices.Sort(fields)
		if got := strings.Join(fields, ","); got != hf.Sections[i].Title {
			t.Errorf("%s has %s in the SDK, %s in the host", name, got, hf.Sections[i].Title)
		}
	}
}
