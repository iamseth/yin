package yin

import (
	"math"
	"reflect"
	"testing"
)

func TestLWWRegisterSet(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	tests := []struct {
		name        string
		prepare     func(*LWWRegister[string])
		value       string
		wantCounter uint64
		wantWriter  ReplicaID
		wantValue   string
	}{
		{
			name:        "first local write starts at counter one",
			prepare:     func(*LWWRegister[string]) {},
			value:       "first",
			wantCounter: 1,
			wantWriter:  r1,
			wantValue:   "first",
		},
		{
			name: "second local write advances local timestamp",
			prepare: func(register *LWWRegister[string]) {
				register.Set("first")
			},
			value:       "second",
			wantCounter: 2,
			wantWriter:  r1,
			wantValue:   "second",
		},
		{
			name: "local write advances past merged remote winner",
			prepare: func(register *LWWRegister[string]) {
				remote := NewLWWRegister[string](r2)
				remote.Set("remote-one")
				remote.Set("remote-two")
				if changed := register.Merge(remote); !changed {
					t.Fatal("preparing remote winner should change register")
				}
			},
			value:       "after-remote",
			wantCounter: 3,
			wantWriter:  r1,
			wantValue:   "after-remote",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			register := NewLWWRegister[string](r1)
			tc.prepare(register)

			register.Set(tc.value)

			if got := register.Value(); got != tc.wantValue {
				t.Fatalf("Value() = %q, want %q", got, tc.wantValue)
			}
			if got := register.Timestamp().Counter(); got != tc.wantCounter {
				t.Fatalf("Timestamp().Counter() = %d, want %d", got, tc.wantCounter)
			}
			if got := register.Writer(); got != tc.wantWriter {
				t.Fatalf("Writer() = %q, want %q", got, tc.wantWriter)
			}
			wantVersion := NewVersionVector(map[ReplicaID]uint64{tc.wantWriter: tc.wantCounter})
			if got := register.Version(); !got.Equal(wantVersion) {
				t.Fatalf("Version() = %#v, want %#v", got.Counters(), wantVersion.Counters())
			}
		})
	}
}

func TestLWWRegisterResolution(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	tests := []struct {
		name        string
		target      *LWWRegister[string]
		incoming    *LWWRegister[string]
		wantChanged bool
		wantValue   string
		wantCounter uint64
		wantWriter  ReplicaID
	}{
		{
			name:        "higher counter wins even from lower replica id",
			target:      lwwRegisterState(ReplicaID("local"), "old", 1, r2),
			incoming:    lwwRegisterState(ReplicaID("remote"), "new", 2, r1),
			wantChanged: true,
			wantValue:   "new",
			wantCounter: 2,
			wantWriter:  r1,
		},
		{
			name:        "lower counter loses",
			target:      lwwRegisterState(ReplicaID("local"), "current", 3, r2),
			incoming:    lwwRegisterState(ReplicaID("remote"), "stale", 2, r1),
			wantChanged: false,
			wantValue:   "current",
			wantCounter: 3,
			wantWriter:  r2,
		},
		{
			name:        "higher replica id wins equal timestamp counter",
			target:      lwwRegisterState(ReplicaID("local"), "r1-value", 5, r1),
			incoming:    lwwRegisterState(ReplicaID("remote"), "r2-value", 5, r2),
			wantChanged: true,
			wantValue:   "r2-value",
			wantCounter: 5,
			wantWriter:  r2,
		},
		{
			name:        "lower replica id loses equal timestamp counter",
			target:      lwwRegisterState(ReplicaID("local"), "r2-value", 5, r2),
			incoming:    lwwRegisterState(ReplicaID("remote"), "r1-value", 5, r1),
			wantChanged: false,
			wantValue:   "r2-value",
			wantCounter: 5,
			wantWriter:  r2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			changed := tc.target.Merge(tc.incoming)
			if changed != tc.wantChanged {
				t.Fatalf("Merge changed = %t, want %t", changed, tc.wantChanged)
			}
			assertLWWRegisterState(t, tc.target, tc.wantValue, tc.wantCounter, tc.wantWriter)
		})
	}

	t.Run("equal-counter tiebreak converges from either merge direction", func(t *testing.T) {
		low := lwwRegisterState(ReplicaID("low-local"), "r1-value", 9, r1)
		high := lwwRegisterState(ReplicaID("high-local"), "r2-value", 9, r2)

		mergedIntoLow := cloneLWWRegister(low)
		mergedIntoHigh := cloneLWWRegister(high)

		if changed := mergedIntoLow.Merge(high); !changed {
			t.Fatal("higher replica id should change lower winner")
		}
		if changed := mergedIntoHigh.Merge(low); changed {
			t.Fatal("lower replica id should be a no-op against higher winner")
		}
		if !mergedIntoLow.Equal(mergedIntoHigh) {
			t.Fatalf("merge directions diverged: low=%#v high=%#v", mergedIntoLow, mergedIntoHigh)
		}
	})
}

func TestLWWRegisterMergeAndApplyDeltaChangedSignals(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	t.Run("merge", func(t *testing.T) {
		tests := []struct {
			name        string
			target      *LWWRegister[string]
			incoming    Document
			wantChanged bool
			wantValue   string
			wantCounter uint64
			wantWriter  ReplicaID
		}{
			{
				name:        "winner changes target",
				target:      lwwRegisterState(ReplicaID("target"), "old", 1, r1),
				incoming:    lwwRegisterState(ReplicaID("incoming"), "new", 2, r2),
				wantChanged: true,
				wantValue:   "new",
				wantCounter: 2,
				wantWriter:  r2,
			},
			{
				name:        "duplicate winner is no-op",
				target:      lwwRegisterState(ReplicaID("target"), "same", 4, r1),
				incoming:    lwwRegisterState(ReplicaID("incoming"), "same", 4, r1),
				wantChanged: false,
				wantValue:   "same",
				wantCounter: 4,
				wantWriter:  r1,
			},
			{
				name:        "stale winner is no-op",
				target:      lwwRegisterState(ReplicaID("target"), "current", 4, r2),
				incoming:    lwwRegisterState(ReplicaID("incoming"), "stale", 3, r1),
				wantChanged: false,
				wantValue:   "current",
				wantCounter: 4,
				wantWriter:  r2,
			},
			{
				name:        "incompatible document is no-op",
				target:      lwwRegisterState(ReplicaID("target"), "current", 4, r2),
				incoming:    &stubDocument{},
				wantChanged: false,
				wantValue:   "current",
				wantCounter: 4,
				wantWriter:  r2,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				changed := tc.target.Merge(tc.incoming)
				if changed != tc.wantChanged {
					t.Fatalf("Merge changed = %t, want %t", changed, tc.wantChanged)
				}
				assertLWWRegisterState(t, tc.target, tc.wantValue, tc.wantCounter, tc.wantWriter)
			})
		}
	})

	t.Run("extract and apply delta", func(t *testing.T) {
		source := NewLWWRegister[string](r1)
		source.Set("source")

		delta := source.ExtractDelta(VersionVector{})
		if delta == nil {
			t.Fatal("ExtractDelta from empty cursor returned nil")
		}
		if got := delta.Kind(); got != lwwRegisterDeltaKind {
			t.Fatalf("delta.Kind() = %q, want %q", got, lwwRegisterDeltaKind)
		}
		if got := delta.Version(); !got.Equal(source.Version()) {
			t.Fatalf("delta.Version() = %#v, want %#v", got.Counters(), source.Version().Counters())
		}

		target := NewLWWRegister[string](r2)
		if changed := target.ApplyDelta(delta); !changed {
			t.Fatal("ApplyDelta fresh delta changed = false, want true")
		}
		if !target.Equal(source) {
			t.Fatalf("target after ApplyDelta = %#v, want source %#v", target, source)
		}
		if changed := target.ApplyDelta(delta); changed {
			t.Fatal("ApplyDelta duplicate delta changed = true, want false")
		}

		deltaValue, ok := delta.(lwwRegisterDelta[string])
		if !ok {
			t.Fatalf("ExtractDelta returned %T, want lwwRegisterDelta[string]", delta)
		}
		pointerTarget := NewLWWRegister[string](r2)
		if changed := pointerTarget.ApplyDelta(&deltaValue); !changed {
			t.Fatal("ApplyDelta pointer delta changed = false, want true")
		}
		if !pointerTarget.Equal(source) {
			t.Fatalf("pointer target after ApplyDelta = %#v, want source %#v", pointerTarget, source)
		}
		var nilPointerDelta *lwwRegisterDelta[string]
		if changed := pointerTarget.ApplyDelta(nilPointerDelta); changed {
			t.Fatal("ApplyDelta nil pointer delta changed = true, want false")
		}

		newer := NewLWWRegister[string](r2)
		newer.Set("newer-one")
		newer.Set("newer-two")
		if changed := newer.ApplyDelta(delta); changed {
			t.Fatal("ApplyDelta stale delta changed = true, want false")
		}
		assertLWWRegisterState(t, newer, "newer-two", 2, r2)

		if changed := newer.ApplyDelta(nil); changed {
			t.Fatal("ApplyDelta nil delta changed = true, want false")
		}

		otherType := NewLWWRegister[int](r1)
		otherType.Set(1)
		if changed := target.ApplyDelta(otherType.ExtractDelta(VersionVector{})); changed {
			t.Fatal("ApplyDelta incompatible delta changed = true, want false")
		}
	})
}

func TestLWWRegisterExtractDeltaSince(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	register := NewLWWRegister[string](r1)
	register.Set("value")

	tests := []struct {
		name      string
		since     VersionVector
		wantDelta bool
	}{
		{
			name:      "empty cursor needs current winner",
			since:     VersionVector{},
			wantDelta: true,
		},
		{
			name:      "equal cursor is caught up",
			since:     register.Version(),
			wantDelta: false,
		},
		{
			name:      "dominating cursor is caught up",
			since:     NewVersionVector(map[ReplicaID]uint64{r1: 2}),
			wantDelta: false,
		},
		{
			name:      "concurrent cursor still needs current winner",
			since:     NewVersionVector(map[ReplicaID]uint64{r2: 1}),
			wantDelta: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			delta := register.ExtractDelta(tc.since)
			if got := delta != nil; got != tc.wantDelta {
				t.Fatalf("ExtractDelta() present = %t, want %t", got, tc.wantDelta)
			}
			if delta != nil && !delta.Version().Equal(register.Version()) {
				t.Fatalf("delta.Version() = %#v, want %#v", delta.Version().Counters(), register.Version().Counters())
			}
		})
	}
}

func TestLWWRegisterEqual(t *testing.T) {
	r1 := ReplicaID("r1")
	r2 := ReplicaID("r2")

	tests := []struct {
		name  string
		left  *LWWRegister[string]
		right Document
		want  bool
	}{
		{
			name:  "same value timestamp and writer are equal despite different local replica",
			left:  lwwRegisterState(ReplicaID("left-local"), "value", 3, r1),
			right: lwwRegisterState(ReplicaID("right-local"), "value", 3, r1),
			want:  true,
		},
		{
			name:  "different value is not equal",
			left:  lwwRegisterState(ReplicaID("left-local"), "value", 3, r1),
			right: lwwRegisterState(ReplicaID("right-local"), "other", 3, r1),
			want:  false,
		},
		{
			name:  "different timestamp is not equal",
			left:  lwwRegisterState(ReplicaID("left-local"), "value", 3, r1),
			right: lwwRegisterState(ReplicaID("right-local"), "value", 4, r1),
			want:  false,
		},
		{
			name:  "different writer is not equal",
			left:  lwwRegisterState(ReplicaID("left-local"), "value", 3, r1),
			right: lwwRegisterState(ReplicaID("right-local"), "value", 3, r2),
			want:  false,
		},
		{
			name:  "incompatible document is not equal",
			left:  lwwRegisterState(ReplicaID("left-local"), "value", 3, r1),
			right: &stubDocument{},
			want:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.left.Equal(tc.right); got != tc.want {
				t.Fatalf("Equal() = %t, want %t", got, tc.want)
			}
		})
	}

	t.Run("reflect deep equality supports non-comparable values", func(t *testing.T) {
		left := lwwRegisterState(ReplicaID("left-local"), []int{1, 2, 3}, 7, r1)
		right := lwwRegisterState(ReplicaID("right-local"), []int{1, 2, 3}, 7, r1)
		if !left.Equal(right) {
			t.Fatal("Equal() = false for equal slice values; want true via reflect.DeepEqual")
		}
		right.value = []int{1, 2, 4}
		if left.Equal(right) {
			t.Fatal("Equal() = true for different slice values; want false")
		}
	})

	t.Run("reflect deep equality treats NaN values as unequal", func(t *testing.T) {
		left := lwwRegisterState(ReplicaID("left-local"), math.NaN(), 7, r1)
		right := lwwRegisterState(ReplicaID("right-local"), math.NaN(), 7, r1)
		if left.Equal(right) {
			t.Fatal("Equal() = true for NaN values with identical timestamps; want false")
		}
	})
}

func lwwRegisterState[T any](replica ReplicaID, value T, counter uint64, writer ReplicaID) *LWWRegister[T] {
	return &LWWRegister[T]{
		replica:   replica,
		value:     value,
		timestamp: NewTimestamp(counter, writer),
	}
}

func cloneLWWRegister[T any](register *LWWRegister[T]) *LWWRegister[T] {
	return &LWWRegister[T]{
		replica:   register.replica,
		value:     register.value,
		timestamp: register.timestamp,
	}
}

func assertLWWRegisterState[T any](t *testing.T, register *LWWRegister[T], wantValue T, wantCounter uint64, wantWriter ReplicaID) {
	t.Helper()
	if !reflect.DeepEqual(register.Value(), wantValue) {
		t.Fatalf("Value() = %#v, want %#v", register.Value(), wantValue)
	}
	if got := register.Timestamp().Counter(); got != wantCounter {
		t.Fatalf("Timestamp().Counter() = %d, want %d", got, wantCounter)
	}
	if got := register.Writer(); got != wantWriter {
		t.Fatalf("Writer() = %q, want %q", got, wantWriter)
	}
	wantVersion := VersionVector{}
	if wantCounter != 0 {
		wantVersion = NewVersionVector(map[ReplicaID]uint64{wantWriter: wantCounter})
	}
	if got := register.Version(); !got.Equal(wantVersion) {
		t.Fatalf("Version() = %#v, want %#v", got.Counters(), wantVersion.Counters())
	}
}

type stubDocument struct{}

func (s *stubDocument) Merge(Document) bool { return false }

func (s *stubDocument) ExtractDelta(VersionVector) Delta { return nil }

func (s *stubDocument) ApplyDelta(Delta) bool { return false }

func (s *stubDocument) Equal(Document) bool { return false }

func (s *stubDocument) Version() VersionVector { return VersionVector{} }
