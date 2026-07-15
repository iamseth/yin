package yin

import (
	"encoding/json"
	"testing"
)

func FuzzJSONLWWMapDeltaCodecRawMessage(f *testing.F) {
	addFuzzSeeds(f,
		``,
		`{`,
		`[]`,
		`{"kind":"lww-map","version":{},"records":[]}`,
		`{"formatVersion":"1","kind":"lww-map","version":{},"records":[]}`,
		`{"formatVersion":2,"kind":"lww-map","version":{},"records":[]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{},"records":[]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"field","value":{"encoding":"json.RawMessage/base64","data":"eyJsaXZlIjp0cnVlfQ=="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":2},"records":[{"key":"field","value":{"encoding":"json.RawMessage/base64","data":"eyJsaXZlIjp0cnVlfQ=="},"deleted":false,"counter":1,"writer":"replica-a"},{"key":"gone","value":{"encoding":"json.RawMessage/base64","nil":true},"deleted":true,"counter":2,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":2},"records":[{"key":"dup","value":{"encoding":"json.RawMessage/base64","data":"MQ=="},"deleted":false,"counter":1,"writer":"replica-a"},{"key":"dup","value":{"encoding":"json.RawMessage/base64","data":"Mg=="},"deleted":false,"counter":2,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"missing-wrapper-data","value":{"encoding":"json.RawMessage/base64"},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"bad-wrapper-encoding","value":{"encoding":"json.RawMessage/plain","data":"MQ=="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"bad-wrapper-json","value":{"encoding":"json.RawMessage/base64","data":"bm90LWpzb24="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
	)

	codec := NewJSONLWWMapDeltaCodec[json.RawMessage]()
	f.Fuzz(func(t *testing.T, data []byte) {
		delta, err := codec.DecodeDelta(data)
		if err != nil {
			return
		}
		if delta == nil {
			t.Fatal("successful DecodeDelta returned nil delta")
		}
		if got := delta.Kind(); got != lwwMapDeltaKind {
			t.Fatalf("decoded delta kind = %q, want %q", got, lwwMapDeltaKind)
		}

		target := NewLWWMap[json.RawMessage](ReplicaID("fuzz-delta-target"))
		target.ApplyDelta(delta)
		if changed := target.ApplyDelta(delta); changed {
			t.Fatal("replaying decoded delta changed state, want idempotent no-op")
		}
		if _, err := MarshalJSONObject(target); err != nil {
			t.Fatalf("MarshalJSONObject(after decoded delta) error = %v", err)
		}

		encoded, err := codec.EncodeDelta(delta)
		if err != nil {
			t.Fatalf("EncodeDelta(decoded delta) error = %v", err)
		}
		decodedAgain, err := codec.DecodeDelta(encoded)
		if err != nil {
			t.Fatalf("DecodeDelta(re-marshaled delta) error = %v", err)
		}
		replayed := NewLWWMap[json.RawMessage](ReplicaID("fuzz-delta-replayed"))
		replayed.ApplyDelta(decodedAgain)
		if !target.Equal(replayed) {
			t.Fatalf("re-marshaled decoded delta produced different CRDT state")
		}
	})
}

func FuzzUnmarshalLWWMapSnapshotJSON(f *testing.F) {
	addFuzzSeeds(f,
		``,
		`{`,
		`null`,
		`{"kind":"lww-map-snapshot","version":{},"records":[]}`,
		`{"formatVersion":1.5,"kind":"lww-map-snapshot","version":{},"records":[]}`,
		`{"formatVersion":2,"kind":"lww-map-snapshot","version":{},"records":[]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{},"records":[]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":{"encoding":"json.RawMessage/base64","data":"eyJsaXZlIjp0cnVlfQ=="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":2},"records":[{"key":"field","value":{"encoding":"json.RawMessage/base64","data":"eyJsaXZlIjp0cnVlfQ=="},"deleted":false,"counter":1,"writer":"replica-a"},{"key":"gone","value":{"encoding":"json.RawMessage/base64","nil":true},"deleted":true,"counter":2,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":2},"records":[{"key":"dup","value":{"encoding":"json.RawMessage/base64","data":"MQ=="},"deleted":false,"counter":1,"writer":"replica-a"},{"key":"dup","value":{"encoding":"json.RawMessage/base64","data":"Mg=="},"deleted":false,"counter":2,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"missing-wrapper-data","value":{"encoding":"json.RawMessage/base64"},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"bad-wrapper-encoding","value":{"encoding":"json.RawMessage/plain","data":"MQ=="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
		`{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"bad-wrapper-json","value":{"encoding":"json.RawMessage/base64","data":"bm90LWpzb24="},"deleted":false,"counter":1,"writer":"replica-a"}]}`,
	)

	f.Fuzz(func(t *testing.T, data []byte) {
		fields, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("fuzz-snapshot-local"), data)
		if err != nil {
			return
		}
		if fields == nil {
			t.Fatal("successful UnmarshalLWWMapSnapshotJSON returned nil map")
		}
		if _, err := MarshalJSONObject(fields); err != nil {
			t.Fatalf("MarshalJSONObject(decoded snapshot) error = %v", err)
		}

		encoded, err := MarshalLWWMapSnapshotJSON(fields)
		if err != nil {
			t.Fatalf("MarshalLWWMapSnapshotJSON(decoded snapshot) error = %v", err)
		}
		restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("fuzz-snapshot-restored"), encoded)
		if err != nil {
			t.Fatalf("UnmarshalLWWMapSnapshotJSON(re-marshaled snapshot) error = %v", err)
		}
		if !fields.Equal(restored) {
			t.Fatal("re-marshaled snapshot produced different CRDT state")
		}
		encodedAgain, err := MarshalLWWMapSnapshotJSON(restored)
		if err != nil {
			t.Fatalf("MarshalLWWMapSnapshotJSON(restored snapshot) error = %v", err)
		}
		if !json.Valid(encodedAgain) {
			t.Fatalf("MarshalLWWMapSnapshotJSON(restored snapshot) produced invalid JSON: %q", encodedAgain)
		}
	})
}

func FuzzParseJSONObject(f *testing.F) {
	addFuzzSeeds(f,
		``,
		`{`,
		`null`,
		`[]`,
		`{"formatVersion":1,"field":{"ok":true}}`,
		`{"formatVersion":2,"field":"unsupported version is only visible data here"}`,
		`{"kind":"lww-map","version":{},"records":[]}`,
		`{"a":1,"a":2}`,
		`{"array":[1,{"nested":true},null],"string":"hello","number":1.2300}`,
		`{"tombstone":{"deleted":true,"value":null}}`,
	)

	f.Fuzz(func(t *testing.T, data []byte) {
		fields, err := ParseJSONObject(ReplicaID("fuzz-object-local"), data)
		if err != nil {
			return
		}
		if fields == nil {
			t.Fatal("successful ParseJSONObject returned nil map")
		}

		encoded, err := MarshalJSONObject(fields)
		if err != nil {
			t.Fatalf("MarshalJSONObject(parsed object) error = %v", err)
		}
		if !json.Valid(encoded) {
			t.Fatalf("MarshalJSONObject(parsed object) produced invalid JSON: %q", encoded)
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(encoded, &object); err != nil {
			t.Fatalf("json.Unmarshal(MarshalJSONObject output) error = %v", err)
		}

		reparsed, err := ParseJSONObject(ReplicaID("fuzz-object-reparsed"), encoded)
		if err != nil {
			t.Fatalf("ParseJSONObject(MarshalJSONObject output) error = %v", err)
		}
		encodedAgain, err := MarshalJSONObject(reparsed)
		if err != nil {
			t.Fatalf("MarshalJSONObject(reparsed object) error = %v", err)
		}
		if !json.Valid(encodedAgain) {
			t.Fatalf("MarshalJSONObject(reparsed object) produced invalid JSON: %q", encodedAgain)
		}
	})
}

func addFuzzSeeds(f *testing.F, seeds ...string) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
}
