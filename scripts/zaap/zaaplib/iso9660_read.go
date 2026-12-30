package zaap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

type isoFS struct {
	VolumeID     string
	HasRockRidge bool
	Files        map[string][]byte
	Links        map[string]string
	Dirs         map[string]bool
	Modes        map[string]uint32
}

type suspInfo struct {
	hasSP       bool
	nameDone    bool
	name        string
	pendingName string
	link        string
	pendingLink string
	mode        uint32
	hasPX       bool
}

func parseISO(img []byte) (*isoFS, error) {
	if len(img) < 18*isoSectorSize {
		return nil, errors.New("ISO payload is too small")
	}
	var pvd []byte
	for sector := 16; sector < 32 && (sector+1)*isoSectorSize <= len(img); sector++ {
		d := img[sector*isoSectorSize : (sector+1)*isoSectorSize]
		if string(d[1:6]) != "CD001" {
			continue
		}
		switch d[0] {
		case 1:
			pvd = d
		case 255:
			if pvd == nil {
				return nil, errors.New("ISO has no primary volume descriptor")
			}
		}
		if pvd != nil {
			break
		}
	}
	if pvd == nil {
		return nil, errors.New("ISO primary volume descriptor not found")
	}
	if pvd[6] != 1 {
		return nil, fmt.Errorf("unsupported ISO9660 version %d", pvd[6])
	}
	blockSize := binary.LittleEndian.Uint16(pvd[128:130])
	if blockSize != isoSectorSize {
		return nil, fmt.Errorf("ISO logical block size %d, want %d", blockSize, isoSectorSize)
	}
	spaceSectors := binary.LittleEndian.Uint32(pvd[80:84])
	if uint64(spaceSectors)*isoSectorSize > uint64(len(img)) {
		return nil, fmt.Errorf("ISO volume space (%d sectors) exceeds payload (%d bytes)", spaceSectors, len(img))
	}
	rootLen := int(pvd[156])
	if rootLen < 34 || 156+rootLen > len(pvd) {
		return nil, errors.New("ISO root directory record is malformed")
	}
	rootRec := pvd[156 : 156+rootLen]
	rootExtent := binary.LittleEndian.Uint32(rootRec[2:6])
	rootSize := binary.LittleEndian.Uint32(rootRec[10:14])
	if rootExtent == 0 || rootSize == 0 || rootSize%isoSectorSize != 0 {
		return nil, errors.New("ISO root directory extent is invalid")
	}

	fs := &isoFS{
		VolumeID: strings.TrimRight(string(pvd[40:72]), " "),
		Files:    map[string][]byte{},
		Links:    map[string]string{},
		Dirs:     map[string]bool{},
		Modes:    map[string]uint32{},
	}
	stack := map[string]bool{}
	var walk func(extent, size uint32, prefix string, depth int) error
	walk = func(extent, size uint32, prefix string, depth int) error {
		if depth > 32 {
			return errors.New("ISO directory tree is too deep")
		}
		key := fmt.Sprintf("%d:%d", extent, size)
		if stack[key] {
			return fmt.Errorf("ISO directory cycle at sector %d", extent)
		}
		stack[key] = true
		defer delete(stack, key)

		start := int(extent) * isoSectorSize
		end := start + int(size)
		if start < 0 || end > len(img) || end < start {
			return fmt.Errorf("ISO directory extent %d+%d is out of bounds", extent, size)
		}
		data := img[start:end]
		for sec := 0; sec < len(data); sec += isoSectorSize {
			secEnd := sec + isoSectorSize
			if secEnd > len(data) {
				secEnd = len(data)
			}
			pos := sec
			for pos < secEnd {
				recLen := int(data[pos])
				if recLen == 0 {
					break
				}
				if recLen < 34 || pos+recLen > secEnd {
					return fmt.Errorf("malformed ISO directory record at offset %d", pos)
				}
				rec := data[pos : pos+recLen]
				pos += recLen

				extent := binary.LittleEndian.Uint32(rec[2:6])
				dataLen := binary.LittleEndian.Uint32(rec[10:14])
				flags := rec[25]
				idLen := int(rec[32])
				if idLen == 0 || 33+idLen > recLen {
					return errors.New("malformed ISO file identifier")
				}
				id := rec[33 : 33+idLen]
				suStart := 33 + idLen
				if idLen%2 == 0 {
					suStart++
				}
				if suStart > recLen {
					suStart = recLen
				}
				info, err := parseSUSP(rec[suStart:])
				if err != nil {
					return err
				}
				if idLen == 1 && (id[0] == 0 || id[0] == 1) {
					if id[0] == 0 && info.hasSP {
						fs.HasRockRidge = true
					}
					continue
				}
				name := ""
				if info.nameDone {
					name = info.name
				} else {
					name = strings.TrimSuffix(string(id), ";1")
					name = strings.TrimRight(name, ".")
				}
				if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
					return fmt.Errorf("unsafe ISO entry name %q", name)
				}
				full := name
				if prefix != "" {
					full = prefix + "/" + name
				}
				isDir := flags&0x02 != 0
				if isDir {
					if dataLen == 0 {
						return fmt.Errorf("ISO directory %s has zero extent", full)
					}
					fs.Dirs[full] = true
					if err := walk(extent, dataLen, full, depth+1); err != nil {
						return err
					}
					continue
				}
				if info.link != "" || (info.hasPX && info.mode&0o170000 == 0o120000) {
					fs.Links[full] = info.link
					fs.Modes[full] = info.mode
					continue
				}
				var content []byte
				if dataLen > 0 {
					s := int(extent) * isoSectorSize
					e := s + int(dataLen)
					if s < 0 || e > len(img) || e < s {
						return fmt.Errorf("ISO file %s extent is out of bounds", full)
					}
					content = append([]byte(nil), img[s:e]...)
				} else {
					content = []byte{}
				}
				fs.Files[full] = content
				fs.Modes[full] = info.mode
			}
		}
		return nil
	}
	if err := walk(rootExtent, rootSize, "", 0); err != nil {
		return nil, err
	}
	return fs, nil
}

func parseSUSP(su []byte) (suspInfo, error) {
	var info suspInfo
	for off := 0; off+4 <= len(su); {
		l := int(su[off+2])
		if l == 0 {
			break // zero padding at end of system use area
		}
		if l < 4 || off+l > len(su) {
			return info, fmt.Errorf("malformed SUSP entry at offset %d", off)
		}
		sig := string(su[off : off+2])
		payload := su[off+4 : off+l]
		switch sig {
		case "SP":
			if len(payload) >= 2 && payload[0] == 0xBE && payload[1] == 0xEF {
				info.hasSP = true
			}
		case "NM":
			if len(payload) < 1 {
				return info, errors.New("malformed Rock Ridge NM entry")
			}
			flags := payload[0]
			part := string(payload[1:])
			info.pendingName += part
			if flags&0x01 == 0 { // 0x01 = continued in next NM entry
				info.name = info.pendingName
				info.pendingName = ""
				info.nameDone = true
			}
		case "SL":
			if err := parseSL(payload, &info); err != nil {
				return info, err
			}
		case "PX":
			if len(payload) < 4 {
				return info, errors.New("malformed Rock Ridge PX entry")
			}
			info.mode = binary.LittleEndian.Uint32(payload[0:4])
			info.hasPX = true
		}
		off += l
	}
	return info, nil
}

func parseSL(payload []byte, info *suspInfo) error {
	if len(payload) < 1 {
		return errors.New("malformed Rock Ridge SL entry")
	}
	// payload[0] is the entry flags byte (continuation); component records
	// follow as [flags byte][length byte][name bytes].
	for pos := 1; pos < len(payload); {
		if pos+2 > len(payload) {
			return errors.New("malformed Rock Ridge SL component")
		}
		cflags := payload[pos]
		clen := int(payload[pos+1])
		pos += 2
		if pos+clen > len(payload) {
			return errors.New("malformed Rock Ridge SL component length")
		}
		data := string(payload[pos : pos+clen])
		pos += clen
		switch {
		case cflags&0x08 != 0:
			info.link = "/"
		case cflags&0x02 != 0:
			info.link = joinLinkPath(info.link, ".")
		case cflags&0x04 != 0:
			info.link = joinLinkPath(info.link, "..")
		default:
			info.pendingLink += data
			if cflags&0x01 == 0 { // component continued
				info.link = joinLinkPath(info.link, info.pendingLink)
				info.pendingLink = ""
			}
		}
	}
	return nil
}

func joinLinkPath(base, comp string) string {
	if base == "" {
		return comp
	}
	if strings.HasSuffix(base, "/") {
		return base + comp
	}
	return base + "/" + comp
}
