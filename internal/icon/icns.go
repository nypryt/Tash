package icon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// icnsChunk describes one chunk in the generated Apple icon document. Modern
// .icns files (macOS 10.7+) accept PNG data for all of these types.
type icnsChunk struct {
	typ  string
	size int
}

var icnsChunks = []icnsChunk{
	{"icp4", 16},
	{"icp5", 32},
	{"icp6", 64},
	{"ic07", 128},
	{"ic08", 256},
	{"ic09", 512},
	{"ic10", 1024},
	{"ic11", 32},
	{"ic12", 64},
	{"ic13", 256},
	{"ic14", 512},
}

// ICNS converts a source PNG into a macOS .icns icon document with PNG-backed
// 16px through 1024px representations (including Retina @2x variants).
func ICNS(sourcePNG []byte) ([]byte, error) {
	renditions, err := resizedPNGs(sourcePNG, macOSSizes)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	for _, chunk := range icnsChunks {
		data := renditions[chunk.size]
		if len(data) == 0 {
			return nil, fmt.Errorf("icon: missing %dpx rendition", chunk.size)
		}
		body.WriteString(chunk.typ)
		if err := binary.Write(&body, binary.BigEndian, uint32(8+len(data))); err != nil {
			return nil, err
		}
		body.Write(data)
	}
	total := uint32(8 + body.Len())
	var out bytes.Buffer
	out.WriteString("icns")
	if err := binary.Write(&out, binary.BigEndian, total); err != nil {
		return nil, err
	}
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

// ValidateICNS checks the .icns container structure and verifies that every
// image chunk carries a PNG payload. It does not decode every image.
func ValidateICNS(data []byte) error {
	if len(data) < 8 {
		return errors.New("icns: file is too small")
	}
	if string(data[:4]) != "icns" {
		return errors.New("icns: missing icns magic")
	}
	total := binary.BigEndian.Uint32(data[4:8])
	if total < 8 || uint64(total) > uint64(len(data)) {
		return fmt.Errorf("icns: declared length %d exceeds file size %d", total, len(data))
	}
	pos := 8
	chunks := 0
	for pos < int(total) {
		if pos+8 > int(total) {
			return errors.New("icns: truncated chunk header")
		}
		typ := string(data[pos : pos+4])
		length := int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
		if length < 8 || pos+length > int(total) {
			return fmt.Errorf("icns: chunk %q has invalid length %d", typ, length)
		}
		payload := data[pos+8 : pos+length]
		if len(payload) == 0 {
			return fmt.Errorf("icns: chunk %q has no payload", typ)
		}
		if !bytes.HasPrefix(payload, []byte("\x89PNG\r\n\x1a\n")) {
			return fmt.Errorf("icns: chunk %q is not a PNG payload", typ)
		}
		pos += length
		chunks++
	}
	if chunks == 0 {
		return errors.New("icns: no icon chunks found")
	}
	if pos != int(total) {
		return errors.New("icns: chunk lengths do not match declared total")
	}
	return nil
}
