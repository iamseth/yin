package yin

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestLWWMapSetGet(t *testing.T) {
	replica := ReplicaID("r1")
	m := NewLWWMap[string](replica)

	if got, ok := m.Get("missing"); ok || got != "" {
		t.Fatalf("Get missing = (%q, %t), want zero value and false", got, ok)
	}

	m.Set("field", "one")
	if got, ok := m.Get("field"); !ok || got != "one" {
		t.Fatalf("Get after Set = (%q, %t), want (%q, true)", got, ok, "one")
	}
	assertLWWMapEntry(t, m, "field", "one", false, 1, replica)

	m.Set("field", "two")
	if got, ok := m.Get("field"); !ok || got != "two" {
		t.Fatalf("Get after overwrite = (%q, %t), want (%q, true)", got, ok, "two")
	}
	assertLWWMapEntry(t, m, "field", "two", false, 2, replica)
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{replica: 2})
}

func TestLWWMapDeleteHidesKey(t *testing.T) {
	replica := ReplicaID("r1")
	m := NewLWWMap[string](replica)

	m.Set("field", "value")
	m.Delete("field")

	if got, ok := m.Get("field"); ok || got != "" {
		t.Fatalf("Get deleted key = (%q, %t), want zero value and false", got, ok)
	}
	assertLWWMapEntry(t, m, "field", "", true, 2, replica)
	if _, exists := m.Entries()["field"]; exists {
		t.Fatal("Entries included deleted key")
	}
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{replica: 2})
}

func TestLWWMapEntriesReturnsLiveCopy(t *testing.T) {
	m := NewLWWMap[string](ReplicaID("r1"))
	m.Set("live", "value")
	m.Set("deleted", "gone")
	m.Delete("deleted")

	entries := m.Entries()
	want := map[string]string{"live": "value"}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("Entries() = %#v, want %#v", entries, want)
	}

	entries["live"] = "mutated"
	entries["new"] = "leaked"
	if got := m.Entries(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Entries() after mutating returned map = %#v, want %#v", got, want)
	}
	if got, ok := m.Get("live"); !ok || got != "value" {
		t.Fatalf("Get live after mutating returned map = (%q, %t), want (%q, true)", got, ok, "value")
	}
}

func TestLWWMapRawMessageCopiesPublicValues(t *testing.T) {
	replica := ReplicaID("r1")
	m := NewLWWMap[json.RawMessage](replica)
	original := json.RawMessage(`"one"`)

	m.Set("field", original)
	original[1] = 'x'
	assertLWWMapEntry(t, m, "field", json.RawMessage(`"one"`), false, 1, replica)

	got, ok := m.Get("field")
	if !ok {
		t.Fatal("Get(field) ok = false, want true")
	}
	got[1] = 'y'
	assertLWWMapEntry(t, m, "field", json.RawMessage(`"one"`), false, 1, replica)

	entries := m.Entries()
	entries["field"][1] = 'z'
	assertLWWMapEntry(t, m, "field", json.RawMessage(`"one"`), false, 1, replica)
}

func TestLWWMapRawMessageCopiesMergeAndDeltaValues(t *testing.T) {
	sourceReplica := ReplicaID("source")
	targetReplica := ReplicaID("target")
	source := NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("field", json.RawMessage(`"one"`))

	merged := NewLWWMap[json.RawMessage](targetReplica)
	if changed := merged.Merge(source); !changed {
		t.Fatal("Merge(source) changed = false, want true")
	}
	source.entries["field"].value[1] = 'x'
	assertLWWMapEntry(t, merged, "field", json.RawMessage(`"one"`), false, 1, sourceReplica)

	deltaSource := NewLWWMap[json.RawMessage](sourceReplica)
	deltaSource.Set("field", json.RawMessage(`"two"`))
	delta, ok := deltaSource.ExtractDelta(VersionVector{}).(lwwMapDelta[json.RawMessage])
	if !ok {
		t.Fatal("ExtractDelta returned non-LWWMap delta")
	}
	deltaSource.entries["field"].value[1] = 'x'

	deltaTarget := NewLWWMap[json.RawMessage](targetReplica)
	if changed := deltaTarget.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta(delta) changed = false, want true")
	}
	assertLWWMapEntry(t, deltaTarget, "field", json.RawMessage(`"two"`), false, 1, sourceReplica)

	record := delta.records["field"]
	record.value[1] = 'z'
	delta.records["field"] = record
	assertLWWMapEntry(t, deltaTarget, "field", json.RawMessage(`"two"`), false, 1, sourceReplica)
}

func TestLWWMapVersionAdvancement(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	m := NewLWWMap[string](r1)

	assertLWWMapVersion(t, m.Version(), nil)

	m.Set("a", "one")
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{r1: 1})

	m.Delete("a")
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{r1: 2})

	returned := m.Version()
	returned.counters[r1] = 99
	returned.counters[r2] = 42
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{r1: 2})

	m.version = NewVersionVector(map[ReplicaID]uint64{r1: 2, r2: 7})
	m.Set("after-remote", "value")
	assertLWWMapEntry(t, m, "after-remote", "value", false, 8, r1)
	assertLWWMapVersion(t, m.Version(), map[ReplicaID]uint64{r1: 8, r2: 7})
}

func TestLWWMapMergeKeepsIndependentKeys(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	left := NewLWWMap[string](r1)
	right := NewLWWMap[string](r2)

	left.Set("left", "one")
	right.Set("right", "two")

	if changed := left.Merge(right); !changed {
		t.Fatal("Merge independent remote key changed = false, want true")
	}
	wantEntries := map[string]string{"left": "one", "right": "two"}
	if got := left.Entries(); !reflect.DeepEqual(got, wantEntries) {
		t.Fatalf("Entries() after merge = %#v, want %#v", got, wantEntries)
	}
	assertLWWMapVersion(t, left.Version(), map[ReplicaID]uint64{r1: 1, r2: 1})

	if changed := right.Merge(left); !changed {
		t.Fatal("reverse Merge independent key changed = false, want true")
	}
	if !left.Equal(right) {
		t.Fatalf("maps did not converge after exchanging independent keys: left=%#v right=%#v", left, right)
	}
}

func TestLWWMapMergeSameKeyConflictsUseLamportThenReplicaID(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	t.Run("higher Lamport counter wins", func(t *testing.T) {
		older := NewLWWMap[string](r1)
		newer := NewLWWMap[string](r2)
		older.Set("field", "old")
		newer.Set("field", "first")
		newer.Set("field", "new")

		if changed := older.Merge(newer); !changed {
			t.Fatal("Merge higher-counter value changed = false, want true")
		}
		assertLWWMapEntry(t, older, "field", "new", false, 2, r2)
		assertLWWMapVersion(t, older.Version(), map[ReplicaID]uint64{r1: 1, r2: 2})
	})

	t.Run("higher ReplicaID wins equal Lamport counter", func(t *testing.T) {
		low := NewLWWMap[string](r1)
		high := NewLWWMap[string](r2)
		low.Set("field", "low")
		high.Set("field", "high")

		if changed := low.Merge(high); !changed {
			t.Fatal("Merge equal-counter higher-replica value changed = false, want true")
		}
		assertLWWMapEntry(t, low, "field", "high", false, 1, r2)
		assertLWWMapVersion(t, low.Version(), map[ReplicaID]uint64{r1: 1, r2: 1})

		if changed := high.Merge(low); !changed {
			t.Fatal("Merge should advance high replica's version coverage for losing writer")
		}
		assertLWWMapEntry(t, high, "field", "high", false, 1, r2)
		assertLWWMapVersion(t, high.Version(), map[ReplicaID]uint64{r1: 1, r2: 1})
		if !low.Equal(high) {
			t.Fatalf("equal-counter tie did not converge: low=%#v high=%#v", low, high)
		}
	})
}

func TestLWWMapMergeTombstonePreventsStaleResurrection(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	deleted := NewLWWMap[string](r1)
	stale := NewLWWMap[string](r2)

	deleted.Set("field", "live")
	deleted.Delete("field")
	stale.Set("field", "stale")

	if changed := deleted.Merge(stale); !changed {
		t.Fatal("Merge stale live value should still advance version coverage")
	}
	if got, ok := deleted.Get("field"); ok || got != "" {
		t.Fatalf("Get after stale resurrection attempt = (%q, %t), want zero value and false", got, ok)
	}
	assertLWWMapEntry(t, deleted, "field", "", true, 2, r1)
	assertLWWMapVersion(t, deleted.Version(), map[ReplicaID]uint64{r1: 2, r2: 1})

	if changed := stale.Merge(deleted); !changed {
		t.Fatal("Merge tombstone into stale live map changed = false, want true")
	}
	if got, ok := stale.Get("field"); ok || got != "" {
		t.Fatalf("stale map Get after tombstone merge = (%q, %t), want zero value and false", got, ok)
	}
	assertLWWMapEntry(t, stale, "field", "", true, 2, r1)
	if !deleted.Equal(stale) {
		t.Fatalf("tombstone merge did not converge: deleted=%#v stale=%#v", deleted, stale)
	}
}

func TestLWWMapMergeDuplicateIsFalse(t *testing.T) {
	source := NewLWWMap[string](ReplicaID("r1"))
	target := NewLWWMap[string](ReplicaID("r2"))
	source.Set("field", "value")

	if changed := target.Merge(source); !changed {
		t.Fatal("initial Merge changed = false, want true")
	}
	if changed := target.Merge(source); changed {
		t.Fatal("duplicate Merge changed = true, want false")
	}
	if !target.Equal(source) {
		t.Fatalf("target after duplicate merge = %#v, want source %#v", target, source)
	}
}

func TestLWWMapMergeIncompatibleIsFalse(t *testing.T) {
	target := NewLWWMap[string](ReplicaID("r1"))
	target.Set("field", "value")
	beforeEntries := target.Entries()
	beforeVersion := target.Version()

	if changed := target.Merge(&stubDocument{}); changed {
		t.Fatal("Merge incompatible document changed = true, want false")
	}
	if target.Equal(&stubDocument{}) {
		t.Fatal("Equal incompatible document = true, want false")
	}
	if got := target.Entries(); !reflect.DeepEqual(got, beforeEntries) {
		t.Fatalf("Entries() after incompatible merge = %#v, want %#v", got, beforeEntries)
	}
	if got := target.Version(); !got.Equal(beforeVersion) {
		t.Fatalf("Version() after incompatible merge = %#v, want %#v", got.Counters(), beforeVersion.Counters())
	}
}

func TestLWWMapEqualIncludesEntriesTombstonesTimestampsAndVersion(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	base := NewLWWMap[string](r1)
	base.Set("live", "value")
	base.Set("deleted", "gone")
	base.Delete("deleted")

	same := cloneLWWMap(base)
	same.replica = ReplicaID("other-local")
	if !base.Equal(same) {
		t.Fatal("Equal clone with different local replica = false, want true")
	}

	tests := []struct {
		name   string
		mutate func(*LWWMap[string])
	}{
		{
			name: "live value differs",
			mutate: func(other *LWWMap[string]) {
				entry := other.entries["live"]
				entry.value = "other"
				other.entries["live"] = entry
			},
		},
		{
			name: "live timestamp differs",
			mutate: func(other *LWWMap[string]) {
				entry := other.entries["live"]
				entry.timestamp = NewTimestamp(entry.timestamp.Counter(), r2)
				other.entries["live"] = entry
			},
		},
		{
			name: "tombstone missing",
			mutate: func(other *LWWMap[string]) {
				delete(other.entries, "deleted")
			},
		},
		{
			name: "tombstone timestamp differs",
			mutate: func(other *LWWMap[string]) {
				entry := other.entries["deleted"]
				entry.timestamp = NewTimestamp(entry.timestamp.Counter()-1, entry.timestamp.ReplicaID())
				other.entries["deleted"] = entry
			},
		},
		{
			name: "version coverage differs",
			mutate: func(other *LWWMap[string]) {
				other.version = other.version.Join(NewVersionVector(map[ReplicaID]uint64{r2: 1}))
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			other := cloneLWWMap(base)
			tc.mutate(other)
			if base.Equal(other) {
				t.Fatal("Equal() = true, want false")
			}
		})
	}
}

func TestLWWMapExtractDeltaEmptyCursorSnapshot(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	source := NewLWWMap[string](r1)
	source.Set("alpha", "one")
	source.Set("beta", "two")
	source.Set("gone", "temporary")
	source.Delete("gone")

	delta := source.ExtractDelta(VersionVector{})
	if delta == nil {
		t.Fatal("ExtractDelta(empty cursor) returned nil")
	}
	if got := delta.Kind(); got != lwwMapDeltaKind {
		t.Fatalf("delta.Kind() = %q, want %q", got, lwwMapDeltaKind)
	}
	if got := delta.Version(); !got.Equal(source.Version()) {
		t.Fatalf("delta.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
	}

	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	if got, want := len(deltaValue.records), 3; got != want {
		t.Fatalf("delta records len = %d, want %d", got, want)
	}
	assertLWWMapDeltaRecord(t, deltaValue, "alpha", "one", false, 1, r1)
	assertLWWMapDeltaRecord(t, deltaValue, "beta", "two", false, 2, r1)
	assertLWWMapDeltaRecord(t, deltaValue, "gone", "", true, 4, r1)

	target := NewLWWMap[string](r2)
	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta(empty-cursor snapshot) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after snapshot delta = %#v, want source %#v", target, source)
	}
}

func TestLWWMapSnapshotDeltaCarriesLosingSameKeyVersionCoverage(t *testing.T) {
	lowReplica := ReplicaID("replica-a")
	highReplica := ReplicaID("replica-b")
	source := NewLWWMap[string](lowReplica)
	winner := NewLWWMap[string](highReplica)

	source.Set("field", "losing write")
	winner.Set("field", "winning write")
	if changed := source.Merge(winner); !changed {
		t.Fatal("Merge same-key conflict changed = false, want true")
	}
	assertLWWMapEntry(t, source, "field", "winning write", false, 1, highReplica)
	assertLWWMapVersion(t, source.Version(), map[ReplicaID]uint64{lowReplica: 1, highReplica: 1})

	delta := source.ExtractDelta(VersionVector{})
	if delta == nil {
		t.Fatal("ExtractDelta(empty cursor) after same-key conflict returned nil")
	}
	if got := delta.Version(); !got.Equal(source.Version()) {
		t.Fatalf("delta.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
	}
	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	assertLWWMapDeltaRecord(t, deltaValue, "field", "winning write", false, 1, highReplica)

	target := NewLWWMap[string](ReplicaID("fresh"))
	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta(snapshot after same-key conflict) changed = false, want true")
	}
	if !source.Equal(target) {
		t.Fatalf("target after same-key conflict snapshot delta = %#v, want source %#v", target, source)
	}
}

func TestLWWMapExtractDeltaReturnsVersionOnlyCoverage(t *testing.T) {
	lowReplica := ReplicaID("replica-a")
	highReplica := ReplicaID("replica-b")
	source := NewLWWMap[string](lowReplica)
	winner := NewLWWMap[string](highReplica)

	source.Set("field", "losing write")
	winner.Set("field", "winning write")
	source.Merge(winner)

	target := NewLWWMap[string](ReplicaID("target"))
	recordOnly := lwwMapDelta[string]{
		records: map[string]lwwMapRecord[string]{
			"field": {
				value:     "winning write",
				timestamp: NewTimestamp(1, highReplica),
			},
		},
		version: lwwVersion(NewTimestamp(1, highReplica)),
	}
	if changed := target.ApplyDelta(recordOnly); !changed {
		t.Fatal("ApplyDelta(record-only setup) changed = false, want true")
	}
	if source.Equal(target) {
		t.Fatal("setup target unexpectedly equals source before losing-writer coverage arrives")
	}

	delta := source.ExtractDelta(target.Version())
	if delta == nil {
		t.Fatal("ExtractDelta(record-dominated cursor missing version coverage) returned nil")
	}
	assertLWWMapVersion(t, delta.Version(), map[ReplicaID]uint64{lowReplica: 1})
	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	if got := len(deltaValue.records); got != 0 {
		t.Fatalf("version-only delta records len = %d, want 0", got)
	}

	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta(version-only coverage) changed = false, want true")
	}
	if !source.Equal(target) {
		t.Fatalf("target after version-only coverage = %#v, want source %#v", target, source)
	}
}

func TestLWWMapExtractDeltaCaughtUpNil(t *testing.T) {
	r1 := ReplicaID("r1")
	source := NewLWWMap[string](r1)
	source.Set("field", "value")

	if delta := source.ExtractDelta(source.Version()); delta != nil {
		t.Fatalf("ExtractDelta(equal cursor) = %#v, want nil", delta)
	}
	if delta := source.ExtractDelta(NewVersionVector(map[ReplicaID]uint64{r1: 2})); delta != nil {
		t.Fatalf("ExtractDelta(dominating cursor) = %#v, want nil", delta)
	}
}

func TestLWWMapExtractDeltaPartial(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	source := NewLWWMap[string](r1)
	target := NewLWWMap[string](r2)

	source.Set("already-known", "old")
	if changed := target.ApplyDelta(source.ExtractDelta(target.Version())); !changed {
		t.Fatal("bootstrap ApplyDelta changed = false, want true")
	}
	since := target.Version()

	source.Set("fresh", "new")
	delta := source.ExtractDelta(since)
	if delta == nil {
		t.Fatal("ExtractDelta(partial cursor) returned nil")
	}
	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	if got, want := len(deltaValue.records), 1; got != want {
		t.Fatalf("partial delta records len = %d, want %d", got, want)
	}
	assertNoLWWMapDeltaRecord(t, deltaValue, "already-known")
	assertLWWMapDeltaRecord(t, deltaValue, "fresh", "new", false, 2, r1)
	assertLWWMapVersion(t, delta.Version(), map[ReplicaID]uint64{r1: 2})

	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta(partial delta) changed = false, want true")
	}
	if !target.Equal(source) {
		t.Fatalf("target after partial delta = %#v, want source %#v", target, source)
	}
}

func TestLWWMapApplyDeltaDuplicateReplay(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	source := NewLWWMap[string](r1)
	source.Set("field", "value")

	delta := source.ExtractDelta(VersionVector{})
	if delta == nil {
		t.Fatal("ExtractDelta(empty cursor) returned nil")
	}

	target := NewLWWMap[string](r2)
	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("initial ApplyDelta changed = false, want true")
	}
	if changed := target.ApplyDelta(delta); changed {
		t.Fatal("duplicate ApplyDelta changed = true, want false")
	}

	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	pointerTarget := NewLWWMap[string](r2)
	if changed := pointerTarget.ApplyDelta(&deltaValue); !changed {
		t.Fatal("ApplyDelta pointer delta changed = false, want true")
	}
	if !pointerTarget.Equal(source) {
		t.Fatalf("pointer target after ApplyDelta = %#v, want source %#v", pointerTarget, source)
	}
	var nilPointerDelta *lwwMapDelta[string]
	if changed := pointerTarget.ApplyDelta(nilPointerDelta); changed {
		t.Fatal("ApplyDelta nil pointer delta changed = true, want false")
	}
}

func TestLWWMapApplyDeltaStale(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	source := NewLWWMap[string](r1)
	source.Set("field", "old")
	staleDelta := source.ExtractDelta(VersionVector{})
	if staleDelta == nil {
		t.Fatal("ExtractDelta(empty cursor) returned nil")
	}

	target := NewLWWMap[string](r2)
	if changed := target.ApplyDelta(staleDelta); !changed {
		t.Fatal("bootstrap ApplyDelta changed = false, want true")
	}
	target.Set("field", "newer")
	before := cloneLWWMap(target)

	if changed := target.ApplyDelta(staleDelta); changed {
		t.Fatal("ApplyDelta stale delta changed = true, want false")
	}
	if !target.Equal(before) {
		t.Fatalf("target changed after stale delta: got %#v want %#v", target, before)
	}
	assertLWWMapEntry(t, target, "field", "newer", false, 2, r2)
}

func TestLWWMapApplyDeltaTombstone(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")
	source := NewLWWMap[string](r1)
	target := NewLWWMap[string](r2)

	source.Set("field", "live")
	if changed := target.ApplyDelta(source.ExtractDelta(target.Version())); !changed {
		t.Fatal("bootstrap ApplyDelta changed = false, want true")
	}
	since := target.Version()

	source.Delete("field")
	delta := source.ExtractDelta(since)
	if delta == nil {
		t.Fatal("ExtractDelta(tombstone) returned nil")
	}
	deltaValue, ok := delta.(lwwMapDelta[string])
	if !ok {
		t.Fatalf("ExtractDelta returned %T, want lwwMapDelta[string]", delta)
	}
	if got, want := len(deltaValue.records), 1; got != want {
		t.Fatalf("tombstone delta records len = %d, want %d", got, want)
	}
	assertLWWMapDeltaRecord(t, deltaValue, "field", "", true, 2, r1)
	assertLWWMapVersion(t, delta.Version(), map[ReplicaID]uint64{r1: 2})

	if changed := target.ApplyDelta(delta); !changed {
		t.Fatal("ApplyDelta tombstone changed = false, want true")
	}
	if got, ok := target.Get("field"); ok || got != "" {
		t.Fatalf("Get after tombstone delta = (%q, %t), want zero value and false", got, ok)
	}
	if !target.Equal(source) {
		t.Fatalf("target after tombstone delta = %#v, want source %#v", target, source)
	}
}

func TestLWWMapApplyDeltaIncompatible(t *testing.T) {
	target := NewLWWMap[string](ReplicaID("r1"))
	target.Set("field", "value")
	before := cloneLWWMap(target)

	if changed := target.ApplyDelta(nil); changed {
		t.Fatal("ApplyDelta nil delta changed = true, want false")
	}

	otherMap := NewLWWMap[int](ReplicaID("r2"))
	otherMap.Set("field", 1)
	if changed := target.ApplyDelta(otherMap.ExtractDelta(VersionVector{})); changed {
		t.Fatal("ApplyDelta incompatible map delta changed = true, want false")
	}

	register := NewLWWRegister[string](ReplicaID("r2"))
	register.Set("register")
	if changed := target.ApplyDelta(register.ExtractDelta(VersionVector{})); changed {
		t.Fatal("ApplyDelta incompatible register delta changed = true, want false")
	}

	if !target.Equal(before) {
		t.Fatalf("target changed after incompatible deltas: got %#v want %#v", target, before)
	}
}

func cloneLWWMap[V any](m *LWWMap[V]) *LWWMap[V] {
	entries := make(map[string]lwwMapRecord[V], len(m.entries))
	for key, entry := range m.entries {
		entries[key] = entry
	}
	return &LWWMap[V]{
		replica: m.replica,
		entries: entries,
		version: m.version.Clone(),
	}
}

func assertLWWMapEntry[V any](t *testing.T, m *LWWMap[V], key string, wantValue V, wantDeleted bool, wantCounter uint64, wantWriter ReplicaID) {
	t.Helper()
	entry, exists := m.entries[key]
	if !exists {
		t.Fatalf("entry %q missing", key)
	}
	if !reflect.DeepEqual(entry.value, wantValue) {
		t.Fatalf("entry %q value = %#v, want %#v", key, entry.value, wantValue)
	}
	if entry.deleted != wantDeleted {
		t.Fatalf("entry %q deleted = %t, want %t", key, entry.deleted, wantDeleted)
	}
	if got := entry.timestamp.Counter(); got != wantCounter {
		t.Fatalf("entry %q timestamp counter = %d, want %d", key, got, wantCounter)
	}
	if got := entry.timestamp.ReplicaID(); got != wantWriter {
		t.Fatalf("entry %q timestamp replica = %q, want %q", key, got, wantWriter)
	}
}

func assertLWWMapDeltaRecord[V any](t *testing.T, delta lwwMapDelta[V], key string, wantValue V, wantDeleted bool, wantCounter uint64, wantWriter ReplicaID) {
	t.Helper()
	record, exists := delta.records[key]
	if !exists {
		t.Fatalf("delta record %q missing", key)
	}
	if !reflect.DeepEqual(record.value, wantValue) {
		t.Fatalf("delta record %q value = %#v, want %#v", key, record.value, wantValue)
	}
	if record.deleted != wantDeleted {
		t.Fatalf("delta record %q deleted = %t, want %t", key, record.deleted, wantDeleted)
	}
	if got := record.timestamp.Counter(); got != wantCounter {
		t.Fatalf("delta record %q timestamp counter = %d, want %d", key, got, wantCounter)
	}
	if got := record.timestamp.ReplicaID(); got != wantWriter {
		t.Fatalf("delta record %q timestamp replica = %q, want %q", key, got, wantWriter)
	}
}

func assertNoLWWMapDeltaRecord[V any](t *testing.T, delta lwwMapDelta[V], key string) {
	t.Helper()
	if _, exists := delta.records[key]; exists {
		t.Fatalf("delta record %q exists, want absent", key)
	}
}

func assertLWWMapVersion(t *testing.T, got VersionVector, counters map[ReplicaID]uint64) {
	t.Helper()
	want := NewVersionVector(counters)
	if !got.Equal(want) {
		t.Fatalf("Version() = %#v, want %#v", got.Counters(), want.Counters())
	}
}
