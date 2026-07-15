package yin

import (
	"encoding/json"
	"testing"
)

func TestKanbanEntityMapIndependentEntitiesConverge(t *testing.T) {
	desk := NewLWWMap[json.RawMessage](ReplicaID("replica-a"))
	phone := NewLWWMap[json.RawMessage](ReplicaID("replica-b"))

	desk.Set("column:todo", json.RawMessage(`{"title":"Todo","limit":3}`))
	desk.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"todo","pos":"1000"}`))
	phone.Set("column:doing", json.RawMessage(`{"title":"Doing","limit":2}`))
	phone.Set("card:2", json.RawMessage(`{"title":"Review notes","column":"doing","pos":"1000"}`))
	phone.Set("label:blocked", json.RawMessage(`{"name":"Blocked","color":"red"}`))

	if changed := desk.Merge(phone); !changed {
		t.Fatal("desk.Merge(phone) changed = false, want true")
	}
	if changed := phone.Merge(desk); !changed {
		t.Fatal("phone.Merge(desk) changed = false, want true")
	}
	if !desk.Equal(phone) {
		t.Fatalf("kanban entity maps did not converge: desk=%#v phone=%#v", desk, phone)
	}

	visible := marshalKanbanJSONObject(t, desk)
	if got, want := len(visible), 5; got != want {
		t.Fatalf("visible entity count = %d, want %d", got, want)
	}

	columnTodo := kanbanEntityObject(t, visible, "column:todo")
	assertRawJSONField(t, columnTodo, "title", `"Todo"`)
	assertRawJSONField(t, columnTodo, "limit", `3`)

	columnDoing := kanbanEntityObject(t, visible, "column:doing")
	assertRawJSONField(t, columnDoing, "title", `"Doing"`)
	assertRawJSONField(t, columnDoing, "limit", `2`)

	cardOne := kanbanEntityObject(t, visible, "card:1")
	assertRawJSONField(t, cardOne, "title", `"Draft proposal"`)
	assertRawJSONField(t, cardOne, "column", `"todo"`)
	assertRawJSONField(t, cardOne, "pos", `"1000"`)

	cardTwo := kanbanEntityObject(t, visible, "card:2")
	assertRawJSONField(t, cardTwo, "title", `"Review notes"`)
	assertRawJSONField(t, cardTwo, "column", `"doing"`)
	assertRawJSONField(t, cardTwo, "pos", `"1000"`)

	label := kanbanEntityObject(t, visible, "label:blocked")
	assertRawJSONField(t, label, "name", `"Blocked"`)
	assertRawJSONField(t, label, "color", `"red"`)
}

func TestKanbanCardMoveReplacesEntityPayload(t *testing.T) {
	desk := NewLWWMap[json.RawMessage](ReplicaID("replica-a"))
	phone := NewLWWMap[json.RawMessage](ReplicaID("replica-b"))

	desk.Set("column:todo", json.RawMessage(`{"title":"Todo"}`))
	desk.Set("column:doing", json.RawMessage(`{"title":"Doing"}`))
	desk.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"todo","pos":"1000"}`))
	phone.Merge(desk)

	desk.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"doing","pos":"2000"}`))
	if changed := phone.Merge(desk); !changed {
		t.Fatal("phone.Merge(desk) after card move changed = false, want true")
	}

	visible := marshalKanbanJSONObject(t, phone)
	card := kanbanEntityObject(t, visible, "card:1")
	assertRawJSONField(t, card, "title", `"Draft proposal"`)
	assertRawJSONField(t, card, "column", `"doing"`)
	assertRawJSONField(t, card, "pos", `"2000"`)

	columnTodo := kanbanEntityObject(t, visible, "column:todo")
	assertRawJSONField(t, columnTodo, "title", `"Todo"`)
	columnDoing := kanbanEntityObject(t, visible, "column:doing")
	assertRawJSONField(t, columnDoing, "title", `"Doing"`)
}

func TestKanbanSameCardConcurrentWritesUseWholePayloadLWW(t *testing.T) {
	seedReplica := ReplicaID("replica-seed")
	titleReplica := ReplicaID("replica-a")
	moveReplica := ReplicaID("replica-b")

	seed := NewLWWMap[json.RawMessage](seedReplica)
	seed.Set("card:1", json.RawMessage(`{"title":"Draft proposal","column":"todo","pos":"1000"}`))

	titleEdit := NewLWWMap[json.RawMessage](titleReplica)
	moveEdit := NewLWWMap[json.RawMessage](moveReplica)
	titleEdit.Merge(seed)
	moveEdit.Merge(seed)

	losingPayload := json.RawMessage(`{"title":"Polish proposal","column":"todo","pos":"1000","description":"from replica-a"}`)
	winningPayload := json.RawMessage(`{"title":"Draft proposal","column":"doing","pos":"2000"}`)
	titleEdit.Set("card:1", losingPayload)
	moveEdit.Set("card:1", winningPayload)

	assertLWWMapEntry(t, titleEdit, "card:1", losingPayload, false, 2, titleReplica)
	assertLWWMapEntry(t, moveEdit, "card:1", winningPayload, false, 2, moveReplica)

	// Both concurrent writes used Lamport counter 2, so the higher ReplicaID
	// wins and the whole card payload is selected without recursive field merge.
	if changed := titleEdit.Merge(moveEdit); !changed {
		t.Fatal("titleEdit.Merge(moveEdit) changed = false, want true")
	}
	if changed := moveEdit.Merge(titleEdit); !changed {
		t.Fatal("moveEdit.Merge(titleEdit) changed = false, want version coverage for losing writer")
	}
	if !titleEdit.Equal(moveEdit) {
		t.Fatalf("same-card conflict did not converge: titleEdit=%#v moveEdit=%#v", titleEdit, moveEdit)
	}
	assertLWWMapEntry(t, titleEdit, "card:1", winningPayload, false, 2, moveReplica)

	visible := marshalKanbanJSONObject(t, titleEdit)
	card := kanbanEntityObject(t, visible, "card:1")
	assertRawJSONField(t, card, "title", `"Draft proposal"`)
	assertRawJSONField(t, card, "column", `"doing"`)
	assertRawJSONField(t, card, "pos", `"2000"`)
	assertRawJSONFieldAbsent(t, card, "description")
}

func marshalKanbanJSONObject(t *testing.T, fields *LWWMap[json.RawMessage]) map[string]json.RawMessage {
	t.Helper()
	out, err := MarshalJSONObject(fields)
	if err != nil {
		t.Fatalf("MarshalJSONObject error = %v", err)
	}
	return parseRawJSONObject(t, out)
}

func kanbanEntityObject(t *testing.T, visible map[string]json.RawMessage, key string) map[string]json.RawMessage {
	t.Helper()
	raw, exists := visible[key]
	if !exists {
		t.Fatalf("entity %q missing from %#v", key, visible)
	}
	return parseRawJSONObject(t, raw)
}

func assertRawJSONFieldAbsent(t *testing.T, object map[string]json.RawMessage, key string) {
	t.Helper()
	if got, exists := object[key]; exists {
		t.Fatalf("field %q raw JSON = %s, want absent", key, got)
	}
}
