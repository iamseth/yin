package yin

import (
	"encoding/json"
	"testing"
)

func TestJSONObjectHelpersMergeIndependentTopLevelFields(t *testing.T) {
	left, err := ParseJSONObject(ReplicaID("replica-a"), []byte(`{"left":"from-left"}`))
	if err != nil {
		t.Fatalf("ParseJSONObject(left) error = %v", err)
	}
	right, err := ParseJSONObject(ReplicaID("replica-b"), []byte(`{"right":{"from":"right"}}`))
	if err != nil {
		t.Fatalf("ParseJSONObject(right) error = %v", err)
	}

	if changed := left.Merge(right); !changed {
		t.Fatal("left.Merge(right) changed = false, want true")
	}
	if changed := right.Merge(left); !changed {
		t.Fatal("right.Merge(left) changed = false, want true")
	}
	if !left.Equal(right) {
		t.Fatalf("maps did not converge after independent JSON object field merge: left=%#v right=%#v", left, right)
	}

	out, err := MarshalJSONObject(left)
	if err != nil {
		t.Fatalf("MarshalJSONObject(left) error = %v", err)
	}
	object := parseRawJSONObject(t, out)
	assertRawJSONField(t, object, "left", `"from-left"`)
	assertRawJSONField(t, object, "right", `{"from":"right"}`)
}

func TestJSONObjectHelpersRejectNonObjectInputs(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "null", input: `null`},
		{name: "array", input: `[1,2,3]`},
		{name: "string", input: `"value"`},
		{name: "number", input: `42`},
		{name: "bool", input: `true`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if fields, err := ParseJSONObject(ReplicaID("replica"), []byte(tc.input)); err == nil {
				t.Fatalf("ParseJSONObject(%s) = (%#v, nil), want error", tc.input, fields)
			}
		})
	}
}

func TestJSONObjectHelpersPreserveNestedArrayAndScalarPayloads(t *testing.T) {
	fields, err := ParseJSONObject(ReplicaID("replica-a"), []byte(`{"array":[1,{"nested":true},"x"],"nested":{"z":1,"a":[true,null]},"number":1.2300,"string":"hello"}`))
	if err != nil {
		t.Fatalf("ParseJSONObject error = %v", err)
	}

	entries := fields.Entries()
	assertRawJSONField(t, entries, "array", `[1,{"nested":true},"x"]`)
	assertRawJSONField(t, entries, "nested", `{"z":1,"a":[true,null]}`)
	assertRawJSONField(t, entries, "number", `1.2300`)
	assertRawJSONField(t, entries, "string", `"hello"`)

	out, err := MarshalJSONObject(fields)
	if err != nil {
		t.Fatalf("MarshalJSONObject error = %v", err)
	}
	object := parseRawJSONObject(t, out)
	assertRawJSONField(t, object, "array", `[1,{"nested":true},"x"]`)
	assertRawJSONField(t, object, "nested", `{"z":1,"a":[true,null]}`)
	assertRawJSONField(t, object, "number", `1.2300`)
	assertRawJSONField(t, object, "string", `"hello"`)
}

func TestJSONObjectHelpersDoNotRecursivelyMergeNestedObjects(t *testing.T) {
	left, err := ParseJSONObject(ReplicaID("replica-a"), []byte(`{"settings":{"left":true}}`))
	if err != nil {
		t.Fatalf("ParseJSONObject(left) error = %v", err)
	}
	right, err := ParseJSONObject(ReplicaID("replica-b"), []byte(`{"settings":{"right":true}}`))
	if err != nil {
		t.Fatalf("ParseJSONObject(right) error = %v", err)
	}

	if changed := left.Merge(right); !changed {
		t.Fatal("left.Merge(right) changed = false, want true")
	}
	out, err := MarshalJSONObject(left)
	if err != nil {
		t.Fatalf("MarshalJSONObject error = %v", err)
	}

	object := parseRawJSONObject(t, out)
	assertRawJSONField(t, object, "settings", `{"right":true}`)
}

func parseRawJSONObject(t *testing.T, data []byte) map[string]json.RawMessage {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatalf("json.Unmarshal(%s) error = %v", data, err)
	}
	return object
}

func assertRawJSONField(t *testing.T, object map[string]json.RawMessage, key string, want string) {
	t.Helper()
	got, exists := object[key]
	if !exists {
		t.Fatalf("field %q missing from %#v", key, object)
	}
	if string(got) != want {
		t.Fatalf("field %q raw JSON = %s, want %s", key, got, want)
	}
}
