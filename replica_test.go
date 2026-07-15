package yin

import "testing"

func TestReplicaIDCompare(t *testing.T) {
	tests := []struct {
		name  string
		left  ReplicaID
		right ReplicaID
		want  int
	}{
		{
			name:  "equal",
			left:  ReplicaID("replica-a"),
			right: ReplicaID("replica-a"),
			want:  0,
		},
		{
			name:  "less by lexicographic byte order",
			left:  ReplicaID("replica-a"),
			right: ReplicaID("replica-b"),
			want:  -1,
		},
		{
			name:  "greater by lexicographic byte order",
			left:  ReplicaID("replica-b"),
			right: ReplicaID("replica-a"),
			want:  1,
		},
		{
			name:  "lexicographic not numeric",
			left:  ReplicaID("replica-10"),
			right: ReplicaID("replica-2"),
			want:  -1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeComparison(tc.left.Compare(tc.right)); got != tc.want {
				t.Fatalf("%q.Compare(%q) = %d, want %d", tc.left, tc.right, got, tc.want)
			}
		})
	}
}

func TestReplicaIDIsComparable(t *testing.T) {
	id := ReplicaID("replica-a")
	seen := map[ReplicaID]bool{id: true}

	if !seen[ReplicaID("replica-a")] {
		t.Fatalf("ReplicaID did not behave as a comparable map key")
	}
}

func normalizeComparison(value int) int {
	switch {
	case value < 0:
		return -1
	case value > 0:
		return 1
	default:
		return 0
	}
}
