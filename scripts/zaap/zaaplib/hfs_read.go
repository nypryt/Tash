package zaap

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

// Independent HFS+ volume reader used by Verify. Adapted from wintomac's
// MIT-licensed verification package (Copyright (c) 2026 samaidev); see
// LICENSE-wintomac.txt.

type hfsCatalogEntry struct {
	Parent   uint32
	CNID     uint32
	Name     string
	IsDir    bool
	IsThread bool
	RecType  int16
	Mode     uint16
	Logical  uint64
	TotalBlk uint32
	Extents  [][2]uint32
	Data     []byte
}

type hfsFS struct {
	VolumeName string
	Files      map[string][]byte
	Links      map[string]string
	Modes      map[string]uint16
}

func decodeHFSUTF16BE(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.BigEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}

func parseHFSVolume(img []byte) (*hfsFS, error) {
	if len(img) < 2*hfsVHOffset+512 {
		return nil, errors.New("HFS+ volume is too small")
	}
	vh := img[hfsVHOffset : hfsVHOffset+512]
	if string(vh[0:2]) != "H+" {
		return nil, fmt.Errorf("HFS+ volume has bad signature %q", vh[0:2])
	}
	if v := binary.BigEndian.Uint16(vh[2:]); v != 4 {
		return nil, fmt.Errorf("HFS+ volume version %d != 4", v)
	}
	bs := binary.BigEndian.Uint32(vh[40:])
	if bs != hfsBlockSize {
		return nil, fmt.Errorf("HFS+ block size %d != %d", bs, hfsBlockSize)
	}
	totalBlocks := binary.BigEndian.Uint32(vh[44:])
	if uint64(totalBlocks)*hfsBlockSize != uint64(len(img)) {
		return nil, fmt.Errorf("HFS+ totalBlocks %d does not match volume size %d", totalBlocks, len(img))
	}
	if totalBlocks < 4 {
		return nil, errors.New("HFS+ volume has too few blocks")
	}
	// Fork descriptors: allocation@112, extents@192, catalog@272,
	// attributes@352. Logical size and first extent must be sane.
	if binary.BigEndian.Uint64(vh[112:]) == 0 {
		return nil, errors.New("HFS+ allocation file fork is empty")
	}
	catLogical := binary.BigEndian.Uint64(vh[272:])
	if catLogical == 0 {
		return nil, errors.New("HFS+ catalog file fork is empty")
	}
	catStart, catBlocks, err := hfsForkExtent(vh, 272, totalBlocks)
	if err != nil {
		return nil, err
	}
	if uint64(catBlocks)*hfsBlockSize < catLogical {
		return nil, fmt.Errorf("HFS+ catalog extent %d blocks smaller than logical %d", catBlocks, catLogical)
	}

	catOff := int(catStart) * hfsBlockSize
	if catOff+64 > len(img) {
		return nil, errors.New("HFS+ catalog lies outside volume")
	}
	nodeSize := int(binary.BigEndian.Uint16(img[catOff+32:]))
	if nodeSize < 512 || nodeSize > 32768 || nodeSize&(nodeSize-1) != 0 {
		return nil, fmt.Errorf("HFS+ catalog has invalid node size %d", nodeSize)
	}
	rootNode := binary.BigEndian.Uint32(img[catOff+16:])
	depth := binary.BigEndian.Uint16(img[catOff+14:])
	leafRecords := binary.BigEndian.Uint32(img[catOff+20:])
	totalNodes := binary.BigEndian.Uint32(img[catOff+36:])
	if depth == 0 {
		return nil, errors.New("HFS+ catalog B-tree depth is zero")
	}
	if rootNode == 0 || rootNode >= totalNodes {
		return nil, fmt.Errorf("HFS+ catalog root node %d outside %d nodes", rootNode, totalNodes)
	}
	if int64(catOff)+int64(totalNodes)*int64(nodeSize) > int64(len(img)) {
		return nil, errors.New("HFS+ catalog B-tree lies outside volume")
	}

	var records []*hfsCatalogEntry
	byCNID := map[uint32]*hfsCatalogEntry{}
	seenNodes := map[uint32]bool{}
	leafCount := 0
	var walkNode func(n uint32) error
	walkNode = func(n uint32) error {
		if seenNodes[n] {
			return fmt.Errorf("HFS+ catalog node %d visited twice", n)
		}
		seenNodes[n] = true
		if uint64(n) >= uint64(totalNodes) {
			return fmt.Errorf("HFS+ catalog node %d out of range", n)
		}
		start := catOff + int(n)*nodeSize
		leaf := img[start : start+nodeSize]
		count := int(binary.BigEndian.Uint16(leaf[10:]))
		if count == 0 {
			return fmt.Errorf("HFS+ catalog node %d is empty", n)
		}
		freeAt := nodeSize - 2*(count+1)
		if freeAt < 14 {
			return fmt.Errorf("HFS+ catalog node %d free-space offset %d invalid", n, freeAt)
		}
		kind := leaf[8]
		span := func(i int) (int, int, error) {
			if 2*(i+1) > nodeSize {
				return 0, 0, fmt.Errorf("HFS+ catalog node %d offset array truncated", n)
			}
			off := int(binary.BigEndian.Uint16(leaf[nodeSize-2*(i+1):]))
			var end int
			if i < count-1 {
				end = int(binary.BigEndian.Uint16(leaf[nodeSize-2*(i+2):]))
			} else {
				end = int(binary.BigEndian.Uint16(leaf[freeAt:]))
			}
			if off < 14 || end <= off || end > freeAt {
				return 0, 0, fmt.Errorf("HFS+ catalog node %d record %d span [%d,%d) invalid (free %d)", n, i, off, end, freeAt)
			}
			return off, end, nil
		}
		if kind == 0x00 { // index node
			lastEnd := 0
			for i := 0; i < count; i++ {
				off, end, err := span(i)
				if err != nil {
					return err
				}
				keyLen := int(binary.BigEndian.Uint16(leaf[off:]))
				childOff := off + 2 + keyLen
				if keyLen < 6 || childOff+4 > end {
					return fmt.Errorf("HFS+ catalog index node %d record %d is malformed", n, i)
				}
				child := binary.BigEndian.Uint32(leaf[childOff:])
				if err := walkNode(child); err != nil {
					return err
				}
				lastEnd = childOff + 4
			}
			if lastEnd+4 > freeAt {
				return fmt.Errorf("HFS+ catalog index node %d is missing its trailing child", n)
			}
			trail := binary.BigEndian.Uint32(leaf[lastEnd:])
			return walkNode(trail)
		}
		if kind != 0xFF {
			return fmt.Errorf("HFS+ catalog node %d has unknown kind 0x%02x", n, kind)
		}
		for i := 0; i < count; i++ {
			off, end, err := span(i)
			if err != nil {
				return err
			}
			if off%2 != 0 {
				return fmt.Errorf("HFS+ catalog node %d record %d is not 2-byte aligned", n, i)
			}
			keyLen := int(binary.BigEndian.Uint16(leaf[off:]))
			if keyLen < 6 || 2+keyLen > end-off {
				return fmt.Errorf("HFS+ catalog node %d record %d has invalid key length %d", n, i, keyLen)
			}
			parent := binary.BigEndian.Uint32(leaf[off+2:])
			nameLen := int(binary.BigEndian.Uint16(leaf[off+6:]))
			if keyLen != 6+2*nameLen {
				return fmt.Errorf("HFS+ catalog node %d record %d key length %d != 6+2*%d", n, i, keyLen, nameLen)
			}
			name := decodeHFSUTF16BE(leaf[off+8 : off+8+2*nameLen])
			data := leaf[off+8+2*nameLen : end]
			if len(data) < 2 {
				return fmt.Errorf("HFS+ catalog record %q has no type", name)
			}
			e := &hfsCatalogEntry{Parent: parent, Name: name, RecType: int16(binary.BigEndian.Uint16(data))}
			switch e.RecType {
			case 1: // folder
				if len(data) != 88 {
					return fmt.Errorf("HFS+ folder %q record is %d bytes, want 88", name, len(data))
				}
				e.IsDir = true
				e.CNID = binary.BigEndian.Uint32(data[8:])
				e.Mode = binary.BigEndian.Uint16(data[42:])
			case 2: // file
				if len(data) != 248 {
					return fmt.Errorf("HFS+ file %q record is %d bytes, want 248", name, len(data))
				}
				e.CNID = binary.BigEndian.Uint32(data[8:])
				e.Mode = binary.BigEndian.Uint16(data[42:])
				e.Logical = binary.BigEndian.Uint64(data[88:96])
				e.TotalBlk = binary.BigEndian.Uint32(data[100:104])
				for k := 0; k < 8; k++ {
					s := binary.BigEndian.Uint32(data[104+8*k:])
					c := binary.BigEndian.Uint32(data[108+8*k:])
					if s != 0 || c != 0 {
						e.Extents = append(e.Extents, [2]uint32{s, c})
					}
				}
				var buf bytes.Buffer
				for _, ext := range e.Extents {
					s, c := ext[0], ext[1]
					if uint64(s)+uint64(c) > uint64(totalBlocks) {
						return fmt.Errorf("HFS+ file %q extent [%d,+%d) outside volume", name, s, c)
					}
					buf.Write(img[int(s)*hfsBlockSize : int(s+c)*hfsBlockSize])
				}
				if uint64(buf.Len()) < e.Logical {
					return fmt.Errorf("HFS+ file %q extents cover %d < logical %d", name, buf.Len(), e.Logical)
				}
				e.Data = buf.Bytes()[:e.Logical]
			case 3, 4: // folder/file thread
				if len(data) < 10 {
					return fmt.Errorf("HFS+ thread record too short")
				}
				tNameLen := int(binary.BigEndian.Uint16(data[8:]))
				if len(data) != 10+2*tNameLen {
					return fmt.Errorf("HFS+ thread record is %d bytes, want %d", len(data), 10+2*tNameLen)
				}
				e.IsThread = true
				e.CNID = parent
				e.Parent = binary.BigEndian.Uint32(data[4:])
				e.Name = decodeHFSUTF16BE(data[10:])
			default:
				return fmt.Errorf("HFS+ catalog record %q has unknown type %d", name, e.RecType)
			}
			records = append(records, e)
			if !e.IsThread {
				if _, dup := byCNID[e.CNID]; dup {
					return fmt.Errorf("HFS+ catalog CNID %d appears twice", e.CNID)
				}
				byCNID[e.CNID] = e
			}
			leafCount++
		}
		return nil
	}
	if err := walkNode(rootNode); err != nil {
		return nil, err
	}
	if uint32(leafCount) != leafRecords {
		return nil, fmt.Errorf("HFS+ catalog header leafRecords %d != walked %d", leafRecords, leafCount)
	}

	threads := map[uint32]*hfsCatalogEntry{}
	for _, r := range records {
		if r.IsThread {
			threads[r.CNID] = r
		}
	}
	for _, r := range records {
		if r.IsThread {
			continue
		}
		t, ok := threads[r.CNID]
		if !ok {
			return nil, fmt.Errorf("HFS+ record %q (CNID %d) has no thread record", r.Name, r.CNID)
		}
		want := int16(3)
		if !r.IsDir {
			want = 4
		}
		if t.RecType != want || t.Parent != r.Parent || t.Name != r.Name {
			return nil, fmt.Errorf("HFS+ thread record for %q does not match its catalog record", r.Name)
		}
	}
	root := byCNID[rootFolderID]
	if root == nil || root.Parent != rootParentID || root.Name == "" {
		return nil, errors.New("HFS+ volume has no root folder record")
	}

	fs := &hfsFS{
		VolumeName: root.Name,
		Files:      map[string][]byte{},
		Links:      map[string]string{},
		Modes:      map[string]uint16{},
	}
	children := map[uint32][]*hfsCatalogEntry{}
	for _, r := range records {
		if r.IsThread {
			continue
		}
		children[r.Parent] = append(children[r.Parent], r)
	}
	var visit func(parent uint32, prefix string, depth int) error
	visit = func(parent uint32, prefix string, depth int) error {
		if depth > 128 {
			return errors.New("HFS+ catalog directory nesting is too deep")
		}
		for _, c := range children[parent] {
			if strings.ContainsAny(c.Name, "/\x00") || c.Name == "" {
				return fmt.Errorf("HFS+ catalog contains unsafe name %q", c.Name)
			}
			p := prefix + c.Name
			if c.IsDir {
				if err := visit(c.CNID, p+"/", depth+1); err != nil {
					return err
				}
				continue
			}
			modeType := c.Mode & 0o170000
			switch modeType {
			case 0o120000: // symlink
				fs.Links[p] = string(c.Data)
				fs.Modes[p] = c.Mode
			case 0o100000:
				fs.Files[p] = c.Data
				fs.Modes[p] = c.Mode
			default:
				return fmt.Errorf("HFS+ file %q has unexpected mode %06o", p, c.Mode)
			}
		}
		return nil
	}
	if err := visit(rootFolderID, "", 0); err != nil {
		return nil, err
	}
	return fs, nil
}

func hfsForkExtent(vh []byte, off int, totalBlocks uint32) (uint32, uint32, error) {
	total := binary.BigEndian.Uint32(vh[off+12:])
	start := binary.BigEndian.Uint32(vh[off+16:])
	count := binary.BigEndian.Uint32(vh[off+20:])
	if total == 0 || start == 0 || count == 0 || count != total {
		return 0, 0, fmt.Errorf("HFS+ fork@%d has invalid extent (total=%d start=%d count=%d)", off, total, start, count)
	}
	if uint64(start)+uint64(count) > uint64(totalBlocks) {
		return 0, 0, fmt.Errorf("HFS+ fork@%d extent lies outside volume", off)
	}
	return start, count, nil
}
