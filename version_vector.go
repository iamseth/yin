package yin

// VersionVector records the latest counter known for each logical replica.
//
// Missing replicas are equivalent to counter zero. VersionVector is a value
// type: methods that advance or combine vectors return a new vector and leave
// their receivers unchanged, and methods that expose counters return copies.
type VersionVector struct {
	counters map[ReplicaID]uint64
}

// VersionVectorComparison describes the causal relationship between two
// VersionVectors.
type VersionVectorComparison int

const (
	// VersionVectorEqual means both vectors contain the same counters for every
	// replica, treating missing replicas as counter zero.
	VersionVectorEqual VersionVectorComparison = iota
	// VersionVectorDominates means the left vector is greater than or equal to
	// the right vector for every replica and strictly greater for at least one.
	VersionVectorDominates
	// VersionVectorDominatedBy means the left vector is less than or equal to the
	// right vector for every replica and strictly less for at least one.
	VersionVectorDominatedBy
	// VersionVectorConcurrent means neither vector dominates the other.
	VersionVectorConcurrent
)

// String returns a stable name for the comparison result.
func (c VersionVectorComparison) String() string {
	switch c {
	case VersionVectorEqual:
		return "equal"
	case VersionVectorDominates:
		return "dominates"
	case VersionVectorDominatedBy:
		return "dominated-by"
	case VersionVectorConcurrent:
		return "concurrent"
	default:
		return "unknown"
	}
}

// NewVersionVector constructs a vector from counters, copying the input map.
// Zero counters are omitted because they are equivalent to absent replicas.
func NewVersionVector(counters map[ReplicaID]uint64) VersionVector {
	if len(counters) == 0 {
		return VersionVector{}
	}

	clone := make(map[ReplicaID]uint64, len(counters))
	for replica, counter := range counters {
		if counter == 0 {
			continue
		}
		clone[replica] = counter
	}
	if len(clone) == 0 {
		return VersionVector{}
	}
	return VersionVector{counters: clone}
}

// Clone returns an independent copy of v.
func (v VersionVector) Clone() VersionVector {
	return NewVersionVector(v.counters)
}

// Counters returns a copy of v's non-zero per-replica counters.
func (v VersionVector) Counters() map[ReplicaID]uint64 {
	return v.Clone().counters
}

// Get returns the counter known for replica. Missing replicas read as zero.
func (v VersionVector) Get(replica ReplicaID) uint64 {
	if v.counters == nil {
		return 0
	}
	return v.counters[replica]
}

// maxCounter returns the largest counter in v across all replicas, or zero for
// an empty vector.
func (v VersionVector) maxCounter() uint64 {
	var max uint64
	for _, counter := range v.counters {
		if counter > max {
			max = counter
		}
	}
	return max
}

// Increment returns a copy of v with replica's counter advanced by one.
//
// Increment panics if the replica counter is already at uint64's maximum value;
// silently wrapping would violate causal monotonicity.
func (v VersionVector) Increment(replica ReplicaID) VersionVector {
	current := v.Get(replica)
	if current == ^uint64(0) {
		panic("yin: version vector counter overflow")
	}

	next := v.Clone()
	if next.counters == nil {
		next.counters = make(map[ReplicaID]uint64, 1)
	}
	next.counters[replica] = current + 1
	return next
}

// Join returns the pointwise maximum of v and other.
func (v VersionVector) Join(other VersionVector) VersionVector {
	joined := v.Clone()
	for replica, counter := range other.counters {
		if counter == 0 || counter <= joined.Get(replica) {
			continue
		}
		if joined.counters == nil {
			joined.counters = make(map[ReplicaID]uint64, len(other.counters))
		}
		joined.counters[replica] = counter
	}
	return joined
}

// Compare returns the causal relationship between v and other.
func (v VersionVector) Compare(other VersionVector) VersionVectorComparison {
	var leftGreater, rightGreater bool

	for replica, left := range v.counters {
		right := other.Get(replica)
		switch {
		case left > right:
			leftGreater = true
		case left < right:
			rightGreater = true
		}
		if leftGreater && rightGreater {
			return VersionVectorConcurrent
		}
	}

	for replica, right := range other.counters {
		if _, alreadyChecked := v.counters[replica]; alreadyChecked {
			continue
		}
		if right > 0 {
			rightGreater = true
		}
		if leftGreater && rightGreater {
			return VersionVectorConcurrent
		}
	}

	switch {
	case leftGreater:
		return VersionVectorDominates
	case rightGreater:
		return VersionVectorDominatedBy
	default:
		return VersionVectorEqual
	}
}

// Equal reports whether v and other carry the same counters for every replica,
// treating absent replicas as counter zero.
func (v VersionVector) Equal(other VersionVector) bool {
	return v.Compare(other) == VersionVectorEqual
}

// Since returns the per-replica counters from v that are strictly greater than
// those in other. The returned counters are v's current counters, not numeric
// differences, so they can act as a causal cursor for catch-up delta extraction.
func (v VersionVector) Since(other VersionVector) VersionVector {
	if len(v.counters) == 0 {
		return VersionVector{}
	}

	progress := make(map[ReplicaID]uint64)
	for replica, counter := range v.counters {
		if counter > other.Get(replica) {
			progress[replica] = counter
		}
	}
	if len(progress) == 0 {
		return VersionVector{}
	}
	return VersionVector{counters: progress}
}
