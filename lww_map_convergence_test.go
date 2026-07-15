package yin

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

type lwwMapOperationKind string

const (
	lwwMapSetOperation    lwwMapOperationKind = "set"
	lwwMapDeleteOperation lwwMapOperationKind = "delete"
)

type lwwMapOperation struct {
	Kind  lwwMapOperationKind
	Key   string
	Value string
}

type expectedLWWMapEntry struct {
	Value   string
	Deleted bool
	Counter uint64
	Writer  ReplicaID
}

type appliedLWWMapOperation struct {
	Kind    lwwMapOperationKind
	Key     string
	Counter uint64
	Writer  ReplicaID
}

type lwwMapHistoryStats struct {
	SawSet                       bool
	SawDelete                    bool
	SawStaleSetHiddenByTombstone bool
}

func TestLWWMapConvergesUnderHarness(t *testing.T) {
	const replicas = 5
	seeds := []int64{0x1_005_aa01, 0x1_005_aa02, 0x1_005_aa03, 0x1_005_aa04}
	keys := []string{"alpha", "beta", "gamma"}
	values := []string{"red", "green", "blue", "gold"}

	replicaIDs := make([]ReplicaID, replicas)
	for i := range replicaIDs {
		replicaIDs[i] = harnessReplicaID("lww-map", i)
	}

	coveredTombstone := false
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed-%x", seed), func(t *testing.T) {
			cfg := convergenceConfig[lwwMapOperation]{
				name:        "LWWMap",
				seed:        seed,
				replicas:    replicas,
				operations:  160,
				mergeRounds: 4,
				newReplica: func(replica int) Document {
					return NewLWWMap[string](harnessReplicaID("lww-map", replica))
				},
				generateOp: func(r *rand.Rand, step int, replica int) lwwMapOperation {
					key := keys[(step+replica+r.Intn(len(keys)))%len(keys)]
					if step%4 == 3 || (step%11 == 0 && replica%2 == 1) {
						return lwwMapOperation{Kind: lwwMapDeleteOperation, Key: key}
					}

					value := values[(step+replica+r.Intn(len(values)))%len(values)]
					return lwwMapOperation{Kind: lwwMapSetOperation, Key: key, Value: value}
				},
				apply: func(replica Document, op lwwMapOperation) {
					m := replica.(*LWWMap[string])
					switch op.Kind {
					case lwwMapSetOperation:
						m.Set(op.Key, op.Value)
					case lwwMapDeleteOperation:
						m.Delete(op.Key)
					default:
						panic(fmt.Sprintf("unknown LWWMap operation kind %q", op.Kind))
					}
				},
			}

			result, err := runConvergenceHarness(cfg)
			if err != nil {
				t.Fatalf("LWWMap did not converge under mixed merge/delta harness: %v", err)
			}

			expected, expectedVersion, stats := deterministicLWWMapState(result.History, result.ApplyOrder, replicaIDs)
			if !stats.SawSet || !stats.SawDelete {
				t.Fatalf("generated history did not include both operation kinds: saw set=%t delete=%t", stats.SawSet, stats.SawDelete)
			}
			if stats.SawStaleSetHiddenByTombstone {
				coveredTombstone = true
			}

			oracle, ok := result.Oracle.(*LWWMap[string])
			if !ok {
				t.Fatalf("oracle has type %T, want *LWWMap[string]", result.Oracle)
			}
			assertLWWMapPublicState(t, oracle, expected, expectedVersion)

			for i, replica := range result.Replicas {
				t.Run(fmt.Sprintf("replica-%d", i), func(t *testing.T) {
					if !documentsEqual(result.Oracle, replica) {
						t.Fatal("replica does not equal oracle after convergence harness completed")
					}
					m, ok := replica.(*LWWMap[string])
					if !ok {
						t.Fatalf("replica has type %T, want *LWWMap[string]", replica)
					}
					assertLWWMapPublicState(t, m, expected, expectedVersion)
				})
			}
		})
	}

	if !coveredTombstone {
		t.Fatal("generated LWWMap histories did not include a stale set hidden by a winning tombstone")
	}
}

func deterministicLWWMapState(history []historyEntry[lwwMapOperation], applyOrder []int, replicaIDs []ReplicaID) (map[string]expectedLWWMapEntry, VersionVector, lwwMapHistoryStats) {
	counters := make([]uint64, len(replicaIDs))
	expected := make(map[string]expectedLWWMapEntry)
	applied := make([]appliedLWWMapOperation, 0, len(applyOrder))
	var stats lwwMapHistoryStats

	for _, historyIndex := range applyOrder {
		entry := history[historyIndex]
		counters[entry.Replica]++
		writer := replicaIDs[entry.Replica]
		candidate := expectedLWWMapEntry{
			Value:   entry.Op.Value,
			Deleted: entry.Op.Kind == lwwMapDeleteOperation,
			Counter: counters[entry.Replica],
			Writer:  writer,
		}
		if candidate.Deleted {
			candidate.Value = ""
		}

		switch entry.Op.Kind {
		case lwwMapSetOperation:
			stats.SawSet = true
		case lwwMapDeleteOperation:
			stats.SawDelete = true
		}

		current, exists := expected[entry.Op.Key]
		if !exists || compareExpectedLWWMapEntries(candidate, current) > 0 {
			expected[entry.Op.Key] = candidate
		}
		applied = append(applied, appliedLWWMapOperation{
			Kind:    entry.Op.Kind,
			Key:     entry.Op.Key,
			Counter: candidate.Counter,
			Writer:  candidate.Writer,
		})
	}

	for _, op := range applied {
		winner, exists := expected[op.Key]
		if exists && winner.Deleted && op.Kind == lwwMapSetOperation && compareExpectedLWWMapTimestamp(op.Counter, op.Writer, winner.Counter, winner.Writer) < 0 {
			stats.SawStaleSetHiddenByTombstone = true
			break
		}
	}

	versionCounters := make(map[ReplicaID]uint64, len(replicaIDs))
	for replica, counter := range counters {
		if counter == 0 {
			continue
		}
		versionCounters[replicaIDs[replica]] = counter
	}
	return expected, NewVersionVector(versionCounters), stats
}

func compareExpectedLWWMapEntries(left, right expectedLWWMapEntry) int {
	return compareExpectedLWWMapTimestamp(left.Counter, left.Writer, right.Counter, right.Writer)
}

func compareExpectedLWWMapTimestamp(leftCounter uint64, leftWriter ReplicaID, rightCounter uint64, rightWriter ReplicaID) int {
	return NewTimestamp(leftCounter, leftWriter).Compare(NewTimestamp(rightCounter, rightWriter))
}

func assertLWWMapPublicState(t *testing.T, m *LWWMap[string], expected map[string]expectedLWWMapEntry, expectedVersion VersionVector) {
	t.Helper()
	wantEntries := make(map[string]string)
	for key, entry := range expected {
		if entry.Deleted {
			if got, ok := m.Get(key); ok || got != "" {
				t.Fatalf("Get(%q) after winning tombstone = (%q, %t), want zero value and false", key, got, ok)
			}
			continue
		}

		wantEntries[key] = entry.Value
		if got, ok := m.Get(key); !ok || got != entry.Value {
			t.Fatalf("Get(%q) = (%q, %t), want (%q, true)", key, got, ok, entry.Value)
		}
	}

	if got := m.Entries(); !reflect.DeepEqual(got, wantEntries) {
		t.Fatalf("Entries() = %#v, want %#v", got, wantEntries)
	}
	if got := m.Version(); !got.Equal(expectedVersion) {
		t.Fatalf("Version() = %#v, want %#v", got.Counters(), expectedVersion.Counters())
	}
}
