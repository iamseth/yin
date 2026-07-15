package yin

import "encoding/json"

func cloneLWWMapValue[V any](value V) V {
	raw, ok := any(value).(json.RawMessage)
	if !ok {
		return value
	}
	return any(cloneJSONRawMessage(raw)).(V)
}

func cloneJSONRawMessage(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	clone := make(json.RawMessage, len(raw))
	copy(clone, raw)
	return clone
}
