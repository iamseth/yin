package yin

// Document is the non-generic orchestration interface implemented by CRDT
// documents.
//
// Concrete document types may be generic internally, but this interface stays
// non-generic so harnesses, routers, and a sync/replication layer can hold
// heterogeneous CRDTs. Merge and Equal provide the whole-state convergence
// oracle; ExtractDelta and ApplyDelta provide the delta catch-up path.
//
// Implementations are not safe for concurrent use; callers must serialize all
// access to a document.
type Document interface {
	// Merge incorporates all state from a compatible whole-state document.
	//
	// Merge returns true only when the receiver's observable state or causal
	// version changed. That changed/no-op signal is the same idempotent ingest
	// signal exposed by ApplyDelta, and lets callers distinguish useful merges
	// from stale replays without a second query.
	//
	// A false return can mean either incompatible type or stale, duplicate, or
	// empty no-op input; the core signal does not distinguish those cases. Callers
	// should ensure type compatibility at routing time.
	Merge(other Document) (changed bool)

	// ExtractDelta returns the reconstructable delta needed to catch a peer up
	// from since to the receiver's current Version.
	//
	// Implementations may return nil when since already dominates or equals the
	// receiver's causal state. The returned Delta must carry enough concrete
	// state for ApplyDelta on a compatible document to reproduce the missing
	// update without consulting the source document again.
	ExtractDelta(since VersionVector) Delta

	// ApplyDelta ingests a delta produced by ExtractDelta for a compatible
	// document kind.
	//
	// ApplyDelta returns true only when the receiver's observable state or causal
	// version changed. Stale, duplicate, or empty deltas should be idempotent
	// no-ops that return false, giving replication consumers a single changed/no-op ingest signal.
	//
	// A false return can mean either incompatible type or stale, duplicate, or
	// empty no-op input; the core signal does not distinguish those cases. Callers
	// should ensure type compatibility at routing time.
	ApplyDelta(d Delta) (changed bool)

	// Equal reports whether two compatible documents have the same complete CRDT
	// state according to the concrete implementation.
	//
	// This is stronger than equality of a user-visible projection: concrete
	// implementations may compare tombstones, timestamps, causal coverage, and
	// value-specific details. The convergence harness uses Merge plus Equal as
	// the whole-state oracle; callers should consult the concrete document type
	// for its exact equality semantics.
	Equal(other Document) bool

	// Version returns the document's current causal version.
	//
	// Callers pass this VersionVector to ExtractDelta to request catch-up from a
	// known cursor, and implementations should return a value that cannot be used
	// to mutate the document's internal state.
	Version() VersionVector
}
