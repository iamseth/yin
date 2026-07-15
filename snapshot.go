package yin

import (
	"encoding/json"
	"errors"
)

// MarshalLWWMapSnapshotJSON encodes the complete CRDT state of fields as a
// durable JSON snapshot.
//
// The snapshot preserves live entries, tombstones, per-entry timestamps, and
// causal version coverage. It is distinct from MarshalJSONObject, which emits
// only the visible JSON object projection.
func MarshalLWWMapSnapshotJSON(fields *LWWMap[json.RawMessage]) ([]byte, error) {
	if fields == nil {
		return nil, errors.New("yin: nil LWWMap snapshot")
	}
	return marshalLWWMapJSON(lwwMapSnapshotJSONFormatVersion, lwwMapSnapshotKind, fields.entries, fields.version, "LWWMap snapshot JSON")
}

// UnmarshalLWWMapSnapshotJSON decodes a complete LWWMap[json.RawMessage]
// snapshot using replica as the restored map's local replica identity. It does
// not validate replica; use a non-empty ID so future local writes can be
// JSON-encoded.
//
// Stored records are loaded directly into CRDT state; decoding does not replay
// them as new local writes.
func UnmarshalLWWMapSnapshotJSON(replica ReplicaID, data []byte) (*LWWMap[json.RawMessage], error) {
	records, version, err := decodeLWWMapJSON[json.RawMessage](data, lwwMapSnapshotJSONFormatVersion, lwwMapSnapshotKind, "LWWMap snapshot JSON")
	if err != nil {
		return nil, err
	}
	return newLWWMapFromState(replica, records, version), nil
}
