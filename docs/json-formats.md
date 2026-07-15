# Current JSON Formats

> **Experimental compatibility boundary:** yin is pre-1.0. This reference describes the formats emitted and accepted today; it is not a promise of long-term wire or storage compatibility. Persisted and exchanged payloads may require migration before a future release.

This is the exact reference for yin's delta payloads and durable JSON snapshot. It does not define transport framing, routing, or protocol negotiation.

## Versions and common rules

Every payload is a JSON object and requires an integer `formatVersion` equal to `1`. Missing, non-integer, `null`, or unsupported values are rejected. `formatVersion` gates the encoded schema; it is unrelated to the `version` field.

`version` is causal `VersionVector` coverage, encoded as an object from non-empty `ReplicaID` strings to non-zero unsigned counters. An empty vector is `{}`. JSON numbers used as counters must decode into Go `uint64` values. Writers and counters on map records form Lamport timestamps. The top-level map `version` must cover every record timestamp: for every record, `version[writer] >= counter`.

The examples below are valid decoder inputs and representative encoder output. Encoders currently produce compact JSON; consumers should not depend on whitespace or object member order. Map records are emitted in ascending key order.

Decoders use the standard `encoding/json` object-member rules. Unknown members are ignored. Duplicate JSON object member names are not rejected: the later member replaces the earlier one in top-level payloads, records, `json.RawMessage` wrappers, and `version` objects. Producers should emit each member name only once; non-Go implementations must account for this accepted-input behavior if their JSON parser rejects duplicates.

## LWWRegister delta

Encode and decode with `JSONLWWRegisterDeltaCodec[T]`.

```json
{
  "formatVersion": 1,
  "kind": "lww-register",
  "version": {"source": 1},
  "value": "hello",
  "counter": 1,
  "writer": "source"
}
```

All six fields are required:

| Field | Contract |
| --- | --- |
| `formatVersion` | Integer `1`. |
| `kind` | String `"lww-register"`. |
| `version` | Exactly one entry, matching `writer` and `counter`. |
| `value` | Any JSON value that `encoding/json` can decode into the codec's `T`; `null` follows normal Go JSON rules for `T`. |
| `counter` | Non-zero unsigned integer. |
| `writer` | Non-empty replica ID string. |

Unlike map versions, a register delta's causal version cannot contain additional replicas: it must be exactly `{writer: counter}`.

Encoding a nil, wrong-kind, wrong-concrete-type, invalid-timestamp, or JSON-unencodable delta returns an error wrapping `ErrUnsupportedDelta`. Decode failures return an error wrapping `ErrMalformedDelta`.

## LWWMap delta

Encode and decode with `JSONLWWMapDeltaCodec[V]`.

```json
{
  "formatVersion": 1,
  "kind": "lww-map",
  "version": {"replica-a": 2},
  "records": [
    {"key": "a", "value": "one", "deleted": false, "counter": 2, "writer": "replica-a"},
    {"key": "b", "value": "two", "deleted": false, "counter": 1, "writer": "replica-a"}
  ]
}
```

All four top-level fields are required. `kind` must be `"lww-map"`; `records` is an array and may be empty. Every record requires:

| Field | Contract |
| --- | --- |
| `key` | String; empty is allowed, but keys must be unique within the payload. |
| `value` | Encoding described below; required even when `deleted` is `true`. |
| `deleted` | Boolean tombstone flag. |
| `counter` | Non-zero unsigned integer. |
| `writer` | Non-empty replica ID string. |

For ordinary `V`, `value` is the normal `encoding/json` representation of `V` and must decode into the same `V` used by the receiving map. For `V = json.RawMessage`, yin preserves the raw bytes with this wrapper rather than embedding the value directly:

```json
{"encoding":"json.RawMessage/base64","data":"eyJsaXZlIjp0cnVlfQ=="}
```

Here `data` is standard base64 for valid JSON bytes (`{"live":true}` above). A nil `json.RawMessage` is `{"encoding":"json.RawMessage/base64","nil":true}`. Non-nil wrappers require `data`; `nil:true` must not carry non-empty data; decoded bytes must be valid JSON.

Malformed structure, duplicate record `key` values, invalid values or timestamps, and insufficient causal coverage are rejected. Duplicate record keys are distinct from duplicate JSON object member names, which follow the common rule above. Decode failures wrap `ErrMalformedDelta`; encode failures wrap `ErrUnsupportedDelta`. Nil deltas cannot be encoded.

## `LWWMap[json.RawMessage]` snapshot

Encode with `MarshalLWWMapSnapshotJSON` and restore with `UnmarshalLWWMapSnapshotJSON`. The caller supplies the restored map's local replica identity; records are loaded as stored state rather than replayed as local writes.

```json
{
  "formatVersion": 1,
  "kind": "lww-map-snapshot",
  "version": {"replica-a": 2},
  "records": [
    {"key": "gone", "value": {"encoding": "json.RawMessage/base64", "nil": true}, "deleted": true, "counter": 2, "writer": "replica-a"},
    {"key": "live", "value": {"encoding": "json.RawMessage/base64", "data": "eyJvayI6dHJ1ZX0="}, "deleted": false, "counter": 1, "writer": "replica-a"}
  ]
}
```

All top-level and record fields follow the LWWMap rules above, except `kind` is `"lww-map-snapshot"` and every `value` uses the `json.RawMessage` wrapper. Snapshots retain live values, tombstones, timestamps, and causal coverage. A nil map, invalid raw JSON, malformed wrappers, duplicate keys, invalid timestamps or versions, and versions that do not cover records produce errors.

## Not the visible JSON projection

`MarshalJSONObject` emits only the map's live top-level fields as ordinary user-visible JSON. It omits tombstones, record timestamps, causal `version`, `formatVersion`, and local Lamport state. `ParseJSONObject` creates fresh writes; it does not restore encoded CRDT history. Therefore a projection is not a snapshot and is not a delta, and none of these artifacts can be substituted for another.
