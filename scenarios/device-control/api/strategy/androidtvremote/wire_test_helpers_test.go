package androidtvremote

import "google.golang.org/protobuf/encoding/protowire"

// Test fixtures build wire frames from the upstream field numbers. Production
// codecs use generated protobuf messages; these tiny helpers keep regression
// assertions explicit about the bytes on the wire.
func pairingEnvelope(field protowire.Number, nested []byte) []byte {
	envelope := appendVarint(nil, 1, 2)
	envelope = appendVarint(envelope, 2, 200)
	return appendBytes(envelope, field, nested)
}

func appendVarint(dst []byte, field protowire.Number, value uint64) []byte {
	dst = protowire.AppendTag(dst, field, protowire.VarintType)
	return protowire.AppendVarint(dst, value)
}

func appendBytes(dst []byte, field protowire.Number, value []byte) []byte {
	dst = protowire.AppendTag(dst, field, protowire.BytesType)
	return protowire.AppendBytes(dst, value)
}

func appendString(dst []byte, field protowire.Number, value string) []byte {
	return appendBytes(dst, field, []byte(value))
}

func hasBytesField(payload []byte, wanted protowire.Number) bool {
	for len(payload) > 0 {
		number, typ, tagLen := protowire.ConsumeTag(payload)
		if tagLen < 0 {
			return false
		}
		payload = payload[tagLen:]
		switch typ {
		case protowire.BytesType:
			_, valueLen := protowire.ConsumeBytes(payload)
			if valueLen < 0 {
				return false
			}
			if number == wanted {
				return true
			}
			payload = payload[valueLen:]
		case protowire.VarintType:
			_, valueLen := protowire.ConsumeVarint(payload)
			if valueLen < 0 {
				return false
			}
			payload = payload[valueLen:]
		default:
			valueLen := protowire.ConsumeFieldValue(number, typ, payload)
			if valueLen < 0 {
				return false
			}
			payload = payload[valueLen:]
		}
	}
	return false
}

func bytesField(payload []byte, wanted protowire.Number) ([]byte, bool) {
	for len(payload) > 0 {
		number, typ, tagLen := protowire.ConsumeTag(payload)
		if tagLen < 0 {
			return nil, false
		}
		payload = payload[tagLen:]
		switch typ {
		case protowire.BytesType:
			value, valueLen := protowire.ConsumeBytes(payload)
			if valueLen < 0 {
				return nil, false
			}
			if number == wanted {
				return value, true
			}
			payload = payload[valueLen:]
		case protowire.VarintType:
			_, valueLen := protowire.ConsumeVarint(payload)
			if valueLen < 0 {
				return nil, false
			}
			payload = payload[valueLen:]
		default:
			valueLen := protowire.ConsumeFieldValue(number, typ, payload)
			if valueLen < 0 {
				return nil, false
			}
			payload = payload[valueLen:]
		}
	}
	return nil, false
}

func varintField(payload []byte, wanted protowire.Number) (uint64, bool) {
	for len(payload) > 0 {
		number, typ, tagLen := protowire.ConsumeTag(payload)
		if tagLen < 0 {
			return 0, false
		}
		payload = payload[tagLen:]
		if typ == protowire.VarintType {
			value, valueLen := protowire.ConsumeVarint(payload)
			if valueLen < 0 {
				return 0, false
			}
			if number == wanted {
				return value, true
			}
			payload = payload[valueLen:]
			continue
		}
		valueLen := protowire.ConsumeFieldValue(number, typ, payload)
		if valueLen < 0 {
			return 0, false
		}
		payload = payload[valueLen:]
	}
	return 0, false
}
