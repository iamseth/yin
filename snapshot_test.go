package yin

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLWWMapSnapshotJSONEmptyRoundTrip(t *testing.T) {
	source := NewLWWMap[json.RawMessage](ReplicaID("source"))

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if got, want := string(encoded), `{"formatVersion":1,"kind":"lww-map-snapshot","version":{},"records":[]}`; got != want {
		t.Fatalf("MarshalLWWMapSnapshotJSON(empty) = %s, want %s", got, want)
	}

	restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("restored-local"), encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON(empty) error = %v", err)
	}
	if !restored.Equal(source) {
		t.Fatalf("restored empty map = %#v, want source %#v", restored, source)
	}
	if got, want := restored.replica, ReplicaID("restored-local"); got != want {
		t.Fatalf("restored local replica = %q, want %q", got, want)
	}
}

func TestLWWMapSnapshotJSONLiveRoundTrip(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("zeta", json.RawMessage(`{"z":true}`))
	source.Set("alpha", json.RawMessage(`"first"`))

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	encodedAgain, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("second MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if !bytes.Equal(encoded, encodedAgain) {
		t.Fatalf("MarshalLWWMapSnapshotJSON() was not deterministic:\nfirst:  %s\nsecond: %s", encoded, encodedAgain)
	}

	wantJSON := `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":2},"records":[{"key":"alpha","value":{"encoding":"json.RawMessage/base64","data":"ImZpcnN0Ig=="},"deleted":false,"counter":2,"writer":"replica-a"},{"key":"zeta","value":{"encoding":"json.RawMessage/base64","data":"eyJ6Ijp0cnVlfQ=="},"deleted":false,"counter":1,"writer":"replica-a"}]}`
	if got := string(encoded); got != wantJSON {
		t.Fatalf("MarshalLWWMapSnapshotJSON(live) = %s, want %s", got, wantJSON)
	}

	restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("restored-local"), encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON(live) error = %v", err)
	}
	if !restored.Equal(source) {
		t.Fatalf("restored live map = %#v, want source %#v", restored, source)
	}
	if got, want := restored.replica, ReplicaID("restored-local"); got != want {
		t.Fatalf("restored local replica = %q, want %q", got, want)
	}
	assertLWWMapEntry(t, restored, "zeta", json.RawMessage(`{"z":true}`), false, 1, sourceReplica)
	assertLWWMapEntry(t, restored, "alpha", json.RawMessage(`"first"`), false, 2, sourceReplica)
	assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{sourceReplica: 2})
}

func TestLWWMapSnapshotJSONPreservesRawMessageBytes(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	formatted := json.RawMessage(" \n {\n  \"html\": \"<tag>\",\n  \"nested\": [1, {\"keep\": \"spaces\"}]\n } \t ")
	var nilRaw json.RawMessage
	source.Set("formatted", formatted)
	source.Set("nil", nilRaw)

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("restored-local"), encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
	}

	gotFormatted, ok := restored.Get("formatted")
	if !ok {
		t.Fatal("restored formatted entry missing")
	}
	if !bytes.Equal(gotFormatted, formatted) {
		t.Fatalf("restored formatted bytes = %q, want %q", []byte(gotFormatted), []byte(formatted))
	}
	gotNil, ok := restored.Get("nil")
	if !ok {
		t.Fatal("restored nil entry missing")
	}
	if gotNil != nil {
		t.Fatalf("restored nil RawMessage = %#v, want nil", gotNil)
	}
	if !restored.Equal(source) {
		t.Fatalf("restored raw-message map = %#v, want source %#v", restored, source)
	}
	assertLWWMapEntry(t, restored, "formatted", formatted, false, 1, sourceReplica)
	assertLWWMapEntry(t, restored, "nil", json.RawMessage(nil), false, 2, sourceReplica)
}

func TestLWWMapSnapshotJSONPreservesTombstones(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("live", json.RawMessage(`{"live":true}`))
	source.Set("deleted", json.RawMessage(`"gone"`))
	source.Delete("deleted")

	object, err := MarshalJSONObject(source)
	if err != nil {
		t.Fatalf("MarshalJSONObject(source) error = %v", err)
	}
	if got, want := string(object), `{"live":{"live":true}}`; got != want {
		t.Fatalf("MarshalJSONObject(source) = %s, want %s", got, want)
	}

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if !bytes.Contains(encoded, []byte(`"key":"deleted"`)) || !bytes.Contains(encoded, []byte(`"deleted":true`)) {
		t.Fatalf("snapshot did not include deleted tombstone record: %s", encoded)
	}

	restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("restored-local"), encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if !restored.Equal(source) {
		t.Fatalf("restored map = %#v, want source %#v", restored, source)
	}
	assertLWWMapEntry(t, restored, "deleted", json.RawMessage(nil), true, 3, sourceReplica)
	assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{sourceReplica: 3})

	restoredObject, err := MarshalJSONObject(restored)
	if err != nil {
		t.Fatalf("MarshalJSONObject(restored) error = %v", err)
	}
	if got, want := string(restoredObject), `{"live":{"live":true}}`; got != want {
		t.Fatalf("MarshalJSONObject(restored) = %s, want %s", got, want)
	}

	stale := NewLWWMap[json.RawMessage](ReplicaID("stale"))
	stale.Set("deleted", json.RawMessage(`"stale"`))
	if changed := restored.Merge(stale); !changed {
		t.Fatal("Merge(stale live value) changed = false, want version advancement")
	}
	if got, ok := restored.Get("deleted"); ok || got != nil {
		t.Fatalf("Get(deleted) after stale merge = (%q, %t), want nil and false", []byte(got), ok)
	}
	assertLWWMapEntry(t, restored, "deleted", json.RawMessage(nil), true, 3, sourceReplica)
}

func TestLWWMapSnapshotJSONRestoreThenWriteAdvancesClock(t *testing.T) {
	localReplica := ReplicaID("replica-a")
	remoteReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](localReplica)
	source.Set("local-before", json.RawMessage(`"local"`))

	remote := NewLWWMap[json.RawMessage](remoteReplica)
	remote.Set("remote", json.RawMessage(`"one"`))
	remote.Set("remote", json.RawMessage(`"two"`))
	remote.Set("remote", json.RawMessage(`"three"`))
	remote.Set("remote", json.RawMessage(`"four"`))
	remote.Set("remote", json.RawMessage(`"five"`))
	if changed := source.Merge(remote); !changed {
		t.Fatal("Merge(remote high clock) changed = false, want restored max-counter coverage")
	}

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	restored, err := UnmarshalLWWMapSnapshotJSON(localReplica, encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if got, want := restored.replica, localReplica; got != want {
		t.Fatalf("restored local replica = %q, want %q", got, want)
	}

	restored.Set("after-restore", json.RawMessage(`{"after":true}`))
	assertLWWMapEntry(t, restored, "after-restore", json.RawMessage(`{"after":true}`), false, 6, localReplica)
	assertLWWMapEntry(t, restored, "remote", json.RawMessage(`"five"`), false, 5, remoteReplica)
	assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{localReplica: 6, remoteReplica: 5})
}

func TestLWWMapSnapshotJSONRestorePreventsStaleResurrection(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	staleReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("card", json.RawMessage(`"live"`))
	source.Delete("card")

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}

	stale := NewLWWMap[json.RawMessage](staleReplica)
	stale.Set("card", json.RawMessage(`"stale"`))

	t.Run("merge", func(t *testing.T) {
		restored, err := UnmarshalLWWMapSnapshotJSON(sourceReplica, encoded)
		if err != nil {
			t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
		}

		if changed := restored.Merge(stale); !changed {
			t.Fatal("Merge(stale set) changed = false, want stale replica coverage")
		}
		if got, ok := restored.Get("card"); ok || got != nil {
			t.Fatalf("Get(card) after stale merge = (%q, %t), want nil and false", []byte(got), ok)
		}
		assertLWWMapEntry(t, restored, "card", json.RawMessage(nil), true, 2, sourceReplica)
		assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{sourceReplica: 2, staleReplica: 1})
	})

	t.Run("delta apply", func(t *testing.T) {
		restored, err := UnmarshalLWWMapSnapshotJSON(sourceReplica, encoded)
		if err != nil {
			t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
		}
		delta := stale.ExtractDelta(restored.Version())
		if delta == nil {
			t.Fatal("ExtractDelta(stale set) = nil, want stale record")
		}

		if changed := restored.ApplyDelta(delta); !changed {
			t.Fatal("ApplyDelta(stale set) changed = false, want stale replica coverage")
		}
		if got, ok := restored.Get("card"); ok || got != nil {
			t.Fatalf("Get(card) after stale delta = (%q, %t), want nil and false", []byte(got), ok)
		}
		assertLWWMapEntry(t, restored, "card", json.RawMessage(nil), true, 2, sourceReplica)
		assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{sourceReplica: 2, staleReplica: 1})
	})
}

func TestLWWMapSnapshotJSONCarriesVersionOnlyCoverage(t *testing.T) {
	lowReplica := ReplicaID("replica-a")
	highReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](lowReplica)
	winner := NewLWWMap[json.RawMessage](highReplica)
	source.Set("field", json.RawMessage(`"losing"`))
	winner.Set("field", json.RawMessage(`"winning"`))
	if changed := source.Merge(winner); !changed {
		t.Fatal("Merge(winner) changed = false, want winning same-key write and version coverage")
	}

	encoded, err := MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		t.Fatalf("MarshalLWWMapSnapshotJSON() error = %v", err)
	}
	if !bytes.Contains(encoded, []byte(`"replica-a":1`)) || !bytes.Contains(encoded, []byte(`"replica-b":1`)) {
		t.Fatalf("snapshot version did not include both writers: %s", encoded)
	}

	restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("restored-local"), encoded)
	if err != nil {
		t.Fatalf("UnmarshalLWWMapSnapshotJSON() error = %v", err)
	}
	assertLWWMapEntry(t, restored, "field", json.RawMessage(`"winning"`), false, 1, highReplica)
	assertLWWMapVersion(t, restored.Version(), map[ReplicaID]uint64{lowReplica: 1, highReplica: 1})
	if !restored.Equal(source) {
		t.Fatalf("restored map = %#v, want source %#v", restored, source)
	}

	partial := NewLWWMap[json.RawMessage](ReplicaID("partial"))
	partial.ApplyDelta(lwwMapDelta[json.RawMessage]{
		records: map[string]lwwMapRecord[json.RawMessage]{
			"field": {
				value:     json.RawMessage(`"winning"`),
				timestamp: NewTimestamp(1, highReplica),
			},
		},
		version: lwwVersion(NewTimestamp(1, highReplica)),
	})
	delta := restored.ExtractDelta(partial.Version())
	if delta == nil {
		t.Fatal("ExtractDelta(partial high-replica coverage) = nil, want version-only coverage")
	}
	assertLWWMapVersion(t, delta.Version(), map[ReplicaID]uint64{lowReplica: 1})
	deltaValue, ok := delta.(lwwMapDelta[json.RawMessage])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[json.RawMessage]", delta)
	}
	if got := len(deltaValue.records); got != 0 {
		t.Fatalf("version-only delta records len = %d, want 0", got)
	}
}

func TestLWWMapSnapshotJSONMalformedDiagnostics(t *testing.T) {
	const rawOne = `{"encoding":"json.RawMessage/base64","data":"MQ=="}`
	const rawNotJSON = `{"encoding":"json.RawMessage/base64","data":"bm90LWpzb24="}`

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "invalid JSON",
			data: `{"kind":`,
			want: "parse LWWMap snapshot JSON",
		},
		{
			name: "missing formatVersion",
			data: `{"kind":"lww-map-snapshot","version":{},"records":[]}`,
			want: "missing formatVersion",
		},
		{
			name: "non-integer formatVersion",
			data: `{"formatVersion":"1","kind":"lww-map-snapshot","version":{},"records":[]}`,
			want: "formatVersion must be an integer",
		},
		{
			name: "unsupported formatVersion",
			data: `{"formatVersion":2,"kind":"lww-map-snapshot","version":{},"records":[]}`,
			want: "unsupported formatVersion 2, want 1",
		},
		{
			name: "missing kind",
			data: `{"formatVersion":1,"version":{},"records":[]}`,
			want: "missing kind",
		},
		{
			name: "wrong kind",
			data: `{"formatVersion":1,"kind":"other","version":{},"records":[]}`,
			want: `kind "other", want "lww-map-snapshot"`,
		},
		{
			name: "missing version",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","records":[]}`,
			want: "missing version",
		},
		{
			name: "missing records",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{}}`,
			want: "missing records",
		},
		{
			name: "duplicate record key",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":2},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"counter":1,"writer":"replica-a"},{"key":"field","value":` + rawOne + `,"deleted":false,"counter":2,"writer":"replica-a"}]}`,
			want: "duplicate key",
		},
		{
			name: "missing record key",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"value":` + rawOne + `,"deleted":false,"counter":1,"writer":"replica-a"}]}`,
			want: "missing key",
		},
		{
			name: "missing record value",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","deleted":false,"counter":1,"writer":"replica-a"}]}`,
			want: "missing value",
		},
		{
			name: "missing record deleted flag",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":` + rawOne + `,"counter":1,"writer":"replica-a"}]}`,
			want: "missing deleted flag",
		},
		{
			name: "missing record counter",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"writer":"replica-a"}]}`,
			want: "missing counter",
		},
		{
			name: "missing record writer",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"counter":1}]}`,
			want: "missing writer",
		},
		{
			name: "zero record counter",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"counter":0,"writer":"replica-a"}]}`,
			want: "counter must be non-zero",
		},
		{
			name: "zero version counter",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":0},"records":[]}`,
			want: "version counter for writer \"replica-a\" must be non-zero",
		},
		{
			name: "empty record writer",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"counter":1,"writer":""}]}`,
			want: "writer must be non-empty",
		},
		{
			name: "empty version writer",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"":1},"records":[]}`,
			want: "version contains empty writer",
		},
		{
			name: "invalid raw payload",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":` + rawNotJSON + `,"deleted":false,"counter":1,"writer":"replica-a"}]}`,
			want: "invalid json.RawMessage",
		},
		{
			name: "version missing record coverage",
			data: `{"formatVersion":1,"kind":"lww-map-snapshot","version":{"replica-a":1},"records":[{"key":"field","value":` + rawOne + `,"deleted":false,"counter":2,"writer":"replica-a"}]}`,
			want: "version does not cover record timestamps",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			restored, err := UnmarshalLWWMapSnapshotJSON(ReplicaID("local"), []byte(tc.data))
			if restored != nil {
				t.Fatalf("UnmarshalLWWMapSnapshotJSON(%s) map = %#v, want nil", tc.name, restored)
			}
			if err == nil {
				t.Fatalf("UnmarshalLWWMapSnapshotJSON(%s) error = nil, want diagnostic containing %q", tc.name, tc.want)
			}
			if !strings.HasPrefix(err.Error(), "yin:") {
				t.Fatalf("UnmarshalLWWMapSnapshotJSON(%s) error = %q, want yin-prefixed diagnostic", tc.name, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("UnmarshalLWWMapSnapshotJSON(%s) error = %q, want substring %q", tc.name, err, tc.want)
			}
		})
	}
}
