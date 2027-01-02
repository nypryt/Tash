// HFS+ volume writer for ZAAP's pure-Go DMG path.
//
// Adapted from wintomac's MIT-licensed hfs package (Copyright (c) 2026
// samaidev); see LICENSE-wintomac.txt. Layout (hfsBlockSize 4096):
//
//	bytes 0..1023     reserved (zero)
//	byte 1024         volume header
//	block 1..         allocation bitmap
//	next              file content extents
//	next              catalog B-tree (header node + leaves/index nodes)
//	next              extents overflow B-tree (single header node, empty)
//	next              attributes B-tree (single header node, empty)
//	len-1024          alternate volume header
//
// Volume semantics: root is the CONTENTS of the volume root. The root
// folder itself is CNID 2 and gets a catalog record keyed (parent 1,
// volumeName), as macOS expects; the tree's children are placed directly in
// the volume root (parent CNID 2).
//
// Field references: Apple TN1150 "HFS Plus Volume Format", Apple
// hfs_format.h, and the Linux fs/hfsplus on-disk structs.
package zaap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	hfsBlockSize = 4096
	hfsVHOffset  = 1024
	hfsSig       = 0x482B // 'H+' (big-endian on disk)

	// Catalog B-tree nodes are 32 KiB: one leaf then holds roughly 90
	// entries (a file costs a ~256-byte record plus a thread record).
	// Larger catalogs spill into chained leaves with index nodes above.
	catNodeSize   = 32768
	smallNodeSize = 4096 // extents/attributes B-tree node size

	rootParentID  = 1  // kHFSRootParentID: parent of the root folder record
	rootFolderID  = 2  // kHFSRootFolderID
	firstUserCNID = 16 // kHFSFirstUserCNID

	hfsEpoch = 2082844800 // seconds between 1904-01-01 and 1970-01-01

	maxCatKeyLen  = 516 // kHFSMaxCatalogKeyLength (parentID + name, w/o keyLength)
	maxExtKeyLen  = 10  // kHFSMaxExtentKeyLength
	maxAttrKeyLen = 266 // attributes B-tree maxKeyLength, matches hdiutil

	// File mode bits (HFSPlusBSDInfo.mode carries full unix type+perm bits).
	modeDir     = 0o40755
	modeRegular = 0o100755
	modeSymlink = 0o120777
)

// hfsNode is one node of an in-memory HFS+ volume tree. It mirrors the
// subset of HFS+ needed by ZAAP: directories, regular files and symlinks
// (a file whose data fork holds the link target).
type hfsNode struct {
	Name      string
	IsDir     bool
	IsSymlink bool
	Children  []*hfsNode
	Data      []byte
	// UnixMode overrides the default mode (040755 dir, 0100755 file,
	// 0120777 symlink) when non-zero.
	UnixMode uint32
}

var errHFSTooSmall = errors.New("hfs: volume too small")

// entry is one catalog record to place.
type entry struct {
	parent  uint32
	name    string
	node    *hfsNode
	cnid    uint32
	blocks  []uint32 // allocated block list for file data (one contiguous run)
	isDir   bool
	valence uint32 // direct children count (dirs)
}

// Writer assembles a volume image.
type Writer struct {
	img         []byte
	totalBlocks uint32
	allocStart  uint32
	nextBlock   uint32
	nextCNID    uint32
	now         uint32
	fileCount   uint32
	folderCount uint32
	tooSmall    bool
	catalog     []entry
}

// BuildHFS writes volumeName containing root as a deterministic HFS+
// volume image sized tightly to its contents. The same inputs and timestamp
// always produce identical bytes.
func BuildHFS(volumeName string, root *hfsNode, timestamp time.Time) ([]byte, error) {
	if volumeName == "" {
		return nil, errors.New("hfs: volume name required")
	}
	if root == nil || !root.IsDir {
		return nil, errors.New("hfs: root must be a directory node")
	}
	if timestamp.IsZero() {
		timestamp = DefaultTimestamp
	}
	macTime := timestamp.Unix() + hfsEpoch
	if macTime <= 0 {
		macTime = 1
	}

	// Compute the minimum number of 4 KiB blocks: header block, data
	// blocks, two B-tree header blocks, the alt volume header, and a
	// conservative catalog reservation (two 32 KiB nodes: one header and
	// one leaf). If the catalog grows beyond that, grow and retry.
	dataBlocks := uint32(0)
	var walk func(n *hfsNode)
	walk = func(n *hfsNode) {
		if !n.IsDir {
			dataBlocks += (uint32(len(n.Data)) + hfsBlockSize - 1) / hfsBlockSize
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	total := uint32(1) + dataBlocks + 2*8 + 2 + 1 + 2
	for attempts := 0; attempts < 4096; attempts++ {
		img, err := buildHFSImage(volumeName, root, uint32(macTime), total)
		if err == nil {
			return img, nil
		}
		if !errors.Is(err, errHFSTooSmall) {
			return nil, err
		}
		total += 8
	}
	return nil, errors.New("hfs: unable to size volume image")
}

func buildHFSImage(volumeName string, root *hfsNode, macTime uint32, totalBlocks uint32) ([]byte, error) {
	if totalBlocks < 4 {
		return nil, errHFSTooSmall
	}
	w := &Writer{
		img:         make([]byte, int(totalBlocks)*hfsBlockSize),
		totalBlocks: totalBlocks,
		// block 0 holds the 1024 reserved bytes + volume header; the
		// allocation bitmap starts immediately after it (block 1), exactly
		// like hdiutil-created volumes
		nextBlock: 1,
		nextCNID:  firstUserCNID,
		now:       macTime,
	}
	// root folder = CNID 2; its children are the volume root contents
	w.catalog = append(w.catalog, entry{
		parent: rootParentID, name: volumeName,
		node: root, cnid: rootFolderID, isDir: true,
		valence: uint32(len(root.Children)),
	})
	// note: the root folder is NOT counted in the VH folderCount (matches
	// hdiutil volumes and fsck's expectation)
	kids := make([]*hfsNode, len(root.Children))
	copy(kids, root.Children)
	sort.Slice(kids, func(a, b int) bool { return hfsKeyLess(kids[a].Name, kids[b].Name) })
	for _, k := range kids {
		if err := w.collect(k.Name, k, rootFolderID); err != nil {
			return nil, err
		}
	}
	if err := w.layout(volumeName); err != nil {
		return nil, err
	}
	return w.img, nil
}

// collect gathers catalog entries recursively.
func (w *Writer) collect(name string, t *hfsNode, parent uint32) error {
	id := w.nextCNID
	w.nextCNID++
	e := entry{parent: parent, name: name, node: t, cnid: id, isDir: t.IsDir}
	if t.IsDir {
		e.valence = uint32(len(t.Children))
	}
	w.catalog = append(w.catalog, e)
	if t.IsDir {
		w.folderCount++
		kids := make([]*hfsNode, len(t.Children))
		copy(kids, t.Children)
		sort.Slice(kids, func(a, b int) bool { return hfsKeyLess(kids[a].Name, kids[b].Name) })
		for _, k := range kids {
			if err := w.collect(k.Name, k, id); err != nil {
				return err
			}
		}
	} else {
		w.fileCount++
	}
	return nil
}

func (w *Writer) layout(volumeName string) error {
	// 1. allocation bitmap (starts at block 1, right after the VH block)
	bmBytes := (w.totalBlocks + 7) / 8
	bmBlocks := (bmBytes + hfsBlockSize - 1) / hfsBlockSize
	w.allocStart = w.nextBlock
	w.nextBlock += bmBlocks
	// 2. file data extents FIRST: each file gets ONE contiguous block range
	// so a single extent descriptor covers the whole file.
	for i := range w.catalog {
		e := &w.catalog[i]
		if !e.isDir && len(e.node.Data) > 0 {
			n := (uint32(len(e.node.Data)) + hfsBlockSize - 1) / hfsBlockSize
			start := w.nextBlock
			if uint64(start+n) > uint64(w.totalBlocks) {
				return errHFSTooSmall
			}
			for b := uint32(0); b < n; b++ {
				e.blocks = append(e.blocks, start+b)
				off := int((start + b) * hfsBlockSize)
				chunk := e.node.Data[int(b)*hfsBlockSize:]
				if len(chunk) > hfsBlockSize {
					chunk = chunk[:hfsBlockSize]
				}
				copy(w.img[off:off+len(chunk)], chunk)
			}
			w.nextBlock += n
		}
	}
	// 3. catalog B-tree (header node + leaf)
	catStart, catNodes, err := w.buildCatalog(volumeName)
	if err != nil {
		return err
	}
	// 4. extents & attributes B-trees (single empty header node each)
	if uint64(w.nextBlock)+3 > uint64(w.totalBlocks) {
		return errHFSTooSmall
	}
	extBlock := w.nextBlock
	w.writeEmptyBTree(extBlock, maxExtKeyLen, 0x2)
	w.nextBlock++
	attrBlock := w.nextBlock
	w.writeEmptyBTree(attrBlock, 266, 0x6)
	w.nextBlock++
	// 5. allocation bitmap content: mark blocks [0, nextBlock) used plus
	// the last block (alternate volume header)
	bm := make([]byte, bmBytes)
	for b := uint32(0); b < w.nextBlock; b++ {
		bm[b/8] |= 1 << (7 - b%8)
	}
	last := w.totalBlocks - 1
	bm[last/8] |= 1 << (7 - last%8)
	bmOff := int(w.allocStart) * hfsBlockSize
	copy(w.img[bmOff:bmOff+len(bm)], bm)
	// 6. volume header + alternate volume header (hdiutil stores the
	// alternate header with attributes = 0)
	vh := w.buildVolumeHeader(volumeName, bmBytes, bmBlocks, catStart, catNodes, extBlock, attrBlock)
	copy(w.img[hfsVHOffset:hfsVHOffset+512], vh)
	alt := append([]byte(nil), vh...)
	binary.BigEndian.PutUint32(alt[4:], 0)
	off := len(w.img) - hfsVHOffset
	copy(w.img[off:off+512], alt)
	return nil
}

// buildCatalog writes the catalog B-tree per TN1150: a header node
// (node 0), as many leaf nodes as the record count requires, chained
// fLink/bLink, and index levels up to a single root. Node numbers are
// RELATIVE to the fork start (header = 0). Each leaf holds as many records
// as fit between byte 14 (upward records) and the descending offset array;
// each index record is key || childNodeNum, and the last entry of an index
// node is a bare child pointer (no key).
func (w *Writer) buildCatalog(volumeName string) (uint32, uint32, error) {
	start := w.nextBlock
	type rec struct {
		key  []byte
		data []byte
	}
	var recs []rec
	for _, e := range w.catalog {
		key := encodeCatalogKey(e.parent, e.name)
		var data []byte
		if e.isDir {
			data = encodeFolderRecord(e, w.now)
		} else {
			data = encodeFileRecord(e, w.now)
		}
		recs = append(recs, rec{key: key, data: data})
		// thread record: CNID -> (parent, name)
		tkey := encodeThreadKey(e.cnid)
		tdata := encodeThreadRecord(e.parent, e.name, e.isDir)
		recs = append(recs, rec{key: tkey, data: tdata})
	}
	sort.Slice(recs, func(a, b int) bool { return keyLess(recs[a].key, recs[b].key) })

	// pack records into leaf nodes
	type leaf struct {
		records [][]byte // each = key || data
	}
	var leaves []leaf
	for i := 0; i < len(recs); {
		var ln leaf
		for i < len(recs) {
			r := recs[i]
			b := append(r.key, r.data...)
			size := 14
			for _, ex := range ln.records {
				size += len(ex)
			}
			if size+len(b) > catNodeSize-2*(len(ln.records)+2) {
				break
			}
			ln.records = append(ln.records, b)
			i++
		}
		if len(ln.records) == 0 {
			return 0, 0, fmt.Errorf("hfs: catalog record %d too large for one node", i)
		}
		leaves = append(leaves, ln)
	}

	nodesUsed := uint32(1) // header node = node 0

	// emit leaf nodes, chained
	leafNodeNums := make([]uint32, len(leaves))
	for i := range leaves {
		leafNodeNums[i] = nodesUsed
		nodesUsed++
	}
	writeLeaf := func(nodeNum uint32, records [][]byte, next uint32) {
		blk := make([]byte, catNodeSize)
		binary.BigEndian.PutUint32(blk[0:], next) // fLink
		blk[8] = 0xFF                             // kind: leaf
		blk[9] = 1                                // height: leaf level
		binary.BigEndian.PutUint16(blk[10:], uint16(len(records)))
		off := 14
		var offs []uint16
		for _, b := range records {
			copy(blk[off:off+len(b)], b)
			offs = append(offs, uint16(off))
			off += len(b)
		}
		// descending offset array: record i at nodeSize-2*(i+1), free-space
		// entry at nodeSize-2*(n+1)
		for i, o := range offs {
			binary.BigEndian.PutUint16(blk[catNodeSize-2*(i+1):], o)
		}
		binary.BigEndian.PutUint16(blk[catNodeSize-2*(len(offs)+1):], uint16(off))
		block := start + nodeNum*(catNodeSize/hfsBlockSize)
		if uint64(block)+catNodeSize/hfsBlockSize > uint64(w.totalBlocks) {
			w.tooSmall = true
			return
		}
		copy(w.img[int(block)*hfsBlockSize:int(block)*hfsBlockSize+catNodeSize], blk)
	}
	for i := range leaves {
		next := uint32(0)
		if i < len(leaves)-1 {
			next = leafNodeNums[i+1]
		}
		writeLeaf(leafNodeNums[i], leaves[i].records, next)
		if w.tooSmall {
			return 0, 0, errHFSTooSmall
		}
		if i > 0 { // bLink = previous leaf
			block := start + leafNodeNums[i]*(catNodeSize/hfsBlockSize)
			binary.BigEndian.PutUint32(w.img[int(block)*hfsBlockSize+4:], leafNodeNums[i-1])
		}
	}
	firstLeaf := uint32(0)
	if len(leafNodeNums) > 0 {
		firstLeaf = leafNodeNums[0]
	}
	lastLeaf := uint32(0)
	if len(leafNodeNums) > 0 {
		lastLeaf = leafNodeNums[len(leafNodeNums)-1]
	}

	// index levels (see idxEntry). Per TN1150 (and observed hdiutil output):
	// every index record is key || childNodeNum, and ONE trailing child
	// pointer follows the last record — the node's final child, which has
	// no key record of its own. numRecords counts only the keyed records.
	writeIndex := func(nodeNum uint32, entries []idxEntry, lastChild uint32, height uint16) {
		blk := make([]byte, catNodeSize)
		blk[8] = 0x00 // kind: index
		blk[9] = byte(height)
		binary.BigEndian.PutUint16(blk[10:], uint16(len(entries)))
		off := 14
		var offs []uint16
		for _, e := range entries {
			b := append(append([]byte(nil), e.key...), be32(e.child)...)
			copy(blk[off:off+len(b)], b)
			offs = append(offs, uint16(off))
			off += len(b)
		}
		copy(blk[off:off+4], be32(lastChild)) // trailing child pointer
		end := off + 4
		for i, o := range offs {
			binary.BigEndian.PutUint16(blk[catNodeSize-2*(i+1):], o)
		}
		binary.BigEndian.PutUint16(blk[catNodeSize-2*(len(offs)+1):], uint16(end)) // free-space start
		block := start + nodeNum*(catNodeSize/hfsBlockSize)
		if uint64(block)+catNodeSize/hfsBlockSize > uint64(w.totalBlocks) {
			w.tooSmall = true
			return
		}
		copy(w.img[int(block)*hfsBlockSize:int(block)*hfsBlockSize+catNodeSize], blk)
	}

	treeDepth := uint16(1)
	var root uint32
	if len(leaves) == 1 {
		root = leafNodeNums[0]
	} else {
		// index levels. Every level is a list of (key, child) pairs for
		// children 0..n-1 plus ONE trailing child (the last). Each index
		// node covers a slice of the pairs; the sibling following its last
		// keyed child becomes its trailing pointer.
		var keys [][]byte
		var nums []uint32
		for i := 0; i < len(leaves)-1; i++ {
			keys = append(keys, firstKey(leaves[i].records))
			nums = append(nums, leafNodeNums[i])
		}
		trailing := leafNodeNums[len(leafNodeNums)-1]
		height := uint16(2)
		for {
			var groups [][]idxEntry
			groupTrail := []uint32{}
			nodeNums := []uint32{}
			for i := 0; i < len(nums); {
				var g []idxEntry
				for i < len(nums) && len(g) < maxIndexEntriesPerNode {
					g = append(g, idxEntry{key: keys[i], child: nums[i]})
					i++
				}
				num := nodesUsed
				nodesUsed++
				nodeNums = append(nodeNums, num)
				groups = append(groups, g)
				// trailing pointer of this node = the child following its
				// last keyed child: the next keyed child, or the level's
				// trailing child when the group ends the level
				if i < len(nums) {
					groupTrail = append(groupTrail, nums[i])
				} else {
					groupTrail = append(groupTrail, trailing)
				}
			}
			for ni, g := range groups {
				writeIndex(nodeNums[ni], g, groupTrail[ni], height)
			}
			if len(nodeNums) == 1 {
				root = nodeNums[0]
				treeDepth = height
				break
			}
			// next level up: the children are this level's index nodes; each
			// contributes the key of its FIRST entry (its minimum routed
			// key), except the last one which becomes the trailing child
			keys = nil
			nums = nodeNums[:len(nodeNums)-1]
			for i := 0; i < len(nodeNums)-1; i++ {
				keys = append(keys, groups[i][0].key)
			}
			trailing = nodeNums[len(nodeNums)-1]
			height++
			treeDepth = height
		}
	}

	// header node (node 0)
	hdr := make([]byte, catNodeSize)
	hdr[8] = 1                              // kind = header node
	binary.BigEndian.PutUint16(hdr[10:], 3) // numRecords: header, user data, map
	// BTHeaderRec (offsets relative to node start, after the 14-byte node
	// descriptor). Node numbers are RELATIVE to the fork start.
	binary.BigEndian.PutUint16(hdr[14:], treeDepth)         // treeDepth
	binary.BigEndian.PutUint32(hdr[16:], root)              // rootNode
	binary.BigEndian.PutUint32(hdr[20:], uint32(len(recs))) // leafRecords
	binary.BigEndian.PutUint32(hdr[24:], firstLeaf)         // firstLeafNode
	binary.BigEndian.PutUint32(hdr[28:], lastLeaf)          // lastLeafNode
	binary.BigEndian.PutUint16(hdr[32:], catNodeSize)       // nodeSize
	binary.BigEndian.PutUint16(hdr[34:], maxCatKeyLen)      // maxKeyLength
	binary.BigEndian.PutUint32(hdr[36:], nodesUsed)         // totalNodes
	binary.BigEndian.PutUint32(hdr[40:], 0)                 // freeNodes
	binary.BigEndian.PutUint32(hdr[46:], catNodeSize)       // clumpSize
	hdr[50] = 0                                             // btreeType: kHFSBTreeType
	hdr[51] = 0xCF                                          // keyCompareType: case folding
	hdr[52] = 0x6                                           // attributes: kBTBigKeysMask | kBTVariableIndexRecordsMask
	// header-node record offsets: 14 (BTHeaderRec), 120 (user data, 128
	// bytes), 248 (map record, 256 bytes) — stored descending like all
	// B-tree offset arrays
	offs2 := []uint16{14, 120, 248}
	for i, o := range offs2 {
		binary.BigEndian.PutUint16(hdr[catNodeSize-2*(i+1):], o)
	}
	binary.BigEndian.PutUint16(hdr[catNodeSize-2*(len(offs2)+1):], 504) // free-space start
	// map record: node allocation bitmap, 1 bit per node, MSB first,
	// 1 = in use.
	for n := uint32(0); n < nodesUsed; n++ {
		hdr[248+n/8] |= 1 << (7 - n%8)
	}
	if w.tooSmall {
		return 0, 0, errHFSTooSmall
	}
	if uint64(start)+uint64(nodesUsed)*(catNodeSize/hfsBlockSize) > uint64(w.totalBlocks) {
		return 0, 0, errHFSTooSmall
	}
	copy(w.img[int(start)*hfsBlockSize:int(start)*hfsBlockSize+catNodeSize], hdr)
	w.nextBlock = start + nodesUsed*(catNodeSize/hfsBlockSize)
	return start, nodesUsed, nil
}

const maxIndexEntriesPerNode = 200

// idxEntry is one entry of an index node: the child pointer plus the key
// that routes to it (nil for the last child of a node).
type idxEntry struct {
	key   []byte
	child uint32
}

// firstKey returns the key bytes (with its length field) of a leaf's first
// record.
func firstKey(records [][]byte) []byte {
	if len(records) == 0 {
		return nil
	}
	keyLen := int(binary.BigEndian.Uint16(records[0]))
	return records[0][:2+keyLen]
}

// firstKeyOfGroup returns the first non-nil key of an index group.
func firstKeyOfGroup(entries []idxEntry) []byte {
	for _, e := range entries {
		if e.key != nil {
			return e.key
		}
	}
	return nil
}

// ---------------------------------------------------------------- key/record encoders

// encodeCatalogKey serializes HFSPlusCatalogKey: keyLength (including the
// keyLength field and the name characters, excluding the name-length field),
// parentID, name (UTF-16BE).
func encodeCatalogKey(parent uint32, name string) []byte {
	nb := utf16be(name)
	b := make([]byte, 8, 8+len(nb))
	binary.BigEndian.PutUint32(b[2:6], parent)
	binary.BigEndian.PutUint16(b[6:], uint16(len(nb)/2))
	b = append(b, nb...)
	binary.BigEndian.PutUint16(b[0:], uint16(6+len(nb)))
	return b
}

func encodeThreadKey(cnid uint32) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint16(b[0:], 6)
	binary.BigEndian.PutUint32(b[2:], cnid)
	binary.BigEndian.PutUint16(b[6:], 0) // empty name
	return b
}

func utf16be(s string) []byte {
	var out []byte
	for _, r := range s {
		if r > 0xFFFF {
			r1, r2 := surrogate(r)
			out = append(out, byte(r1>>8), byte(r1), byte(r2>>8), byte(r2))
		} else {
			out = append(out, byte(r>>8), byte(r))
		}
	}
	return out
}

func surrogate(r rune) (uint16, uint16) {
	r -= 0x10000
	return uint16(0xD800 + (r >> 10)), uint16(0xDC00 + (r & 0x3FF))
}

// encodeFolderRecord serializes HFSPlusCatalogFolder (88 bytes).
func encodeFolderRecord(e entry, now uint32) []byte {
	b := make([]byte, 88)
	binary.BigEndian.PutUint16(b[0:], 1) // kHFSPlusFolderRecord
	binary.BigEndian.PutUint32(b[4:], e.valence)
	binary.BigEndian.PutUint32(b[8:], e.cnid)
	putDates(b[12:], now)
	putBSDInfo(b[32:], modeFor(e))
	binary.BigEndian.PutUint32(b[80:], noEncodingHint)
	return b
}

// encodeFileRecord serializes HFSPlusCatalogFile (248 bytes: 88-byte fixed
// part + 80-byte data fork + 80-byte resource fork). Symlinks are file
// records whose data fork holds the target path.
func encodeFileRecord(e entry, now uint32) []byte {
	b := make([]byte, 248)
	binary.BigEndian.PutUint16(b[0:], 2) // kHFSPlusFileRecord
	binary.BigEndian.PutUint32(b[8:], e.cnid)
	putDates(b[12:], now)
	putBSDInfo(b[32:], modeFor(e))
	binary.BigEndian.PutUint32(b[80:], noEncodingHint)
	// data fork (offset 88): logicalSize u64, clumpSize u32, totalBlocks u32,
	// 8 x HFSPlusExtentDescriptor (startBlock u32, blockCount u32)
	logical := uint64(len(e.node.Data))
	total := uint32(len(e.blocks))
	binary.BigEndian.PutUint64(b[88:96], logical)
	binary.BigEndian.PutUint32(b[100:104], total)
	if total > 0 {
		binary.BigEndian.PutUint32(b[104:], e.blocks[0])
		binary.BigEndian.PutUint32(b[108:], total)
	}
	// resource fork (offset 168) stays zero
	return b
}

// modeFor returns the unix mode for a catalog entry, honoring an explicit
// Tree.UnixMode override.
func modeFor(e entry) uint16 {
	if e.node.UnixMode != 0 {
		return uint16(e.node.UnixMode)
	}
	switch {
	case e.isDir:
		return modeDir
	case e.node.IsSymlink:
		return modeSymlink
	default:
		return modeRegular
	}
}

// putDates writes createDate/contentModDate/attributeModDate/accessDate and
// a zero backupDate.
func putDates(b []byte, now uint32) {
	binary.BigEndian.PutUint32(b[0:], now)
	binary.BigEndian.PutUint32(b[4:], now)
	binary.BigEndian.PutUint32(b[8:], now)
	binary.BigEndian.PutUint32(b[12:], now)
	binary.BigEndian.PutUint32(b[16:], 0)
}

// putBSDInfo writes HFSPlusBSDInfo: owner u32, group u32, adminFlags u8,
// ownerFlags u8, mode u16, special u32 (mode at field offset 10 = record
// offset 42).
func putBSDInfo(b []byte, mode uint16) {
	binary.BigEndian.PutUint32(b[0:], 0)  // owner: root
	binary.BigEndian.PutUint32(b[4:], 80) // group: admin
	b[8] = 0                              // adminFlags
	b[9] = 0                              // ownerFlags
	binary.BigEndian.PutUint16(b[10:], mode)
	binary.BigEndian.PutUint32(b[12:], 0) // special
}

const noEncodingHint = 0xFFFFFFFF // textEncoding: no hint

func encodeThreadRecord(parent uint32, name string, isDir bool) []byte {
	nb := utf16be(name)
	b := make([]byte, 10+len(nb))
	rt := uint16(3) // kHFSPlusFolderThreadRecord
	if !isDir {
		rt = 4 // kHFSPlusFileThreadRecord
	}
	binary.BigEndian.PutUint16(b[0:], rt)
	binary.BigEndian.PutUint32(b[4:], parent)
	binary.BigEndian.PutUint16(b[8:], uint16(len(nb)/2))
	copy(b[10:], nb)
	return b
}

// ---------------------------------------------------------------- key ordering

// keyLess compares two catalog keys: parentID then nodeName with HFS+ style
// case-insensitive folding.
func keyLess(a, b []byte) bool {
	pa := binary.BigEndian.Uint32(a[2:6])
	pb := binary.BigEndian.Uint32(b[2:6])
	if pa != pb {
		return pa < pb
	}
	na := int(binary.BigEndian.Uint16(a[6:8]))
	nb := int(binary.BigEndian.Uint16(b[6:8]))
	if 8+na*2 > len(a) {
		na = (len(a) - 8) / 2
	}
	if 8+nb*2 > len(b) {
		nb = (len(b) - 8) / 2
	}
	sa := decodeUTF16(a[8 : 8+na*2])
	sb := decodeUTF16(b[8 : 8+nb*2])
	return foldLess(sa, sb)
}

func decodeUTF16(b []byte) string {
	var sb strings.Builder
	for i := 0; i+1 < len(b); i += 2 {
		u := rune(binary.BigEndian.Uint16(b[i : i+2]))
		sb.WriteRune(u)
	}
	return sb.String()
}

// foldLess orders names case-insensitively (simple-fold-to-lower
// approximation of the HFS+ case-folding comparison).
func foldLess(a, b string) bool {
	la, lb := []rune(a), []rune(b)
	n := len(la)
	if len(lb) < n {
		n = len(lb)
	}
	for i := 0; i < n; i++ {
		ca := foldRune(la[i])
		cb := foldRune(lb[i])
		if ca != cb {
			return ca < cb
		}
	}
	return len(la) < len(lb)
}

func foldRune(r rune) rune {
	return unicode.ToLower(unicode.ToUpper(r))
}

func hfsKeyLess(a, b string) bool { return foldLess(a, b) }

// ---------------------------------------------------------------- volume header

func (w *Writer) buildVolumeHeader(name string, bmBytes, bmBlocks, catStart, catNodes, extBlock, attrBlock uint32) []byte {
	vh := make([]byte, 512)
	binary.BigEndian.PutUint16(vh[0:], hfsSig)
	binary.BigEndian.PutUint16(vh[2:], 4)          // version: pure HFS+
	binary.BigEndian.PutUint32(vh[4:], 0x80000100) // attributes: 0x80000100 matches hdiutil's clean-unmount state (the unmounted bit is 0x100, not 0x1)
	binary.BigEndian.PutUint32(vh[8:], 0x31302E30) // lastMountedVersion '10.0'
	binary.BigEndian.PutUint32(vh[12:], 0)         // journalInfoBlock: none
	binary.BigEndian.PutUint32(vh[16:], w.now)     // createDate
	binary.BigEndian.PutUint32(vh[20:], w.now)     // modifyDate
	binary.BigEndian.PutUint32(vh[28:], w.now)     // checkedDate
	binary.BigEndian.PutUint32(vh[32:], w.fileCount)
	binary.BigEndian.PutUint32(vh[36:], w.folderCount)
	binary.BigEndian.PutUint32(vh[40:], hfsBlockSize)
	binary.BigEndian.PutUint32(vh[44:], w.totalBlocks)
	binary.BigEndian.PutUint32(vh[48:], w.totalBlocks-w.nextBlock-1) // freeBlocks (minus the alternate VH block)
	binary.BigEndian.PutUint32(vh[52:], w.nextBlock)                 // nextAllocation
	binary.BigEndian.PutUint32(vh[56:], 65536)                       // rsrcClumpSize (matches hdiutil)
	binary.BigEndian.PutUint32(vh[60:], 65536)                       // dataClumpSize
	binary.BigEndian.PutUint32(vh[64:], w.nextCNID)                  // nextCatalogID
	binary.BigEndian.PutUint32(vh[68:], 1)                           // writeCount
	binary.BigEndian.PutUint64(vh[72:], 1)                           // encodingsBitmap: MacRoman
	// fork data: logicalSize u64, clumpSize u32, totalBlocks u32, then
	// 8 extent descriptors; fork structs are 80 bytes:
	//   allocationFile 112, extentsFile 192, catalogFile 272,
	//   attributesFile 352, startupFile 432
	putFork := func(off int, logical uint64, totalBlocks, start uint32) {
		binary.BigEndian.PutUint64(vh[off:], logical)
		binary.BigEndian.PutUint32(vh[off+12:], totalBlocks)
		binary.BigEndian.PutUint32(vh[off+16:], start)
		binary.BigEndian.PutUint32(vh[off+20:], totalBlocks)
	}
	putFork(112, uint64(bmBytes), bmBlocks, w.allocStart)                                     // allocationFile
	putFork(192, smallNodeSize, 1, extBlock)                                                  // extentsFile
	putFork(272, uint64(catNodes)*catNodeSize, catNodes*(catNodeSize/hfsBlockSize), catStart) // catalogFile
	putFork(352, smallNodeSize, 1, attrBlock)                                                 // attributesFile
	_ = name
	return vh
}

// writeEmptyBTree writes a single header node for the extents/attributes
// trees (no records, 4 KiB nodes).
func (w *Writer) writeEmptyBTree(block uint32, maxKeyLen uint16, attrMask uint32) {
	hdr := make([]byte, smallNodeSize)
	hdr[8] = 1 // header node
	binary.BigEndian.PutUint16(hdr[10:], 3)
	binary.BigEndian.PutUint16(hdr[14:], 0) // treeDepth: empty
	binary.BigEndian.PutUint32(hdr[16:], 0) // rootNode: none
	binary.BigEndian.PutUint32(hdr[20:], 0) // leafRecords
	binary.BigEndian.PutUint16(hdr[32:], smallNodeSize)
	binary.BigEndian.PutUint16(hdr[34:], maxKeyLen)
	binary.BigEndian.PutUint32(hdr[36:], 1) // totalNodes
	binary.BigEndian.PutUint32(hdr[40:], 0) // freeNodes
	binary.BigEndian.PutUint32(hdr[46:], smallNodeSize)
	// attributes mask matches hdiutil: extents tree 0x2 (variable index
	// records), attributes tree 0x6 (big keys + variable index records)
	binary.BigEndian.PutUint32(hdr[52:], attrMask)
	offs3 := []uint16{14, 120, 248}
	for i, o := range offs3 {
		binary.BigEndian.PutUint16(hdr[smallNodeSize-2*(i+1):], o)
	}
	binary.BigEndian.PutUint16(hdr[smallNodeSize-2*(len(offs3)+1):], 504) // free-space start
	hdr[248] = 0x80                                                       // map record: node 0 in use
	copy(w.img[int(block)*hfsBlockSize:int(block)*hfsBlockSize+smallNodeSize], hdr)
}
