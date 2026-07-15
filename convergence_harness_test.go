package yin

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
)

// operationApplier applies a generated operation to one replica. Keeping this
// as a closure lets each test document expose only the local mutation it needs
// while the harness owns history generation, shuffling, merge/delta exchange,
// and convergence checks through the public Document interface.
type operationApplier[O any] func(replica Document, op O)

type convergenceConfig[O any] struct {
	name        string
	seed        int64
	replicas    int
	operations  int
	mergeRounds int

	newReplica func(replica int) Document
	generateOp func(r *rand.Rand, step int, replica int) O
	apply      operationApplier[O]
}

type convergenceResult[O any] struct {
	Replicas   []Document
	Oracle     Document
	History    []historyEntry[O]
	ApplyOrder []int
	SyncTrace  []syncEvent
}

type historyEntry[O any] struct {
	Step    int
	Replica int
	Op      O
}

type syncEvent struct {
	Round         int
	From          int
	To            int
	Kind          string
	Changed       bool
	DeltaKind     string
	DeltaVersion  VersionVector
	ReplayChanged bool
}

func runConvergenceHarness[O any](cfg convergenceConfig[O]) (*convergenceResult[O], error) {
	if cfg.replicas < 2 {
		return nil, fmt.Errorf("%s: replicas must be >= 2", cfg.name)
	}
	if cfg.operations < cfg.replicas {
		return nil, fmt.Errorf("%s: operations must be >= replicas", cfg.name)
	}
	if cfg.mergeRounds < 1 {
		return nil, fmt.Errorf("%s: mergeRounds must be >= 1", cfg.name)
	}
	if cfg.newReplica == nil || cfg.generateOp == nil || cfg.apply == nil {
		return nil, fmt.Errorf("%s: convergence harness requires replica factory, op generator, and applier", cfg.name)
	}

	rng := rand.New(rand.NewSource(cfg.seed))
	replicas := make([]Document, cfg.replicas)
	for i := range replicas {
		replicas[i] = cfg.newReplica(i)
		if replicas[i] == nil {
			return nil, fmt.Errorf("%s: replica factory returned nil for replica %d", cfg.name, i)
		}
	}

	history := make([]historyEntry[O], cfg.operations)
	for step := range history {
		replica := rng.Intn(cfg.replicas)
		if step < cfg.replicas {
			// Force every replica to receive at least one local operation so the
			// generated history is genuinely concurrent.
			replica = step
		}
		history[step] = historyEntry[O]{
			Step:    step,
			Replica: replica,
			Op:      cfg.generateOp(rng, step, replica),
		}
	}

	applyOrder := rng.Perm(len(history))
	for _, historyIndex := range applyOrder {
		entry := history[historyIndex]
		cfg.apply(replicas[entry.Replica], entry.Op)
	}

	syncTrace := make([]syncEvent, 0, cfg.mergeRounds*cfg.replicas*(cfg.replicas-1))
	if err := verifyWholeStateMergeLaws(cfg, replicas); err != nil {
		return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "%v", err)
	}

	oracle := wholeStateOracle(cfg, replicas)

	for round := 0; round < cfg.mergeRounds; round++ {
		directions := directedPairs(cfg.replicas)
		rng.Shuffle(len(directions), func(i, j int) {
			directions[i], directions[j] = directions[j], directions[i]
		})

		for _, direction := range directions {
			if rng.Intn(2) == 0 {
				changed := replicas[direction.to].Merge(replicas[direction.from])
				syncTrace = append(syncTrace, syncEvent{
					Round:   round,
					From:    direction.from,
					To:      direction.to,
					Kind:    "merge",
					Changed: changed,
				})
				continue
			}

			delta := replicas[direction.from].ExtractDelta(replicas[direction.to].Version())
			changed := replicas[direction.to].ApplyDelta(delta)
			replayChanged := replicas[direction.to].ApplyDelta(delta)
			syncTrace = append(syncTrace, deltaSyncEvent(round, direction, delta, changed, replayChanged))
			if replayChanged {
				return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "delta replay changed replica %d after applying delta from replica %d", direction.to, direction.from)
			}
		}
	}

	for i := range replicas {
		if !documentsEqual(oracle, replicas[i]) {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "replica %d does not equal whole-state merge oracle after mixed sync", i)
		}
	}

	// A converged document must remain stable when both exchange paths are
	// replayed between already-equal replicas. This checks whole-state merge and
	// delta ingest idempotence after the randomized communication schedule.
	for _, direction := range directedPairs(cfg.replicas) {
		changed := replicas[direction.to].Merge(replicas[direction.from])
		syncTrace = append(syncTrace, syncEvent{
			Round:   cfg.mergeRounds,
			From:    direction.from,
			To:      direction.to,
			Kind:    "final-merge-idempotence",
			Changed: changed,
		})
		if changed {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "idempotence check changed replica %d when merging replica %d", direction.to, direction.from)
		}
		if !documentsEqual(oracle, replicas[direction.to]) {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "idempotence merge made replica %d diverge from oracle", direction.to)
		}

		delta := replicas[direction.from].ExtractDelta(replicas[direction.to].Version())
		changed = replicas[direction.to].ApplyDelta(delta)
		replayChanged := replicas[direction.to].ApplyDelta(delta)
		syncTrace = append(syncTrace, deltaSyncEvent(cfg.mergeRounds, direction, delta, changed, replayChanged))
		if changed {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "idempotence check changed replica %d when applying delta from replica %d", direction.to, direction.from)
		}
		if replayChanged {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "idempotence replay changed replica %d when applying delta from replica %d", direction.to, direction.from)
		}
		if !documentsEqual(oracle, replicas[direction.to]) {
			return nil, convergenceFailure(cfg, history, applyOrder, syncTrace, "idempotence delta made replica %d diverge from oracle", direction.to)
		}
	}

	return &convergenceResult[O]{
		Replicas:   replicas,
		Oracle:     oracle,
		History:    history,
		ApplyOrder: applyOrder,
		SyncTrace:  syncTrace,
	}, nil
}

func verifyWholeStateMergeLaws[O any](cfg convergenceConfig[O], documents []Document) error {
	newScratch := scratchDocumentFactory(cfg)

	for i, document := range documents {
		want := newScratch()
		want.Merge(document)

		got := newScratch()
		got.Merge(document)
		if changed := got.Merge(document); changed {
			return fmt.Errorf("whole-state merge idempotence failed for replica %d: second merge changed", i)
		}
		if !documentsEqual(want, got) {
			return fmt.Errorf("whole-state merge idempotence failed for replica %d: repeated merge changed state", i)
		}
	}

	for i := range documents {
		for j := i + 1; j < len(documents); j++ {
			left := newScratch()
			left.Merge(documents[i])
			left.Merge(documents[j])

			right := newScratch()
			right.Merge(documents[j])
			right.Merge(documents[i])

			if !documentsEqual(left, right) {
				return fmt.Errorf("whole-state merge commutativity failed for replicas %d and %d", i, j)
			}
		}
	}

	for i := range documents {
		for j := range documents {
			if j == i {
				continue
			}
			for k := range documents {
				if k == i || k == j {
					continue
				}

				ab := newScratch()
				ab.Merge(documents[i])
				ab.Merge(documents[j])
				left := newScratch()
				left.Merge(ab)
				left.Merge(documents[k])

				bc := newScratch()
				bc.Merge(documents[j])
				bc.Merge(documents[k])
				right := newScratch()
				right.Merge(documents[i])
				right.Merge(bc)

				if !documentsEqual(left, right) {
					return fmt.Errorf("whole-state merge associativity failed for replicas %d, %d, and %d", i, j, k)
				}
			}
		}
	}

	return nil
}

func scratchDocumentFactory[O any](cfg convergenceConfig[O]) func() Document {
	nextReplica := cfg.replicas
	return func() Document {
		document := cfg.newReplica(nextReplica)
		nextReplica++
		return document
	}
}

func wholeStateOracle[O any](cfg convergenceConfig[O], documents []Document) Document {
	oracle := cfg.newReplica(cfg.replicas + 10_000)
	for _, document := range documents {
		oracle.Merge(document)
	}
	return oracle
}

func documentsEqual(left, right Document) bool {
	return left.Equal(right) && right.Equal(left)
}

func deltaSyncEvent(round int, direction directedPair, delta Delta, changed bool, replayChanged bool) syncEvent {
	event := syncEvent{
		Round:         round,
		From:          direction.from,
		To:            direction.to,
		Kind:          "delta",
		Changed:       changed,
		DeltaKind:     "<nil>",
		ReplayChanged: replayChanged,
	}
	if delta != nil {
		event.DeltaKind = delta.Kind()
		event.DeltaVersion = delta.Version()
	}
	return event
}

type directedPair struct {
	from int
	to   int
}

func directedPairs(replicas int) []directedPair {
	pairs := make([]directedPair, 0, replicas*(replicas-1))
	for from := 0; from < replicas; from++ {
		for to := 0; to < replicas; to++ {
			if from == to {
				continue
			}
			pairs = append(pairs, directedPair{from: from, to: to})
		}
	}
	return pairs
}

func convergenceFailure[O any](cfg convergenceConfig[O], history []historyEntry[O], applyOrder []int, syncTrace []syncEvent, format string, args ...any) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", cfg.name, fmt.Sprintf(format, args...))
	fmt.Fprintf(&b, "\nseed: %d", cfg.seed)
	fmt.Fprintf(&b, "\nhistory:%s", formatHistory(history))
	fmt.Fprintf(&b, "\napply_order: %v", applyOrder)
	fmt.Fprintf(&b, "\nsync_trace:%s", formatSyncTrace(syncTrace))
	return fmt.Errorf("%s", b.String())
}

func formatHistory[O any](history []historyEntry[O]) string {
	var b strings.Builder
	for _, entry := range history {
		fmt.Fprintf(&b, "\n  step=%d replica=%d op=%#v", entry.Step, entry.Replica, entry.Op)
	}
	return b.String()
}

func formatSyncTrace(trace []syncEvent) string {
	var b strings.Builder
	for _, event := range trace {
		fmt.Fprintf(&b, "\n  round=%d kind=%s from=%d to=%d changed=%t", event.Round, event.Kind, event.From, event.To, event.Changed)
		if event.Kind == "delta" {
			fmt.Fprintf(&b, " delta_kind=%s delta_version=%s replay_changed=%t", event.DeltaKind, formatVersionVector(event.DeltaVersion), event.ReplayChanged)
		}
	}
	return b.String()
}

func formatVersionVector(version VersionVector) string {
	counters := version.Counters()
	if len(counters) == 0 {
		return "{}"
	}

	replicas := make([]ReplicaID, 0, len(counters))
	for replica := range counters {
		replicas = append(replicas, replica)
	}
	sort.Slice(replicas, func(i, j int) bool {
		return replicas[i].Compare(replicas[j]) < 0
	})

	var b strings.Builder
	b.WriteByte('{')
	for i, replica := range replicas {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s:%d", replica, counters[replica])
	}
	b.WriteByte('}')
	return b.String()
}

func harnessReplicaID(prefix string, replica int) ReplicaID {
	return ReplicaID(fmt.Sprintf("%s-%04d", prefix, replica))
}
