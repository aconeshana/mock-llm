package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
)

// EncodeBedrockEventStreamFrame packs a JSON chunk into an AWS Binary EventStream frame with IEEE CRC32.
func EncodeBedrockEventStreamFrame(rawJSON []byte) []byte {
	wrapperPayload := mustJSON(map[string]any{
		"bytes": base64.StdEncoding.EncodeToString(rawJSON),
	})
	var hdrs bytes.Buffer
	writeEventHeaderString(&hdrs, ":event-type", "chunk")
	writeEventHeaderString(&hdrs, ":content-type", "application/json")
	writeEventHeaderString(&hdrs, ":message-type", "event")

	headerBytes := hdrs.Bytes()
	payloadBytes := []byte(wrapperPayload)
	totalLen := uint32(12 + len(headerBytes) + len(payloadBytes) + 4)
	headersLen := uint32(len(headerBytes))

	var frame bytes.Buffer
	_ = binary.Write(&frame, binary.BigEndian, totalLen)
	_ = binary.Write(&frame, binary.BigEndian, headersLen)
	preludeCRC := crc32.ChecksumIEEE(frame.Bytes())
	_ = binary.Write(&frame, binary.BigEndian, preludeCRC)
	frame.Write(headerBytes)
	frame.Write(payloadBytes)
	msgCRC := crc32.ChecksumIEEE(frame.Bytes())
	_ = binary.Write(&frame, binary.BigEndian, msgCRC)
	return frame.Bytes()
}

func writeEventHeaderString(buf *bytes.Buffer, name string, val string) {
	buf.WriteByte(byte(len(name)))
	buf.WriteString(name)
	buf.WriteByte(7) // string value type in AWS EventStream
	_ = binary.Write(buf, binary.BigEndian, uint16(len(val)))
	buf.WriteString(val)
}
