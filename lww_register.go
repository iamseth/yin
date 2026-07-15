package yin

import "reflect"

const lwwRegisterDeltaKind = "lww-register"

// LWWRegister is a last-writer-wins register for values of type T.
//
// Local writes use Lamport timestamps issued by replica. Conflicting writes are
// ordered by Timestamp.Compare (counter, then issuing ReplicaID), making merge
// and delta apply deterministic without consulting wall-clock time.
//
// Generic values are stored and returned as-is. Callers using mutable value
// types such as slices, maps, or pointers must treat them as immutable once they
// cross the register API boundary.
type LWWRegister[T any] struct {
	replica   ReplicaID
	value     T
	timestamp Timestamp
}

var _ Document = (*LWWRegister[int])(nil)

// NewLWWRegister constructs an empty register whose future local writes are
// issued by replica. It does not validate replica; use a non-empty ID if deltas
// from the register will be JSON-encoded.
func NewLWWRegister[T any](replica ReplicaID) *LWWRegister[T] {
	return &LWWRegister[T]{replica: replica}
}

// Set applies a local write to the register.
//
// The new timestamp's counter is max(seen)+1. Because an LWW register retains
// only the current winning write, and losing writes never have a greater
// Lamport counter than that winner, the current timestamp is the maximum seen
// counter needed for the next local write. Value is stored as-is and must be
// treated as immutable by the caller after Set returns.
func (r *LWWRegister[T]) Set(value T) {
	r.value = value
	r.timestamp = r.timestamp.Advance(r.timestamp, r.replica)
}

// Value returns the register's current value. Mutable values must be treated as
// read-only by callers.
func (r *LWWRegister[T]) Value() T {
	return r.value
}

// Timestamp returns the timestamp of the current winning write.
func (r *LWWRegister[T]) Timestamp() Timestamp {
	return r.timestamp
}

// Writer returns the ReplicaID that issued the current winning write.
func (r *LWWRegister[T]) Writer() ReplicaID {
	return r.timestamp.ReplicaID()
}

// Merge incorporates the winning write from a compatible LWW register.
func (r *LWWRegister[T]) Merge(other Document) (changed bool) {
	otherRegister, ok := other.(*LWWRegister[T])
	if !ok || otherRegister == nil {
		return false
	}
	return r.applyWrite(otherRegister.value, otherRegister.timestamp)
}

// ExtractDelta returns the current winning write when since does not already
// dominate it. A nil delta means since is already caught up for this register's
// retained LWW state.
func (r *LWWRegister[T]) ExtractDelta(since VersionVector) Delta {
	current := r.Version()
	switch since.Compare(current) {
	case VersionVectorEqual, VersionVectorDominates:
		return nil
	default:
		return lwwRegisterDelta[T]{
			value:     r.value,
			timestamp: r.timestamp,
		}
	}
}

// ApplyDelta incorporates a compatible LWW register delta.
func (r *LWWRegister[T]) ApplyDelta(d Delta) (changed bool) {
	if d == nil {
		return false
	}

	switch delta := d.(type) {
	case lwwRegisterDelta[T]:
		return r.applyWrite(delta.value, delta.timestamp)
	case *lwwRegisterDelta[T]:
		if delta == nil {
			return false
		}
		return r.applyWrite(delta.value, delta.timestamp)
	default:
		return false
	}
}

// Equal reports whether other is a compatible LWW register with the same value
// and timestamp. Values are compared with reflect.DeepEqual so the concrete
// register can remain LWWRegister[T any]. Under reflect.DeepEqual NaN semantics,
// registers holding NaN with identical timestamps report Equal == false.
func (r *LWWRegister[T]) Equal(other Document) bool {
	otherRegister, ok := other.(*LWWRegister[T])
	if !ok || otherRegister == nil {
		return false
	}
	return r.timestamp == otherRegister.timestamp &&
		reflect.DeepEqual(r.value, otherRegister.value)
}

// Version returns the causal version of the current winning write.
func (r *LWWRegister[T]) Version() VersionVector {
	return lwwVersion(r.timestamp)
}

func (r *LWWRegister[T]) applyWrite(value T, timestamp Timestamp) (changed bool) {
	if timestamp.Compare(r.timestamp) <= 0 {
		return false
	}

	r.value = value
	r.timestamp = timestamp
	return true
}

type lwwRegisterDelta[T any] struct {
	value     T
	timestamp Timestamp
}

func (d lwwRegisterDelta[T]) Kind() string {
	return lwwRegisterDeltaKind
}

func (d lwwRegisterDelta[T]) Version() VersionVector {
	return lwwVersion(d.timestamp)
}
