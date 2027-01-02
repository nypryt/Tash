package icon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// WindowsImages returns the PNG renditions placed in Windows icon resources.
func WindowsImages(sourcePNG []byte) ([]IconImage, error) {
	renditions, err := resizedPNGs(sourcePNG, windowsSizes)
	if err != nil {
		return nil, err
	}
	out := make([]IconImage, 0, len(windowsSizes))
	for _, size := range windowsSizes {
		out = append(out, IconImage{Size: size, PNG: renditions[size]})
	}
	return out, nil
}

// ICO builds a PNG-compressed Windows .ico file containing all standard Tash
// icon sizes.
func ICO(sourcePNG []byte) ([]byte, error) {
	images, err := WindowsImages(sourcePNG)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))              // reserved
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))              // type: icon
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(images)))    // count
	dataStart := 6 + 16*len(images)
	offset := dataStart
	for _, img := range images {
		dim := img.Size
		if dim >= 256 {
			dim = 0
		}
		out.WriteByte(byte(dim))                              // width
		out.WriteByte(byte(dim))                              // height
		out.WriteByte(0)                                      // palette count
		out.WriteByte(0)                                      // reserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1)) // planes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(img.PNG)))
		_ = binary.Write(&out, binary.LittleEndian, uint32(offset))
		offset += len(img.PNG)
	}
	for _, img := range images {
		out.Write(img.PNG)
	}
	return out.Bytes(), nil
}

// windowsGroupIcon builds the RT_GROUP_ICON payload for the given renditions.
// Resource IDs are assigned sequentially starting at 1.
func windowsGroupIcon(images []IconImage) []byte {
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))            // reserved
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))            // type: icon
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(images)))  // count
	for i, img := range images {
		dim := img.Size
		if dim >= 256 {
			dim = 0
		}
		out.WriteByte(byte(dim)) // bWidth
		out.WriteByte(byte(dim)) // bHeight
		out.WriteByte(0)         // bColorCount
		out.WriteByte(0)         // bReserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))               // wPlanes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))              // wBitCount
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(img.PNG)))    // dwBytesInRes
		_ = binary.Write(&out, binary.LittleEndian, uint16(i+1))             // nID
	}
	return out.Bytes()
}

type resourceLeaf struct {
	data      []byte
	entryOff  uint32
	dataOff   uint32
	relocOff  []uint32
}

type resourceDir struct {
	offset   uint32
	children []resourceEntry
}

type resourceEntry struct {
	id   uint32
	dir  *resourceDir
	leaf *resourceLeaf
}

func buildResourceTree(images []IconImage, group []byte) (*resourceDir, []*resourceLeaf) {
	var leaves []*resourceLeaf
	iconType := &resourceDir{}
	for i, img := range images {
		leaf := &resourceLeaf{data: img.PNG}
		leaves = append(leaves, leaf)
		iconType.children = append(iconType.children, resourceEntry{
			id: uint32(i + 1),
			dir: &resourceDir{children: []resourceEntry{
				{id: 0x0409, leaf: leaf},
			}},
		})
	}
	groupLeaf := &resourceLeaf{data: group}
	leaves = append(leaves, groupLeaf)
	groupType := &resourceDir{children: []resourceEntry{
		{id: 1, dir: &resourceDir{children: []resourceEntry{
			{id: 0x0409, leaf: groupLeaf},
		}}},
	}}
	// RT_ICON (3) and RT_GROUP_ICON (14), both in ascending ID order.
	root := &resourceDir{children: []resourceEntry{
		{id: 3, dir: iconType},
		{id: 14, dir: groupType},
	}}
	return root, leaves
}

func layoutResourceDirs(root *resourceDir) uint32 {
	pos := uint32(0)
	var walk func(*resourceDir)
	walk = func(d *resourceDir) {
		d.offset = pos
		pos += uint32(16 + 8*len(d.children))
		for _, c := range d.children {
			if c.dir != nil {
				walk(c.dir)
			} else {
				c.leaf.entryOff = pos
				pos += 16
			}
		}
	}
	walk(root)
	return pos
}

func serializeResourceTree(root *resourceDir, leaves []*resourceLeaf) []byte {
	pos := layoutResourceDirs(root)
	for _, leaf := range leaves {
		pos = (pos + 3) &^ 3
		leaf.dataOff = pos
		pos += uint32(len(leaf.data))
	}
	size := (pos + 3) &^ 3
	buf := make([]byte, size)

	var writeDir func(*resourceDir)
	writeDir = func(d *resourceDir) {
		off := int(d.offset)
		// Characteristics, TimeDateStamp, MajorVersion, MinorVersion are zero.
		binary.LittleEndian.PutUint16(buf[off+12:off+14], 0) // NumberOfNamedEntries
		binary.LittleEndian.PutUint16(buf[off+14:off+16], uint16(len(d.children)))
		for i, c := range d.children {
			e := off + 16 + 8*i
			binary.LittleEndian.PutUint32(buf[e:e+4], c.id)
			if c.dir != nil {
				writeDir(c.dir)
				binary.LittleEndian.PutUint32(buf[e+4:e+8], 0x80000000|c.dir.offset)
			} else {
				binary.LittleEndian.PutUint32(buf[e+4:e+8], c.leaf.entryOff)
			}
		}
	}
	writeDir(root)
	for _, leaf := range leaves {
		off := int(leaf.entryOff)
		// OffsetToData is relative to the section in the object file; the COFF
		// relocation below turns it into an RVA when linked. The addend is the
		// offset of the payload inside the resource section.
		binary.LittleEndian.PutUint32(buf[off:off+4], leaf.dataOff)
		binary.LittleEndian.PutUint32(buf[off+4:off+8], uint32(len(leaf.data)))
		binary.LittleEndian.PutUint32(buf[off+8:off+12], 0)  // CodePage
		binary.LittleEndian.PutUint32(buf[off+12:off+16], 0) // Reserved
		leaf.relocOff = append(leaf.relocOff, uint32(off))
		copy(buf[int(leaf.dataOff):], leaf.data)
	}
	return buf
}

// SYSO builds a pure-Go PE COFF resource object (.syso) containing the Tash
// icon for goarch (amd64, arm64 or 386). The Go linker accepts the object and
// emits it as the executable's .rsrc section. Output is deterministic.
func SYSO(sourcePNG []byte, goarch string) ([]byte, error) {
	var machine uint16
	var relocType uint16
	switch goarch {
	case "amd64":
		machine = 0x8664
		relocType = 0x0003 // IMAGE_REL_AMD64_ADDR32NB
	case "arm64":
		machine = 0xaa64
		relocType = 0x0002 // IMAGE_REL_ARM64_ADDR32NB
	case "386":
		machine = 0x014c
		relocType = 0x0007 // IMAGE_REL_I386_DIR32NB
	default:
		return nil, fmt.Errorf("icon: unsupported Windows architecture %q", goarch)
	}
	images, err := WindowsImages(sourcePNG)
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, errors.New("icon: no Windows icon renditions")
	}
	root, leaves := buildResourceTree(images, windowsGroupIcon(images))
	section := serializeResourceTree(root, leaves)

	// Collect relocations for every resource data entry's OffsetToData field.
	var relocOffsets []uint32
	for _, leaf := range leaves {
		relocOffsets = append(relocOffsets, leaf.relocOff...)
	}

	const (
		fileHeaderLen    = 20
		sectionHeaderLen = 40
		symbolSize       = 18
		relocSize        = 10
	)
	rawStart := uint32(fileHeaderLen + sectionHeaderLen)
	relocStart := rawStart + uint32(len(section))
	symbolStart := relocStart + uint32(len(relocOffsets))*relocSize
	symbolStart = (symbolStart + 3) &^ 3
	fileLen := int(symbolStart) + symbolSize + 4

	out := make([]byte, fileLen)
	// COFF file header.
	binary.LittleEndian.PutUint16(out[0:2], machine)
	binary.LittleEndian.PutUint16(out[2:4], 1) // one section
	binary.LittleEndian.PutUint32(out[4:8], 0) // deterministic timestamp
	binary.LittleEndian.PutUint32(out[8:12], symbolStart)
	binary.LittleEndian.PutUint32(out[12:16], 1) // one symbol
	binary.LittleEndian.PutUint16(out[16:18], 0) // no optional header
	binary.LittleEndian.PutUint16(out[18:20], 0)

	// Section header.
	sect := out[20:60]
	copy(sect[0:8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint32(sect[8:12], uint32(len(section)))
	binary.LittleEndian.PutUint32(sect[12:16], 0)
	binary.LittleEndian.PutUint32(sect[16:20], uint32(len(section)))
	binary.LittleEndian.PutUint32(sect[20:24], rawStart)
	binary.LittleEndian.PutUint32(sect[24:28], relocStart)
	binary.LittleEndian.PutUint32(sect[28:32], 0)
	binary.LittleEndian.PutUint16(sect[32:34], 0)
	binary.LittleEndian.PutUint16(sect[34:36], uint16(len(relocOffsets)))
	binary.LittleEndian.PutUint32(sect[36:40], 0)
	binary.LittleEndian.PutUint32(sect[36:40], 0)
	binary.LittleEndian.PutUint32(sect[36:40], 0)
	binary.LittleEndian.PutUint32(sect[32:36], 0)
	// Section characteristics: initialized data + readable.
	binary.LittleEndian.PutUint32(sect[36:40], 0x40000040)

	copy(out[rawStart:], section)
	for i, off := range relocOffsets {
		r := out[int(relocStart)+i*relocSize:]
		binary.LittleEndian.PutUint32(r[0:4], off)
		binary.LittleEndian.PutUint32(r[4:8], 0)   // section symbol index
		binary.LittleEndian.PutUint16(r[8:10], relocType)
	}

	// COFF section symbol (static, type 0, name starting with '.') referenced
	// by the relocations above. Value 0 means the addend is the section offset.
	sym := out[symbolStart:]
	copy(sym[0:8], []byte(".rsrc\x00\x00\x00"))
	binary.LittleEndian.PutUint32(sym[8:12], 0)
	binary.LittleEndian.PutUint16(sym[12:14], 1)
	binary.LittleEndian.PutUint16(sym[14:16], 0)
	sym[16] = 3 // IMAGE_SYM_CLASS_STATIC
	sym[17] = 0
	// String table: 4-byte length (just the length field).
	binary.LittleEndian.PutUint32(out[symbolStart+symbolSize:], 4)

	return out, nil
}
