package yin

import (
	"fmt"
	"math/rand"
	"testing"
)

type lwwRegisterWrite struct {
	Value string
}

type expectedLWWWinner struct {
	Value   string
	Counter uint64
	Writer  ReplicaID
}

func TestLWWRegisterConvergesUnderHarness(t *testing.T) {
	const replicas = 5
	seeds := []int64{0x1_006_aa01, 0x1_006_aa02, 0x1_006_aa03}

	replicaIDs := make([]ReplicaID, replicas)
	for i := range replicaIDs {
		replicaIDs[i] = harnessReplicaID("lww-register", i)
	}

	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed-%x", seed), func(t *testing.T) {
			cfg := convergenceConfig[lwwRegisterWrite]{
				name:        "LWWRegister",
				seed:        seed,
				replicas:    replicas,
				operations:  128,
				mergeRounds: 3,
				newReplica: func(replica int) Document {
					return NewLWWRegister[string](harnessReplicaID("lww-register", replica))
				},
				generateOp: func(r *rand.Rand, step int, replica int) lwwRegisterWrite {
					return lwwRegisterWrite{Value: fmt.Sprintf("value-r%02d-step%03d-%04d", replica, step, r.Intn(10_000))}
				},
				apply: func(replica Document, op lwwRegisterWrite) {
					replica.(*LWWRegister[string]).Set(op.Value)
				},
			}

			result, err := runConvergenceHarness(cfg)
			if err != nil {
				t.Fatalf("LWWRegister did not converge under mixed merge/delta harness: %v", err)
			}

			winner := deterministicLWWWinner(result.History, result.ApplyOrder, replicaIDs)
			oracle, ok := result.Oracle.(*LWWRegister[string])
			if !ok {
				t.Fatalf("oracle has type %T, want *LWWRegister[string]", result.Oracle)
			}
			assertLWWRegisterState(t, oracle, winner.Value, winner.Counter, winner.Writer)

			for i, replica := range result.Replicas {
				t.Run(fmt.Sprintf("replica-%d", i), func(t *testing.T) {
					register, ok := replica.(*LWWRegister[string])
					if !ok {
						t.Fatalf("replica has type %T, want *LWWRegister[string]", replica)
					}
					assertLWWRegisterState(t, register, winner.Value, winner.Counter, winner.Writer)
				})
			}
		})
	}
}

func deterministicLWWWinner(history []historyEntry[lwwRegisterWrite], applyOrder []int, replicaIDs []ReplicaID) expectedLWWWinner {
	counters := make([]uint64, len(replicaIDs))
	values := make([]string, len(replicaIDs))
	written := make([]bool, len(replicaIDs))

	for _, historyIndex := range applyOrder {
		entry := history[historyIndex]
		counters[entry.Replica]++
		values[entry.Replica] = entry.Op.Value
		written[entry.Replica] = true
	}

	var winner expectedLWWWinner
	for replica, counter := range counters {
		if !written[replica] {
			continue
		}
		writer := replicaIDs[replica]
		if counter > winner.Counter || (counter == winner.Counter && writer.Compare(winner.Writer) > 0) {
			winner = expectedLWWWinner{
				Value:   values[replica],
				Counter: counter,
				Writer:  writer,
			}
		}
	}
	return winner
}
