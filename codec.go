package main

import "github.com/vmihailenco/msgpack/v5"

// encode serialises v to a MessagePack binary frame.
func encode(v any) ([]byte, error) {
	return msgpack.Marshal(v)
}

// decode deserialises a MessagePack binary frame into a generic map.
func decode(b []byte) (map[string]any, error) {
	var m map[string]any
	if err := msgpack.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// intField reads an integer field from a decoded msgpack map.
// msgpack numbers decode to int8/int64/uint64 etc. depending on value — normalise to int64.
func intField(m map[string]any, key string) (int64, bool) {
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float32:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}
