package main

import (
	"fmt"

	"github.com/iamseth/yin"
)

func main() {
	// This example creates a real conflict: two replicas write different values
	// without either one seeing the other's write first.
	//
	// A CRDT conflict is not an error. It just means the merge rule must choose a
	// deterministic result so every replica can independently arrive at the same
	// final state.
	leftReplica := yin.ReplicaID("replica-a")
	rightReplica := yin.ReplicaID("replica-b")

	left := yin.NewLWWRegister[string](leftReplica)
	right := yin.NewLWWRegister[string](rightReplica)

	// Both registers start empty, so each first local Set gets Lamport counter 1.
	// Neither write causally includes the other write.
	left.Set("value from replica-a")
	right.Set("value from replica-b")

	// Save the timestamps before merge so we can print why the merge winner was
	// selected. Both counters are 1, so the ReplicaID tie-breaker decides.
	leftBeforeMerge := left.Timestamp()
	rightBeforeMerge := right.Timestamp()

	// Merge copies the winning write from a compatible register into the receiver.
	// It returns true only when the receiver actually changed. Replaying the same
	// state later is a false/no-op, which is useful for idempotent sync code.
	leftChanged := left.Merge(right)
	rightChanged := right.Merge(left)

	// Yin's LWW ordering is Lamport counter first, then ReplicaID. Because both
	// counters are equal, "replica-b" sorts after "replica-a" and wins on every
	// machine, regardless of message order or wall-clock time.
	winner := left.Timestamp()

	fmt.Println("ordering: Lamport counter, then ReplicaID tie-break (no wall-clock time)")
	fmt.Printf("replica-a initial writer: %s\n", leftBeforeMerge.ReplicaID())
	fmt.Printf("replica-a initial counter: %d\n", leftBeforeMerge.Counter())
	fmt.Printf("replica-b initial writer: %s\n", rightBeforeMerge.ReplicaID())
	fmt.Printf("replica-b initial counter: %d\n", rightBeforeMerge.Counter())
	fmt.Printf("initial counters equal: %t\n", leftBeforeMerge.Counter() == rightBeforeMerge.Counter())
	fmt.Printf("merge replica-b into replica-a changed=%t\n", leftChanged)
	fmt.Printf("merge replica-a into replica-b changed=%t\n", rightChanged)
	fmt.Printf("winning value: %s\n", left.Value())
	fmt.Printf("winning writer: %s\n", winner.ReplicaID())
	fmt.Printf("winning counter: %d\n", winner.Counter())

	// Equal should be true after both replicas have seen the same states. This is
	// the convergence property CRDTs are designed to provide.
	fmt.Printf("replicas equal after convergence: %t\n", left.Equal(right))
}
