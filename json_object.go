package yin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// ParseJSONObject parses data as a top-level JSON object and stores each field
// as an opaque json.RawMessage value in a new LWWMap.
//
// Only the top-level object is interpreted. Nested objects, arrays, and scalar
// field values are retained as raw JSON payloads and are later ordered by the
// LWWMap's per-key timestamps. ParseJSONObject does not validate replica; use a
// non-empty ID if the resulting map will be encoded as deltas or snapshots.
func ParseJSONObject(replica ReplicaID, data []byte) (*LWWMap[json.RawMessage], error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("yin: top-level JSON value must be an object")
	}

	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, fmt.Errorf("yin: parse JSON object: %w", err)
	}

	fields := NewLWWMap[json.RawMessage](replica)
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		fields.Set(key, append(json.RawMessage(nil), object[key]...))
	}
	return fields, nil
}

// MarshalJSONObject marshals the live entries of fields as one top-level JSON
// object. Deleted entries are omitted.
//
// Field values are written from their json.RawMessage payloads without
// recursively interpreting or canonicalizing nested JSON. The output is built
// by hand because encoding/json would compact and HTML-escape embedded
// json.RawMessage payloads, and this projection must preserve the caller's
// payload bytes exactly.
func MarshalJSONObject(fields *LWWMap[json.RawMessage]) ([]byte, error) {
	if fields == nil {
		return nil, errors.New("yin: nil JSON object map")
	}

	entries := fields.Entries()
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	out := []byte{'{'}
	for i, key := range keys {
		if i > 0 {
			out = append(out, ',')
		}

		encodedKey, err := json.Marshal(key)
		if err != nil {
			return nil, fmt.Errorf("yin: marshal JSON object key %q: %w", key, err)
		}
		out = append(out, encodedKey...)
		out = append(out, ':')

		value := entries[key]
		if value == nil {
			out = append(out, "null"...)
			continue
		}
		if !json.Valid(value) {
			return nil, fmt.Errorf("yin: field %q contains invalid JSON", key)
		}
		out = append(out, value...)
	}
	out = append(out, '}')
	return out, nil
}
