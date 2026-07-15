package yin

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestJSONLWWRegisterDeltaCodecStringRoundTrip(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	source := NewLWWRegister[string](ReplicaID("source"))
	source.Set("hello")

	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta() error = %v", err)
	}

	if got, want := string(encoded), `{"formatVersion":1,"kind":"lww-register","version":{"source":1},"value":"hello","counter":1,"writer":"source"}`; got != want {
		t.Fatalf("EncodeDelta() = %s, want %s", got, want)
	}

	var wire lwwRegisterDeltaJSON[string]
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatalf("encoded delta is not JSON: %v", err)
	}
	if wire.FormatVersion != lwwRegisterDeltaJSONFormatVersion {
		t.Fatalf("encoded formatVersion = %d, want %d", wire.FormatVersion, lwwRegisterDeltaJSONFormatVersion)
	}
	if wire.Kind != lwwRegisterDeltaKind {
		t.Fatalf("encoded kind = %q, want %q", wire.Kind, lwwRegisterDeltaKind)
	}
	if got := wire.Version["source"]; got != 1 {
		t.Fatalf("encoded version[source] = %d, want 1", got)
	}
	if wire.Value != "hello" {
		t.Fatalf("encoded value = %q, want %q", wire.Value, "hello")
	}
	if wire.Counter != 1 {
		t.Fatalf("encoded counter = %d, want 1", wire.Counter)
	}
	if wire.Writer != "source" {
		t.Fatalf("encoded writer = %q, want %q", wire.Writer, "source")
	}

	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta() error = %v", err)
	}
	decodedDelta, ok := decoded.(lwwRegisterDelta[string])
	if !ok {
		t.Fatalf("DecodeDelta() returned %T, want lwwRegisterDelta[string]", decoded)
	}
	if decodedDelta.value != "hello" {
		t.Fatalf("decoded value = %q, want %q", decodedDelta.value, "hello")
	}
	if got := decodedDelta.timestamp.Counter(); got != 1 {
		t.Fatalf("decoded counter = %d, want 1", got)
	}
	if got := decodedDelta.timestamp.ReplicaID(); got != ReplicaID("source") {
		t.Fatalf("decoded writer = %q, want %q", got, ReplicaID("source"))
	}
	if !decodedDelta.Version().Equal(source.Version()) {
		t.Fatalf("decoded version = %#v, want %#v", decodedDelta.Version().Counters(), source.Version().Counters())
	}
}

func TestJSONLWWRegisterDeltaCodecDecodedDeltaAppliesAndReplays(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	source := NewLWWRegister[string](ReplicaID("source"))
	source.Set("source-value")

	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta() error = %v", err)
	}
	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta() error = %v", err)
	}

	target := NewLWWRegister[string](ReplicaID("target"))
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after decoded delta = %#v, want source %#v", target, source)
	}
	if changed := target.ApplyDelta(decoded); changed {
		t.Fatal("ApplyDelta(decoded replay) changed = true, want false")
	}
	if !target.Equal(source) {
		t.Fatalf("target after decoded delta replay = %#v, want source %#v", target, source)
	}
}

func TestJSONLWWRegisterDeltaCodecPointerDeltaEncoding(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	source := NewLWWRegister[string](ReplicaID("source"))
	source.Set("pointer-value")

	delta, ok := source.ExtractDelta(VersionVector{}).(lwwRegisterDelta[string])
	if !ok {
		t.Fatal("ExtractDelta() did not return lwwRegisterDelta[string]")
	}
	encoded, err := codec.EncodeDelta(&delta)
	if err != nil {
		t.Fatalf("EncodeDelta(pointer) error = %v", err)
	}
	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta(pointer encoding) error = %v", err)
	}

	target := NewLWWRegister[string](ReplicaID("target"))
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded pointer delta) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after pointer delta = %#v, want source %#v", target, source)
	}
}

func TestJSONLWWRegisterDeltaCodecEncodeUnsupportedErrors(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	var nilPointer *lwwRegisterDelta[string]
	var nilWrongTypePointer *lwwRegisterDelta[int]

	tests := []struct {
		name  string
		delta Delta
	}{
		{
			name:  "nil delta",
			delta: nil,
		},
		{
			name:  "nil lww register delta pointer",
			delta: nilPointer,
		},
		{
			name:  "nil wrong-type lww register delta pointer",
			delta: nilWrongTypePointer,
		},
		{
			name:  "wrong kind",
			delta: codecStubDelta{kind: "other"},
		},
		{
			name: "wrong lww register value type",
			delta: lwwRegisterDelta[int]{
				value:     1,
				timestamp: NewTimestamp(1, ReplicaID("source")),
			},
		},
		{
			name: "zero counter no-op delta",
			delta: lwwRegisterDelta[string]{
				value:     "value",
				timestamp: NewTimestamp(0, ReplicaID("source")),
			},
		},
		{
			name: "empty writer delta",
			delta: lwwRegisterDelta[string]{
				value:     "value",
				timestamp: NewTimestamp(1, ReplicaID("")),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := codec.EncodeDelta(tc.delta)
			if len(encoded) != 0 {
				t.Fatalf("EncodeDelta() bytes = %q, want none", string(encoded))
			}
			assertErrorIs(t, err, ErrUnsupportedDelta)
		})
	}
}

func TestJSONLWWRegisterDeltaCodecEncodeJSONIncompatibleValue(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[float64]()
	delta := lwwRegisterDelta[float64]{
		value:     math.Inf(1),
		timestamp: NewTimestamp(1, ReplicaID("source")),
	}

	encoded, err := codec.EncodeDelta(delta)
	if len(encoded) != 0 {
		t.Fatalf("EncodeDelta() bytes = %q, want none", string(encoded))
	}
	assertErrorIs(t, err, ErrUnsupportedDelta)
}

func TestJSONLWWRegisterDeltaCodecDecodeMalformedJSON(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()

	decoded, err := codec.DecodeDelta([]byte(`{"kind":`))
	if decoded != nil {
		t.Fatalf("DecodeDelta() = %#v, want nil", decoded)
	}
	assertErrorIs(t, err, ErrMalformedDelta)
}

func TestJSONLWWRegisterDeltaCodecDecodeMissingRequiredFields(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	base := map[string]any{
		"formatVersion": lwwRegisterDeltaJSONFormatVersion,
		"kind":          lwwRegisterDeltaKind,
		"version":       map[string]uint64{"source": 1},
		"value":         "value",
		"counter":       uint64(1),
		"writer":        "source",
	}

	for _, field := range []string{"formatVersion", "kind", "version", "value", "counter", "writer"} {
		t.Run(field, func(t *testing.T) {
			payload := cloneStringAnyMap(base)
			delete(payload, field)

			decoded, err := codec.DecodeDelta(mustMarshalJSON(t, payload))
			if decoded != nil {
				t.Fatalf("DecodeDelta() = %#v, want nil", decoded)
			}
			assertErrorIs(t, err, ErrMalformedDelta)
		})
	}
}

func TestJSONLWWRegisterDeltaCodecDecodeFormatVersionDiagnostics(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()

	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "missing formatVersion",
			data: `{"kind":"lww-register","version":{"source":1},"value":"value","counter":1,"writer":"source"}`,
			want: "missing formatVersion",
		},
		{
			name: "non-integer formatVersion",
			data: `{"formatVersion":"1","kind":"lww-register","version":{"source":1},"value":"value","counter":1,"writer":"source"}`,
			want: "formatVersion must be an integer",
		},
		{
			name: "unsupported formatVersion",
			data: `{"formatVersion":2,"kind":"lww-register","version":{"source":1},"value":"value","counter":1,"writer":"source"}`,
			want: "unsupported formatVersion 2, want 1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := codec.DecodeDelta([]byte(tc.data))
			if decoded != nil {
				t.Fatalf("DecodeDelta() = %#v, want nil", decoded)
			}
			assertErrorIs(t, err, ErrMalformedDelta)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("DecodeDelta() error = %q, want substring %q", err, tc.want)
			}
		})
	}
}

func TestJSONLWWRegisterDeltaCodecDecodeRejectsMalformedDeltas(t *testing.T) {
	stringCodec := NewJSONLWWRegisterDeltaCodec[string]()

	tests := []struct {
		name string
		data string
	}{
		{
			name: "wrong kind",
			data: `{"formatVersion":1,"kind":"other","version":{"source":1},"value":"value","counter":1,"writer":"source"}`,
		},
		{
			name: "empty writer",
			data: `{"formatVersion":1,"kind":"lww-register","version":{"":1},"value":"value","counter":1,"writer":""}`,
		},
		{
			name: "zero counter",
			data: `{"formatVersion":1,"kind":"lww-register","version":{},"value":"value","counter":0,"writer":"source"}`,
		},
		{
			name: "version writer mismatch",
			data: `{"formatVersion":1,"kind":"lww-register","version":{"other":1},"value":"value","counter":1,"writer":"source"}`,
		},
		{
			name: "version extra replica mismatch",
			data: `{"formatVersion":1,"kind":"lww-register","version":{"source":1,"other":1},"value":"value","counter":1,"writer":"source"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := stringCodec.DecodeDelta([]byte(tc.data))
			if decoded != nil {
				t.Fatalf("DecodeDelta() = %#v, want nil", decoded)
			}
			assertErrorIs(t, err, ErrMalformedDelta)
		})
	}

	t.Run("invalid value JSON for T", func(t *testing.T) {
		intCodec := NewJSONLWWRegisterDeltaCodec[int]()
		decoded, err := intCodec.DecodeDelta([]byte(`{"formatVersion":1,"kind":"lww-register","version":{"source":1},"value":"not-an-int","counter":1,"writer":"source"}`))
		if decoded != nil {
			t.Fatalf("DecodeDelta() = %#v, want nil", decoded)
		}
		assertErrorIs(t, err, ErrMalformedDelta)
	})
}

func TestJSONLWWRegisterDeltaCodecDecodeIgnoresUnknownFields(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[string]()
	decoded, err := codec.DecodeDelta([]byte(`{"formatVersion":1,"kind":"lww-register","version":{"source":1},"value":"value","counter":1,"writer":"source","unknown":{"ignored":true}}`))
	if err != nil {
		t.Fatalf("DecodeDelta() error = %v", err)
	}

	delta, ok := decoded.(lwwRegisterDelta[string])
	if !ok {
		t.Fatalf("DecodeDelta() returned %T, want lwwRegisterDelta[string]", decoded)
	}
	if delta.value != "value" {
		t.Fatalf("decoded value = %q, want %q", delta.value, "value")
	}
	if got := delta.timestamp.Counter(); got != 1 {
		t.Fatalf("decoded counter = %d, want 1", got)
	}
	if got := delta.timestamp.ReplicaID(); got != ReplicaID("source") {
		t.Fatalf("decoded writer = %q, want %q", got, ReplicaID("source"))
	}
}

func TestJSONLWWRegisterDeltaCodecDecodeExplicitNullValue(t *testing.T) {
	codec := NewJSONLWWRegisterDeltaCodec[*string]()
	decoded, err := codec.DecodeDelta([]byte(`{"formatVersion":1,"kind":"lww-register","version":{"source":1},"value":null,"counter":1,"writer":"source"}`))
	if err != nil {
		t.Fatalf("DecodeDelta() error = %v", err)
	}

	delta, ok := decoded.(lwwRegisterDelta[*string])
	if !ok {
		t.Fatalf("DecodeDelta() returned %T, want lwwRegisterDelta[*string]", decoded)
	}
	if delta.value != nil {
		t.Fatalf("decoded value = %#v, want nil", *delta.value)
	}
	if got := delta.timestamp.Counter(); got != 1 {
		t.Fatalf("decoded counter = %d, want 1", got)
	}
	if got := delta.timestamp.ReplicaID(); got != ReplicaID("source") {
		t.Fatalf("decoded writer = %q, want %q", got, ReplicaID("source"))
	}
}

func assertErrorIs(t *testing.T, err error, target error) {
	t.Helper()
	if err == nil {
		t.Fatalf("error = nil, want errors.Is(..., %v)", target)
	}
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want errors.Is(..., %v)", err, target)
	}
}

func mustMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(%#v) error = %v", value, err)
	}
	return data
}

func cloneStringAnyMap(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

type codecStubDelta struct {
	kind string
}

func (d codecStubDelta) Kind() string {
	return d.kind
}

func (d codecStubDelta) Version() VersionVector {
	return VersionVector{}
}

func TestDeltaJSONLWWMapMarshalDeterministicFormatVersion(t *testing.T) {
	codec := NewJSONLWWMapDeltaCodec[string]()
	source := NewLWWMap[string](ReplicaID("replica-a"))
	source.Set("b", "two")
	source.Set("a", "one")

	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}

	wantJSON := `{"formatVersion":1,"kind":"lww-map","version":{"replica-a":2},"records":[{"key":"a","value":"one","deleted":false,"counter":2,"writer":"replica-a"},{"key":"b","value":"two","deleted":false,"counter":1,"writer":"replica-a"}]}`
	if got := string(encoded); got != wantJSON {
		t.Fatalf("EncodeDelta() = %s, want %s", got, wantJSON)
	}

	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}
	if got := decoded.Version(); !got.Equal(source.Version()) {
		t.Fatalf("decoded.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
	}
}

func TestJSONLWWMapDeltaCodecRoundTrip(t *testing.T) {
	codec := NewJSONLWWMapDeltaCodec[string]()
	source := NewLWWMap[string](ReplicaID("replica-a"))
	target := NewLWWMap[string](ReplicaID("replica-b"))
	source.Set("field", "value")

	encoded, err := codec.EncodeDelta(source.ExtractDelta(target.Version()))
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}

	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}
	if got := decoded.Kind(); got != lwwMapDeltaKind {
		t.Fatalf("decoded.Kind() = %q, want %q", got, lwwMapDeltaKind)
	}
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after decoded delta = %#v, want source %#v", target, source)
	}
}

func TestJSONLWWMapDeltaCodecDiagnostics(t *testing.T) {
	codec := NewJSONLWWMapDeltaCodec[string]()

	register := NewLWWRegister[string](ReplicaID("replica-a"))
	register.Set("value")
	encoded, err := codec.EncodeDelta(register.ExtractDelta(VersionVector{}))
	if len(encoded) != 0 {
		t.Fatalf("EncodeDelta(register delta) bytes = %q, want none", encoded)
	}
	assertErrorIs(t, err, ErrUnsupportedDelta)
	if !strings.Contains(err.Error(), `unsupported delta kind "lww-register"`) {
		t.Fatalf("EncodeDelta(register delta) error = %q, want unsupported kind diagnostic", err)
	}

	intMap := NewLWWMap[int](ReplicaID("replica-a"))
	intMap.Set("field", 1)
	encoded, err = codec.EncodeDelta(intMap.ExtractDelta(VersionVector{}))
	if len(encoded) != 0 {
		t.Fatalf("EncodeDelta(wrong map value type) bytes = %q, want none", encoded)
	}
	assertErrorIs(t, err, ErrUnsupportedDelta)
	if !strings.Contains(err.Error(), "incompatible with LWWMap JSON codec") {
		t.Fatalf("EncodeDelta(wrong map value type) error = %q, want incompatible type diagnostic", err)
	}

	intCodec := NewJSONLWWMapDeltaCodec[int]()
	decoded, err := intCodec.DecodeDelta([]byte(`{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"field","value":"not an int","deleted":false,"counter":1,"writer":"replica-a"}]}`))
	if decoded != nil {
		t.Fatalf("DecodeDelta(wrong value type) = %#v, want nil", decoded)
	}
	assertErrorIs(t, err, ErrMalformedDelta)
	if !strings.Contains(err.Error(), `decode LWWMap delta JSON record "field" value`) {
		t.Fatalf("DecodeDelta(wrong value type) error = %q, want value diagnostic", err)
	}
}

func TestDeltaJSONRoundTripLWWMapRawMessage(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	targetReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("name", json.RawMessage(`"ada"`))
	source.Set("nested", json.RawMessage(`{"z":[1,true],"keep":{"opaque":true}}`))
	source.Set("gone", json.RawMessage(`{"old":true}`))
	source.Delete("gone")

	delta := source.ExtractDelta(VersionVector{})
	if delta == nil {
		t.Fatal("ExtractDelta(empty cursor) returned nil")
	}

	codec := NewJSONLWWMapDeltaCodec[json.RawMessage]()
	encoded, err := codec.EncodeDelta(delta)
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}

	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}
	if got := decoded.Kind(); got != lwwMapDeltaKind {
		t.Fatalf("decoded.Kind() = %q, want %q", got, lwwMapDeltaKind)
	}
	if got := decoded.Version(); !got.Equal(source.Version()) {
		t.Fatalf("decoded.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
	}

	decodedDelta, ok := decoded.(lwwMapDelta[json.RawMessage])
	if !ok {
		t.Fatalf("decoded delta has type %T, want lwwMapDelta[json.RawMessage]", decoded)
	}
	assertLWWMapDeltaRecord(t, decodedDelta, "name", json.RawMessage(`"ada"`), false, 1, sourceReplica)
	assertLWWMapDeltaRecord(t, decodedDelta, "nested", json.RawMessage(`{"z":[1,true],"keep":{"opaque":true}}`), false, 2, sourceReplica)
	assertLWWMapDeltaRecord(t, decodedDelta, "gone", json.RawMessage(nil), true, 4, sourceReplica)

	target := NewLWWMap[json.RawMessage](targetReplica)
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded JSON delta) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after decoded JSON delta = %#v, want source %#v", target, source)
	}
	assertLWWMapEntry(t, target, "name", json.RawMessage(`"ada"`), false, 1, sourceReplica)
	assertLWWMapEntry(t, target, "nested", json.RawMessage(`{"z":[1,true],"keep":{"opaque":true}}`), false, 2, sourceReplica)
	assertLWWMapEntry(t, target, "gone", json.RawMessage(nil), true, 4, sourceReplica)
	assertLWWMapVersion(t, target.Version(), map[ReplicaID]uint64{sourceReplica: 4})
}

func TestDeltaJSONRoundTripPreservesFormattedRawMessageBytes(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	targetReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	formatted := json.RawMessage("{\n  \"html\": \"<tag>\",\n  \"nested\": [\n    1,\n    {\"keep\": \"spaces\"}\n  ]\n}")
	source.Set("formatted", formatted)

	codec := NewJSONLWWMapDeltaCodec[json.RawMessage]()
	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}
	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}
	target := NewLWWMap[json.RawMessage](targetReplica)
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded JSON delta) changed = false, want true")
	}
	if !source.Equal(target) {
		t.Fatalf("target after decoded JSON delta = %#v, want source %#v", target, source)
	}
	assertLWWMapEntry(t, target, "formatted", formatted, false, 1, sourceReplica)
}

func TestDeltaJSONRoundTripPreservesRawMessageNilAndOuterWhitespaceBytes(t *testing.T) {
	sourceReplica := ReplicaID("replica-a")
	targetReplica := ReplicaID("replica-b")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	var nilRaw json.RawMessage
	spaced := json.RawMessage(" \n {\"keep\": true} \t ")
	source.Set("nil", nilRaw)
	source.Set("spaced", spaced)

	codec := NewJSONLWWMapDeltaCodec[json.RawMessage]()
	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}
	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}

	decodedDelta, ok := decoded.(lwwMapDelta[json.RawMessage])
	if !ok {
		t.Fatalf("decoded delta has type %T, want lwwMapDelta[json.RawMessage]", decoded)
	}
	assertLWWMapDeltaRecord(t, decodedDelta, "nil", json.RawMessage(nil), false, 1, sourceReplica)
	assertLWWMapDeltaRecord(t, decodedDelta, "spaced", spaced, false, 2, sourceReplica)

	target := NewLWWMap[json.RawMessage](targetReplica)
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded JSON delta) changed = false, want true")
	}
	if !source.Equal(target) {
		t.Fatalf("target after decoded JSON delta = %#v, want source %#v", target, source)
	}
	assertLWWMapEntry(t, target, "nil", json.RawMessage(nil), false, 1, sourceReplica)
	assertLWWMapEntry(t, target, "spaced", spaced, false, 2, sourceReplica)
}

func TestDeltaJSONRoundTripLWWMapCarriesVersionOnlyCoverage(t *testing.T) {
	lowReplica := ReplicaID("replica-a")
	highReplica := ReplicaID("replica-b")
	source := NewLWWMap[string](lowReplica)
	winner := NewLWWMap[string](highReplica)

	source.Set("field", "losing write")
	winner.Set("field", "winning write")
	source.Merge(winner)

	codec := NewJSONLWWMapDeltaCodec[string]()
	encoded, err := codec.EncodeDelta(source.ExtractDelta(VersionVector{}))
	if err != nil {
		t.Fatalf("EncodeDelta error = %v", err)
	}
	decoded, err := codec.DecodeDelta(encoded)
	if err != nil {
		t.Fatalf("DecodeDelta error = %v", err)
	}
	if got := decoded.Version(); !got.Equal(source.Version()) {
		t.Fatalf("decoded.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
	}

	target := NewLWWMap[string](ReplicaID("fresh"))
	if changed := target.ApplyDelta(decoded); !changed {
		t.Fatal("ApplyDelta(decoded conflict delta) changed = false, want true")
	}
	if !source.Equal(target) {
		t.Fatalf("target after decoded conflict delta = %#v, want source %#v", target, source)
	}
}

func TestDeltaJSONUnsupportedKindDiagnostics(t *testing.T) {
	codec := NewJSONLWWMapDeltaCodec[string]()

	_, err := codec.EncodeDelta(codecTestDelta{kind: lwwMapDeltaKind})
	assertErrorIs(t, err, ErrUnsupportedDelta)
	if !strings.Contains(err.Error(), "incompatible with LWWMap JSON codec") {
		t.Fatalf("EncodeDelta(fake LWWMap delta) error = %q, want mismatched implementation diagnostic", err)
	}

	data := []byte(`{"formatVersion":1,"kind":"other","version":{},"records":[]}`)
	_, err = codec.DecodeDelta(data)
	assertErrorIs(t, err, ErrMalformedDelta)
	if !strings.Contains(err.Error(), `kind "other", want "lww-map"`) {
		t.Fatalf("DecodeDelta(unsupported kind) error = %q, want kind diagnostic", err)
	}
}

func TestLWWMapJSONSharedStructuralDiagnostics(t *testing.T) {
	const rawValue = `{"encoding":"json.RawMessage/base64","data":"MQ=="}`
	tests := []struct {
		name    string
		records string
		version string
		want    string
	}{
		{"missing key", `[{"value":` + rawValue + `,"deleted":false,"counter":1,"writer":"replica-a"}]`, `{"replica-a":1}`, "record 0: missing key"},
		{"missing deleted", `[{"key":"field","value":` + rawValue + `,"counter":1,"writer":"replica-a"}]`, `{"replica-a":1}`, `record "field": missing deleted flag`},
		{"duplicate key", `[{"key":"field","value":` + rawValue + `,"deleted":false,"counter":1,"writer":"replica-a"},{"key":"field","value":` + rawValue + `,"deleted":false,"counter":1,"writer":"replica-a"}]`, `{"replica-a":1}`, `record "field": duplicate key`},
		{"invalid version", `[]`, `{"replica-a":0}`, `version counter for writer "replica-a" must be non-zero`},
		{"missing coverage", `[{"key":"field","value":` + rawValue + `,"deleted":false,"counter":2,"writer":"replica-a"}]`, `{"replica-a":1}`, "version does not cover record timestamps"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deltaData := []byte(`{"formatVersion":1,"kind":"lww-map","version":` + tc.version + `,"records":` + tc.records + `}`)
			snapshotData := []byte(`{"formatVersion":1,"kind":"lww-map-snapshot","version":` + tc.version + `,"records":` + tc.records + `}`)
			_, deltaErr := NewJSONLWWMapDeltaCodec[json.RawMessage]().DecodeDelta(deltaData)
			_, snapshotErr := UnmarshalLWWMapSnapshotJSON(ReplicaID("local"), snapshotData)
			for format, err := range map[string]error{"delta": deltaErr, "snapshot": snapshotErr} {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s error = %v, want diagnostic containing %q", format, err, tc.want)
				}
			}
		})
	}
}

func TestDeltaJSONMalformedDiagnostics(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "invalid JSON",
			data: `{"kind":`,
			want: "parse LWWMap delta JSON",
		},
		{
			name: "missing formatVersion",
			data: `{"kind":"lww-map","version":{},"records":[]}`,
			want: "missing formatVersion",
		},
		{
			name: "non-integer formatVersion",
			data: `{"formatVersion":1.5,"kind":"lww-map","version":{},"records":[]}`,
			want: "formatVersion must be an integer",
		},
		{
			name: "unsupported formatVersion",
			data: `{"formatVersion":2,"kind":"lww-map","version":{},"records":[]}`,
			want: "unsupported formatVersion 2, want 1",
		},
		{
			name: "missing record counter",
			data: `{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"field","value":"value","deleted":false,"writer":"replica-a"}]}`,
			want: "missing counter",
		},
		{
			name: "zero record counter",
			data: `{"formatVersion":1,"kind":"lww-map","version":{},"records":[{"key":"field","value":"value","deleted":false,"counter":0,"writer":"replica-a"}]}`,
			want: "counter must be non-zero",
		},
		{
			name: "empty record writer",
			data: `{"formatVersion":1,"kind":"lww-map","version":{},"records":[{"key":"field","value":"value","deleted":false,"counter":1,"writer":""}]}`,
			want: "writer must be non-empty",
		},
		{
			name: "zero version counter",
			data: `{"formatVersion":1,"kind":"lww-map","version":{"replica-a":0},"records":[]}`,
			want: "version counter for writer \"replica-a\" must be non-zero",
		},
		{
			name: "empty version writer",
			data: `{"formatVersion":1,"kind":"lww-map","version":{"":1},"records":[]}`,
			want: "version contains empty writer",
		},
		{
			name: "version missing record coverage",
			data: `{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"field","value":1,"deleted":false,"counter":2,"writer":"replica-a"}]}`,
			want: "version does not cover record timestamps",
		},
		{
			name: "wrong value type",
			data: `{"formatVersion":1,"kind":"lww-map","version":{"replica-a":1},"records":[{"key":"field","value":"not an int","deleted":false,"counter":1,"writer":"replica-a"}]}`,
			want: "decode LWWMap delta JSON record \"field\" value",
		},
	}

	codec := NewJSONLWWMapDeltaCodec[int]()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := codec.DecodeDelta([]byte(tc.data))
			if err == nil {
				t.Fatalf("DecodeDelta(%s) error = nil, want diagnostic containing %q", tc.name, tc.want)
			}
			assertErrorIs(t, err, ErrMalformedDelta)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("DecodeDelta(%s) error = %q, want substring %q", tc.name, err, tc.want)
			}
		})
	}
}

type codecTestDelta struct {
	kind string
}

func (d codecTestDelta) Kind() string {
	return d.kind
}

func (d codecTestDelta) Version() VersionVector {
	return VersionVector{}
}
