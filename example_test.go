package yin_test

import (
	"encoding/json"
	"fmt"

	"github.com/iamseth/yin"
)

func ExampleLWWRegister_Set() {
	register := yin.NewLWWRegister[string](yin.ReplicaID("replica-a"))

	register.Set("ready")

	fmt.Println(register.Value())
	fmt.Println(register.Writer())
	fmt.Println(register.Timestamp().Counter())

	// Output:
	// ready
	// replica-a
	// 1
}

func ExampleLWWRegister_Merge() {
	left := yin.NewLWWRegister[string](yin.ReplicaID("replica-a"))
	right := yin.NewLWWRegister[string](yin.ReplicaID("replica-b"))

	left.Set("from a")
	right.Set("from b")

	changed := left.Merge(right)
	duplicate := left.Merge(right)

	fmt.Println(changed)
	fmt.Println(duplicate)
	fmt.Println(left.Value())
	fmt.Println(left.Equal(right))

	// Output:
	// true
	// false
	// from b
	// true
}

func ExampleLWWRegister_ExtractDelta() {
	sourceReplica := yin.ReplicaID("replica-a")
	source := yin.NewLWWRegister[string](sourceReplica)
	target := yin.NewLWWRegister[string](yin.ReplicaID("replica-b"))

	source.Set("v1")

	delta := source.ExtractDelta(target.Version())

	fmt.Println(delta.Kind())
	fmt.Println(delta.Version().Get(sourceReplica))
	fmt.Println(source.ExtractDelta(source.Version()) == nil)

	// Output:
	// lww-register
	// 1
	// true
}

func ExampleLWWRegister_ApplyDelta() {
	source := yin.NewLWWRegister[string](yin.ReplicaID("replica-a"))
	target := yin.NewLWWRegister[string](yin.ReplicaID("replica-b"))

	source.Set("v1")
	delta := source.ExtractDelta(target.Version())

	first := target.ApplyDelta(delta)
	duplicate := target.ApplyDelta(delta)

	fmt.Println(first)
	fmt.Println(duplicate)
	fmt.Println(target.Value())
	fmt.Println(target.Version().Equal(source.Version()))

	// Output:
	// true
	// false
	// v1
	// true
}

func ExampleLWWMap_Merge() {
	left := yin.NewLWWMap[string](yin.ReplicaID("replica-a"))
	right := yin.NewLWWMap[string](yin.ReplicaID("replica-b"))

	left.Set("title", "draft")
	right.Set("status", "review")

	fmt.Println(left.Merge(right))
	fmt.Println(right.Merge(left))

	title, _ := left.Get("title")
	status, _ := left.Get("status")
	fmt.Println(title, status)
	fmt.Println(left.Equal(right))

	// Output:
	// true
	// true
	// draft review
	// true
}

func ExampleLWWMap_Delete() {
	source := yin.NewLWWMap[string](yin.ReplicaID("replica-a"))
	lagging := yin.NewLWWMap[string](yin.ReplicaID("replica-b"))

	source.Set("title", "draft")
	lagging.Merge(source)
	source.Delete("title")

	fmt.Println(source.Merge(lagging))
	fmt.Println(lagging.Merge(source))
	fmt.Println(lagging.Merge(source))

	_, ok := lagging.Get("title")
	fmt.Println(ok)

	// Output:
	// false
	// true
	// false
	// false
}

func ExampleLWWMap_kanbanEntityMap() {
	desk := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-a"))
	laptop := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-b"))

	desk.Set("column:todo", json.RawMessage(`{"title":"Todo"}`))
	desk.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"todo","pos":"1000"}`))
	desk.Set("card:2", json.RawMessage(`{"title":"Review notes","column":"todo","pos":"2000"}`))
	laptop.Merge(desk)

	desk.Set("card:1", json.RawMessage(`{"title":"Polish proposal","column":"todo","pos":"1000"}`))
	laptop.Set("card:2", json.RawMessage(`{"title":"Review notes","column":"todo","pos":"3000"}`))

	desk.Merge(laptop)
	laptop.Merge(desk)

	out, err := yin.MarshalJSONObject(desk)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	fmt.Println(desk.Equal(laptop))

	// Output:
	// {"card:1":{"title":"Polish proposal","column":"todo","pos":"1000"},"card:2":{"title":"Review notes","column":"todo","pos":"3000"},"column:todo":{"title":"Todo"}}
	// true
}

func ExampleLWWMap_kanbanSameEntityConflict() {
	desk := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-a"))
	laptop := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-b"))

	desk.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"todo","pos":"1000"}`))
	laptop.Merge(desk)

	// These concurrent writes both replace the same top-level entity key.
	// Their Lamport counters tie, so the ReplicaID tie-break makes replica-b win.
	desk.Set("card:1", json.RawMessage(`{"title":"Polish proposal","column":"todo","pos":"1000"}`))
	laptop.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"doing","pos":"2000"}`))

	desk.Merge(laptop)
	laptop.Merge(desk)

	out, err := yin.MarshalJSONObject(desk)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	fmt.Println(desk.Equal(laptop))

	// Output:
	// {"card:1":{"title":"Draft proposal","column":"doing","pos":"2000"}}
	// true
}

func ExampleLWWMap_chatLogShape() {
	phone := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-a"))
	laptop := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-b"))

	phone.Set("room:general", json.RawMessage(`{"title":"General"}`))
	laptop.Merge(phone)

	// Each appended message gets an application-chosen unique top-level key,
	// so concurrent appends do not contend for the same LWW record.
	phone.Set("msg:general:1", json.RawMessage(`{"author":"ada","body":"hello"}`))
	laptop.Set("msg:general:2", json.RawMessage(`{"author":"ben","body":"hi"}`))

	phone.Merge(laptop)
	laptop.Merge(phone)

	out, err := yin.MarshalJSONObject(phone)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(out))
	fmt.Println(phone.Equal(laptop))

	// Output:
	// {"msg:general:1":{"author":"ada","body":"hello"},"msg:general:2":{"author":"ben","body":"hi"},"room:general":{"title":"General"}}
	// true
}

func ExampleJSONLWWMapDeltaCodec_jsonObjectFlow() {
	codec := yin.NewJSONLWWMapDeltaCodec[json.RawMessage]()
	left, err := yin.ParseJSONObject(yin.ReplicaID("replica-a"), []byte(`{"title":"draft"}`))
	if err != nil {
		panic(err)
	}
	right := yin.NewLWWMap[json.RawMessage](yin.ReplicaID("replica-b"))

	initialBytes, err := codec.EncodeDelta(left.ExtractDelta(right.Version()))
	if err != nil {
		panic(err)
	}
	initialDelta, err := codec.DecodeDelta(initialBytes)
	if err != nil {
		panic(err)
	}
	right.ApplyDelta(initialDelta)

	left.Set("status", json.RawMessage(`"review"`))
	right.Set("author", json.RawMessage(`"Lin"`))

	fromRightBytes, err := codec.EncodeDelta(right.ExtractDelta(left.Version()))
	if err != nil {
		panic(err)
	}
	fromRight, err := codec.DecodeDelta(fromRightBytes)
	if err != nil {
		panic(err)
	}
	left.ApplyDelta(fromRight)

	fromLeftBytes, err := codec.EncodeDelta(left.ExtractDelta(right.Version()))
	if err != nil {
		panic(err)
	}
	fromLeft, err := codec.DecodeDelta(fromLeftBytes)
	if err != nil {
		panic(err)
	}
	right.ApplyDelta(fromLeft)

	merged, err := yin.MarshalJSONObject(left)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(merged))
	fmt.Println(left.Equal(right))

	// Output:
	// {"author":"Lin","status":"review","title":"draft"}
	// true
}

func ExampleMarshalLWWMapSnapshotJSON_wholeStateFallback() {
	sourceReplica := yin.ReplicaID("replica-a")
	behindReplica := yin.ReplicaID("replica-b")

	source := yin.NewLWWMap[json.RawMessage](sourceReplica)
	source.Set("card:1", json.RawMessage(`{"title":"draft"}`))
	source.Set("card:old", json.RawMessage(`{"title":"remove"}`))
	source.Delete("card:old")

	behind := yin.NewLWWMap[json.RawMessage](behindReplica)

	snapshotBytes, err := yin.MarshalLWWMapSnapshotJSON(source)
	if err != nil {
		panic(err)
	}
	snapshot, err := yin.UnmarshalLWWMapSnapshotJSON(behindReplica, snapshotBytes)
	if err != nil {
		panic(err)
	}
	fmt.Println(behind.Merge(snapshot))
	fmt.Println(source.ExtractDelta(behind.Version()) == nil) // already caught up

	source.Set("card:2", json.RawMessage(`{"title":"later"}`))
	catchUp := source.ExtractDelta(behind.Version())
	if catchUp == nil {
		panic("expected catch-up delta after source write")
	}
	codec := yin.NewJSONLWWMapDeltaCodec[json.RawMessage]()
	deltaBytes, err := codec.EncodeDelta(catchUp)
	if err != nil {
		panic(err)
	}
	delta, err := codec.DecodeDelta(deltaBytes)
	if err != nil {
		panic(err)
	}
	fmt.Println(behind.ApplyDelta(delta))

	_, oldVisible := behind.Get("card:old")
	visible, err := yin.MarshalJSONObject(behind)
	if err != nil {
		panic(err)
	}
	fmt.Println(oldVisible)
	fmt.Println(string(visible))
	fmt.Println(behind.Version().Equal(source.Version()))

	// Output:
	// true
	// true
	// true
	// false
	// {"card:1":{"title":"draft"},"card:2":{"title":"later"}}
	// true
}

func ExampleVersionVector_Compare() {
	replicaA := yin.ReplicaID("replica-a")
	replicaB := yin.ReplicaID("replica-b")

	server := yin.NewVersionVector(map[yin.ReplicaID]uint64{
		replicaA: 2,
		replicaB: 1,
	})
	client := yin.NewVersionVector(map[yin.ReplicaID]uint64{
		replicaA: 1,
	})
	peer := yin.NewVersionVector(map[yin.ReplicaID]uint64{
		replicaA: 1,
		replicaB: 2,
	})

	fmt.Println(server.Compare(client))
	fmt.Println(server.Compare(peer))

	// Output:
	// dominates
	// concurrent
}

func ExampleVersionVector_Since() {
	replicaA := yin.ReplicaID("replica-a")
	replicaB := yin.ReplicaID("replica-b")

	current := yin.NewVersionVector(map[yin.ReplicaID]uint64{
		replicaA: 3,
		replicaB: 1,
	})
	cursor := yin.NewVersionVector(map[yin.ReplicaID]uint64{
		replicaA: 1,
	})

	missing := current.Since(cursor)

	fmt.Println(missing.Get(replicaA))
	fmt.Println(missing.Get(replicaB))

	// Output:
	// 3
	// 1
}
