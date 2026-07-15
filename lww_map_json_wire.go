package yin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

const (
	lwwMapDeltaJSONFormatVersion    = 1
	lwwMapSnapshotKind              = "lww-map-snapshot"
	lwwMapSnapshotJSONFormatVersion = 1
	lwwMapRawMessageValueEncoding   = "json.RawMessage/base64"
)

// lwwMapJSONPayload is the shared encode envelope for LWWMap delta and
// snapshot JSON. The two formats carry the same record shape and differ only
// in formatVersion, kind, and how callers interpret the decoded state.
type lwwMapJSONPayload struct {
	FormatVersion int                  `json:"formatVersion"`
	Kind          string               `json:"kind"`
	Version       map[ReplicaID]uint64 `json:"version"`
	Records       []lwwMapJSONRecord   `json:"records"`
}

// lwwMapJSONRecord is the encoded form of one timestamped map record. Value
// carries the record value already encoded as JSON.
type lwwMapJSONRecord struct {
	Key     string          `json:"key"`
	Value   json.RawMessage `json:"value"`
	Deleted bool            `json:"deleted"`
	Counter uint64          `json:"counter"`
	Writer  ReplicaID       `json:"writer"`
}

// lwwMapJSONEnvelope mirrors lwwMapJSONPayload with pointer fields so decoding
// can distinguish missing fields from zero values.
type lwwMapJSONEnvelope struct {
	FormatVersion json.RawMessage             `json:"formatVersion"`
	Kind          *string                     `json:"kind"`
	Version       *map[ReplicaID]uint64       `json:"version"`
	Records       *[]lwwMapJSONRecordEnvelope `json:"records"`
}

type lwwMapJSONRecordEnvelope struct {
	Key     *string         `json:"key"`
	Value   json.RawMessage `json:"value"`
	Deleted *bool           `json:"deleted"`
	Counter *uint64         `json:"counter"`
	Writer  *ReplicaID      `json:"writer"`
}

// marshalLWWMapJSON encodes map records and causal coverage as one wire
// payload. boundary names the artifact in diagnostics, e.g. "LWWMap delta
// JSON" or "LWWMap snapshot JSON".
func marshalLWWMapJSON[V any](formatVersion int, kind string, records map[string]lwwMapRecord[V], version VersionVector, boundary string) ([]byte, error) {
	if err := validateLWWMapJSONVersionCounters(version.Counters()); err != nil {
		return nil, fmt.Errorf("yin: cannot marshal %s: %w", boundary, err)
	}

	keys := make([]string, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	encodedRecords := make([]lwwMapJSONRecord, 0, len(keys))
	var coverage VersionVector
	for _, key := range keys {
		record := records[key]
		if record.timestamp.Counter() == 0 {
			return nil, fmt.Errorf("yin: cannot marshal %s record %q with zero counter", boundary, key)
		}
		if record.timestamp.ReplicaID() == "" {
			return nil, fmt.Errorf("yin: cannot marshal %s record %q with empty writer", boundary, key)
		}
		value, err := marshalLWWMapJSONRecordValue(record.value)
		if err != nil {
			return nil, fmt.Errorf("yin: marshal %s record %q value: %w", boundary, key, err)
		}
		encodedRecords = append(encodedRecords, lwwMapJSONRecord{
			Key:     key,
			Value:   value,
			Deleted: record.deleted,
			Counter: record.timestamp.Counter(),
			Writer:  record.timestamp.ReplicaID(),
		})
		coverage = coverage.Join(lwwVersion(record.timestamp))
	}
	if !lwwMapVersionCovers(version, coverage) {
		return nil, fmt.Errorf("yin: cannot marshal %s with version that does not cover record timestamps", boundary)
	}

	counters := version.Counters()
	if counters == nil {
		counters = map[ReplicaID]uint64{}
	}
	encoded, err := json.Marshal(lwwMapJSONPayload{
		FormatVersion: formatVersion,
		Kind:          kind,
		Version:       counters,
		Records:       encodedRecords,
	})
	if err != nil {
		return nil, fmt.Errorf("yin: marshal %s: %w", boundary, err)
	}
	return encoded, nil
}

// decodeLWWMapJSON decodes one wire payload into map records and causal
// coverage, validating the format version, kind, version counters, and
// per-record fields against the same invariants marshalLWWMapJSON enforces.
func decodeLWWMapJSON[V any](data []byte, formatVersion int, kind, boundary string) (map[string]lwwMapRecord[V], VersionVector, error) {
	var envelope lwwMapJSONEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, VersionVector{}, fmt.Errorf("yin: parse %s: %w", boundary, err)
	}

	if err := requireJSONFormatVersion(envelope.FormatVersion, formatVersion, boundary); err != nil {
		return nil, VersionVector{}, err
	}
	if envelope.Kind == nil {
		return nil, VersionVector{}, fmt.Errorf("yin: malformed %s: missing kind", boundary)
	}
	if *envelope.Kind != kind {
		return nil, VersionVector{}, fmt.Errorf("yin: %s has kind %q, want %q", boundary, *envelope.Kind, kind)
	}
	if envelope.Version == nil {
		return nil, VersionVector{}, fmt.Errorf("yin: malformed %s: missing version", boundary)
	}
	if err := validateLWWMapJSONVersionCounters(*envelope.Version); err != nil {
		return nil, VersionVector{}, fmt.Errorf("yin: malformed %s: %w", boundary, err)
	}
	if envelope.Records == nil {
		return nil, VersionVector{}, fmt.Errorf("yin: malformed %s: missing records", boundary)
	}

	records := make(map[string]lwwMapRecord[V], len(*envelope.Records))
	var coverage VersionVector
	for i, rawRecord := range *envelope.Records {
		fields, err := decodeLWWMapJSONRecord(rawRecord, i, boundary)
		if err != nil {
			return nil, VersionVector{}, err
		}
		if _, exists := records[fields.key]; exists {
			return nil, VersionVector{}, fmt.Errorf("yin: malformed %s record %q: duplicate key", boundary, fields.key)
		}

		var value V
		if err := unmarshalLWWMapJSONRecordValue(fields.value, &value); err != nil {
			return nil, VersionVector{}, fmt.Errorf("yin: decode %s record %q value: %w", boundary, fields.key, err)
		}
		records[fields.key] = newLWWMapRecord(value, fields.timestamp, fields.deleted)
		coverage = coverage.Join(lwwVersion(fields.timestamp))
	}

	version := NewVersionVector(*envelope.Version)
	if !lwwMapVersionCovers(version, coverage) {
		return nil, VersionVector{}, fmt.Errorf("yin: malformed %s: version does not cover record timestamps", boundary)
	}
	return records, version, nil
}

type lwwMapJSONRecordFields struct {
	key       string
	value     json.RawMessage
	deleted   bool
	timestamp Timestamp
}

func decodeLWWMapJSONRecord(record lwwMapJSONRecordEnvelope, index int, boundary string) (lwwMapJSONRecordFields, error) {
	if record.Key == nil {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %d: missing key", boundary, index)
	}
	key := *record.Key
	if record.Value == nil {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: missing value", boundary, key)
	}
	if record.Deleted == nil {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: missing deleted flag", boundary, key)
	}
	if record.Counter == nil {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: missing counter", boundary, key)
	}
	if *record.Counter == 0 {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: counter must be non-zero", boundary, key)
	}
	if record.Writer == nil {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: missing writer", boundary, key)
	}
	if *record.Writer == "" {
		return lwwMapJSONRecordFields{}, fmt.Errorf("yin: malformed %s record %q: writer must be non-empty", boundary, key)
	}

	return lwwMapJSONRecordFields{
		key:       key,
		value:     record.Value,
		deleted:   *record.Deleted,
		timestamp: NewTimestamp(*record.Counter, *record.Writer),
	}, nil
}

func validateLWWMapJSONVersionCounters(counters map[ReplicaID]uint64) error {
	for writer, counter := range counters {
		if writer == "" {
			return errors.New("version contains empty writer")
		}
		if counter == 0 {
			return fmt.Errorf("version counter for writer %q must be non-zero", writer)
		}
	}
	return nil
}

// marshalLWWMapJSONRecordValue encodes one record value as JSON.
// json.RawMessage values use the explicit base64 wrapper so nil and invalid
// payloads are diagnosed instead of spliced into the envelope; all other value
// types marshal directly.
func marshalLWWMapJSONRecordValue[V any](value V) (json.RawMessage, error) {
	if raw, ok := any(value).(json.RawMessage); ok {
		return marshalLWWMapRawMessageJSONValue(raw)
	}
	encoded, err := json.Marshal(value)
	return json.RawMessage(encoded), err
}

func unmarshalLWWMapJSONRecordValue[V any](data json.RawMessage, value *V) error {
	if rawValue, ok := any(value).(*json.RawMessage); ok {
		raw, err := unmarshalLWWMapRawMessageJSONValue(data)
		if err != nil {
			return err
		}
		*rawValue = raw
		return nil
	}
	return json.Unmarshal(data, value)
}

func marshalLWWMapRawMessageJSONValue(raw json.RawMessage) (json.RawMessage, error) {
	payload := lwwMapRawMessageJSONValue{
		Encoding: lwwMapRawMessageValueEncoding,
	}
	switch {
	case raw == nil:
		payload.Nil = true
	case !json.Valid(raw):
		return nil, errors.New("invalid json.RawMessage")
	default:
		payload.Data = base64.StdEncoding.EncodeToString(raw)
	}
	encoded, err := json.Marshal(payload)
	return json.RawMessage(encoded), err
}

func unmarshalLWWMapRawMessageJSONValue(data json.RawMessage) (json.RawMessage, error) {
	var payload lwwMapRawMessageJSONValueEnvelope
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Encoding == nil {
		return nil, errors.New("missing json.RawMessage encoding")
	}
	if *payload.Encoding != lwwMapRawMessageValueEncoding {
		return nil, fmt.Errorf("unsupported json.RawMessage encoding %q", *payload.Encoding)
	}
	if payload.Nil != nil && *payload.Nil {
		if payload.Data != nil && *payload.Data != "" {
			return nil, errors.New("nil json.RawMessage carries data")
		}
		return nil, nil
	}
	if payload.Data == nil {
		return nil, errors.New("missing json.RawMessage data")
	}
	raw, err := base64.StdEncoding.DecodeString(*payload.Data)
	if err != nil {
		return nil, fmt.Errorf("decode json.RawMessage data: %w", err)
	}
	if !json.Valid(raw) {
		return nil, errors.New("invalid json.RawMessage")
	}
	return json.RawMessage(raw), nil
}

func lwwMapVersionCovers(version, coverage VersionVector) bool {
	switch version.Compare(coverage) {
	case VersionVectorEqual, VersionVectorDominates:
		return true
	default:
		return false
	}
}

type lwwMapRawMessageJSONValue struct {
	Encoding string `json:"encoding"`
	Data     string `json:"data,omitempty"`
	Nil      bool   `json:"nil,omitempty"`
}

type lwwMapRawMessageJSONValueEnvelope struct {
	Encoding *string `json:"encoding"`
	Data     *string `json:"data"`
	Nil      *bool   `json:"nil"`
}
