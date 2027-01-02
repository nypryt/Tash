package zaap

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"unicode/utf16"
)

// GPT framing for the pure-Go DMG. macOS's diskimages framework expects a
// partitioned disk image (protective MBR, primary/backup GPT, Apple_HFS
// payload) rather than a bare partitionless blkx; a single-run partitionless
// image fails to mount with "no volume". This layout mirrors the GPTSPUD
// images hdiutil produces.

const (
	gptSectorSize        = 512
	gptEntryCount        = 128
	gptEntrySize         = 128
	gptEntryArraySectors = 32
	gptEntryArrayLBA     = 2
	gptFirstUsableLBA    = 40
	// One free sector before the backup table plus the 32-sector backup
	// entry array and the backup header:
	gptTailSectors = 1 + gptEntryArraySectors + 1
)

var appleHFSPartitionGUID = [16]byte{
	0x00, 0x53, 0x46, 0x48, 0x00, 0x00, 0xAA, 0x11,
	0xAA, 0x11, 0x00, 0x30, 0x65, 0x43, 0xEC, 0xAC,
}

type dmgRegion struct {
	ID          string
	Name        string
	FirstSector uint64
	Sectors     uint64
	Descriptor  uint32
	Data        []byte
}

// buildGPTDisk wraps hfs (a raw HFS+ volume image) in the same GPT layout
// modern hdiutil emits for a single-volume DMG. It returns the whole disk
// image and the region table used to emit the blkx resource entries.
func buildGPTDisk(hfs []byte, volumeName, seed string) ([]byte, []dmgRegion, error) {
	if len(hfs) == 0 || len(hfs)%gptSectorSize != 0 {
		return nil, nil, errors.New("HFS+ volume is not 512-byte sector aligned")
	}
	hfsSectors := uint64(len(hfs) / gptSectorSize)
	total := uint64(gptFirstUsableLBA) + hfsSectors + uint64(gptTailSectors)
	if total > 0xFFFFFFFF {
		return nil, nil, fmt.Errorf("DMG disk too large for GPT (%d sectors)", total)
	}
	disk := make([]byte, int(total)*gptSectorSize)
	copy(disk[gptFirstUsableLBA*gptSectorSize:], hfs)

	entries := gptEntryArray(hfsSectors, volumeName, seed)
	diskGUID := derivedGUID("tash-zaap-gpt-disk:" + seed)
	// sector 0: protective MBR
	mbr := disk[:gptSectorSize]
	e := mbr[446:510]
	e[4] = 0xEE
	binary.LittleEndian.PutUint32(e[8:], 1)
	count := total - 1
	if count > 0xFFFFFFFF {
		count = 0xFFFFFFFF
	}
	binary.LittleEndian.PutUint32(e[12:], uint32(count))
	mbr[510] = 0x55
	mbr[511] = 0xAA
	// primary GPT header + entry array
	copy(disk[gptSectorSize:2*gptSectorSize], gptHeader(1, total-1, gptEntryArrayLBA, total, entries, diskGUID))
	copy(disk[gptEntryArrayLBA*gptSectorSize:(gptEntryArrayLBA+gptEntryArraySectors)*gptSectorSize], entries)
	// backup entry array + header
	backupTableLBA := total - gptEntryArraySectors - 1
	copy(disk[backupTableLBA*gptSectorSize:(backupTableLBA+gptEntryArraySectors)*gptSectorSize], entries)
	copy(disk[(total-1)*gptSectorSize:total*gptSectorSize], gptHeader(total-1, 1, backupTableLBA, total, entries, diskGUID))

	partEnd := uint64(gptFirstUsableLBA) + hfsSectors
	tailFree := total - uint64(gptTailSectors) - partEnd + 1
	regions := []dmgRegion{
		{ID: "-1", Name: "Protective Master Boot Record (MBR : 0)", FirstSector: 0, Sectors: 1, Descriptor: 0},
		{ID: "0", Name: "GPT Header (Primary GPT Header : 1)", FirstSector: 1, Sectors: 1, Descriptor: 1},
		{ID: "1", Name: "GPT Partition Data (Primary GPT Table : 2)", FirstSector: 2, Sectors: gptEntryArraySectors, Descriptor: 2},
		{ID: "2", Name: " (Apple_Free : 3)", FirstSector: gptEntryArrayLBA + gptEntryArraySectors, Sectors: gptFirstUsableLBA - (gptEntryArrayLBA + gptEntryArraySectors), Descriptor: 3},
		{ID: "3", Name: volumeName + " (Apple_HFS : 4)", FirstSector: gptFirstUsableLBA, Sectors: hfsSectors, Descriptor: 4},
		{ID: "4", Name: " (Apple_Free : 5)", FirstSector: partEnd, Sectors: tailFree, Descriptor: 5},
		{ID: "5", Name: "GPT Partition Data (Backup GPT Table : 6)", FirstSector: backupTableLBA, Sectors: gptEntryArraySectors, Descriptor: 6},
		{ID: "6", Name: "GPT Header (Backup GPT Header : 7)", FirstSector: total - 1, Sectors: 1, Descriptor: 7},
	}
	for i := range regions {
		r := &regions[i]
		start := r.FirstSector * gptSectorSize
		end := (r.FirstSector + r.Sectors) * gptSectorSize
		if end > uint64(len(disk)) || start > end {
			return nil, nil, fmt.Errorf("GPT region %q lies outside disk", r.Name)
		}
		r.Data = disk[start:end]
	}
	return disk, regions, nil
}

func (r dmgRegion) cfName() string { return r.Name }

func derivedGUID(seed string) [16]byte {
	sum := sha256.Sum256([]byte(seed))
	var g [16]byte
	copy(g[:], sum[:16])
	g[6] = (g[6] & 0x0F) | 0x40
	g[8] = (g[8] & 0x3F) | 0x80
	return g
}

func gptEntryArray(hfsSectors uint64, volumeName, seed string) []byte {
	tbl := make([]byte, gptEntryCount*gptEntrySize)
	e := tbl[:gptEntrySize]
	copy(e[0:16], appleHFSPartitionGUID[:])
	partGUID := derivedGUID("tash-zaap-gpt-part:" + seed)
	copy(e[16:32], partGUID[:])
	binary.LittleEndian.PutUint64(e[32:40], gptFirstUsableLBA)
	binary.LittleEndian.PutUint64(e[40:48], uint64(gptFirstUsableLBA)+hfsSectors-1)
	name := volumeName
	out := make([]byte, 72)
	i := 0
	for _, r := range utf16.Encode([]rune(name)) {
		if i+2 > len(out) {
			break
		}
		binary.LittleEndian.PutUint16(out[i:], r)
		i += 2
	}
	copy(e[56:], out)
	return tbl
}

// parseGPTDisk validates the protective MBR, primary/backup GPT headers and
// tables, locates the Apple_HFS partition and independently parses its HFS+
// filesystem. It is used by Verify so pure images are checked the way macOS
// diskimages reads them.
func parseGPTDisk(disk []byte) (*hfsFS, error) {
	if len(disk) < 2*gptSectorSize || len(disk)%gptSectorSize != 0 {
		return nil, errors.New("disk image is not 512-byte sector aligned")
	}
	total := uint64(len(disk) / gptSectorSize)
	if total < 2*gptFirstUsableLBA {
		return nil, errors.New("disk image is too small for GPT")
	}
	// Protective MBR.
	if disk[510] != 0x55 || disk[511] != 0xAA {
		return nil, errors.New("protective MBR is missing its 0x55AA signature")
	}
	pe := disk[446:462]
	if pe[4] != 0xEE {
		return nil, errors.New("protective MBR has no 0xEE partition")
	}
	if start := binary.LittleEndian.Uint32(pe[8:12]); start != 1 {
		return nil, fmt.Errorf("protective MBR starts at LBA %d, want 1", start)
	}
	// Primary header.
	primary := disk[gptSectorSize : 2*gptSectorSize]
	if string(primary[0:8]) != "EFI PART" {
		return nil, errors.New("primary GPT header is missing EFI PART signature")
	}
	if rev := binary.LittleEndian.Uint32(primary[8:12]); rev != 0x00010000 {
		return nil, fmt.Errorf("unsupported GPT revision 0x%08x", rev)
	}
	hsize := binary.LittleEndian.Uint32(primary[12:16])
	if hsize < 92 || hsize > gptSectorSize {
		return nil, fmt.Errorf("invalid GPT header size %d", hsize)
	}
	wantCRC := binary.LittleEndian.Uint32(primary[16:20])
	hdrForCRC := append([]byte(nil), primary[:hsize]...)
	binary.LittleEndian.PutUint32(hdrForCRC[16:20], 0)
	if got := crc32.ChecksumIEEE(hdrForCRC); got != wantCRC {
		return nil, fmt.Errorf("primary GPT header CRC32 0x%08x, want 0x%08x", got, wantCRC)
	}
	if lba := binary.LittleEndian.Uint64(primary[24:32]); lba != 1 {
		return nil, fmt.Errorf("primary GPT header myLBA %d, want 1", lba)
	}
	if lba := binary.LittleEndian.Uint64(primary[32:40]); lba != total-1 {
		return nil, fmt.Errorf("primary GPT header alternateLBA %d, want %d", lba, total-1)
	}
	if lba := binary.LittleEndian.Uint64(primary[40:48]); lba != gptFirstUsableLBA {
		return nil, fmt.Errorf("primary GPT first usable LBA %d, want %d", lba, gptFirstUsableLBA)
	}
	if lba := binary.LittleEndian.Uint64(primary[48:56]); lba != total-gptTailSectors {
		return nil, fmt.Errorf("primary GPT last usable LBA %d, want %d", lba, total-gptTailSectors)
	}
	var diskGUID [16]byte
	copy(diskGUID[:], primary[56:72])
	tableLBA := binary.LittleEndian.Uint64(primary[72:80])
	if tableLBA != gptEntryArrayLBA {
		return nil, fmt.Errorf("primary GPT table LBA %d, want %d", tableLBA, gptEntryArrayLBA)
	}
	if n := binary.LittleEndian.Uint32(primary[80:84]); n != gptEntryCount {
		return nil, fmt.Errorf("primary GPT entry count %d, want %d", n, gptEntryCount)
	}
	if sz := binary.LittleEndian.Uint32(primary[84:88]); sz != gptEntrySize {
		return nil, fmt.Errorf("primary GPT entry size %d, want %d", sz, gptEntrySize)
	}
	tableStart := tableLBA * gptSectorSize
	tableEnd := tableStart + gptEntryArraySectors*gptSectorSize
	if tableEnd > uint64(len(disk)) {
		return nil, errors.New("primary GPT table lies outside disk")
	}
	entries := disk[tableStart:tableEnd]
	if got := crc32.ChecksumIEEE(entries); got != binary.LittleEndian.Uint32(primary[88:92]) {
		return nil, fmt.Errorf("primary GPT table CRC32 0x%08x, want 0x%08x", got, binary.LittleEndian.Uint32(primary[88:92]))
	}
	// Backup header.
	backupLBA := total - 1
	backup := disk[backupLBA*gptSectorSize : (backupLBA+1)*gptSectorSize]
	if string(backup[0:8]) != "EFI PART" {
		return nil, errors.New("backup GPT header is missing EFI PART signature")
	}
	bHsize := binary.LittleEndian.Uint32(backup[12:16])
	if bHsize < 92 || bHsize > gptSectorSize {
		return nil, fmt.Errorf("invalid backup GPT header size %d", bHsize)
	}
	bCRC := binary.LittleEndian.Uint32(backup[16:20])
	bCopy := append([]byte(nil), backup[:bHsize]...)
	binary.LittleEndian.PutUint32(bCopy[16:20], 0)
	if got := crc32.ChecksumIEEE(bCopy); got != bCRC {
		return nil, fmt.Errorf("backup GPT header CRC32 0x%08x, want 0x%08x", got, bCRC)
	}
	if lba := binary.LittleEndian.Uint64(backup[24:32]); lba != backupLBA {
		return nil, fmt.Errorf("backup GPT header myLBA %d, want %d", lba, backupLBA)
	}
	if lba := binary.LittleEndian.Uint64(backup[32:40]); lba != 1 {
		return nil, fmt.Errorf("backup GPT header alternateLBA %d, want 1", lba)
	}
	if !bytesEqual(backup[56:72], diskGUID[:]) {
		return nil, errors.New("backup GPT header disk GUID differs from primary")
	}
	bTableLBA := binary.LittleEndian.Uint64(backup[72:80])
	if bTableLBA != total-gptEntryArraySectors-1 {
		return nil, fmt.Errorf("backup GPT table LBA %d, want %d", bTableLBA, total-gptEntryArraySectors-1)
	}
	bTableStart := bTableLBA * gptSectorSize
	if bTableStart+uint64(len(entries)) > uint64(len(disk)) {
		return nil, errors.New("backup GPT table lies outside disk")
	}
	bEntries := disk[bTableStart : bTableStart+uint64(len(entries))]
	if got := crc32.ChecksumIEEE(bEntries); got != binary.LittleEndian.Uint32(backup[88:92]) {
		return nil, fmt.Errorf("backup GPT table CRC32 0x%08x, want 0x%08x", got, binary.LittleEndian.Uint32(backup[88:92]))
	}
	if !bytesEqual(bEntries, entries) {
		return nil, errors.New("backup GPT table differs from primary")
	}

	// Find the Apple_HFS partition.
	var hfsStart, hfsEnd uint64
	found := 0
	for i := 0; i < gptEntryCount; i++ {
		e := entries[i*gptEntrySize : (i+1)*gptEntrySize]
		var typeGUID [16]byte
		copy(typeGUID[:], e[0:16])
		if typeGUID != appleHFSPartitionGUID {
			continue
		}
		found++
		first := binary.LittleEndian.Uint64(e[32:40])
		last := binary.LittleEndian.Uint64(e[40:48])
		if first < gptFirstUsableLBA || last >= total-gptTailSectors || last < first {
			return nil, fmt.Errorf("Apple_HFS GPT partition [%d,%d] is outside usable range", first, last)
		}
		hfsStart = first * gptSectorSize
		hfsEnd = (last + 1) * gptSectorSize
	}
	if found != 1 {
		return nil, fmt.Errorf("GPT has %d Apple_HFS partitions, want 1", found)
	}
	return parseHFSVolume(disk[hfsStart:hfsEnd])
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func gptHeader(selfLBA, altLBA, tableLBA, total uint64, entries []byte, diskGUID [16]byte) []byte {
	h := make([]byte, gptSectorSize)
	copy(h[0:8], "EFI PART")
	binary.LittleEndian.PutUint32(h[8:12], 0x00010000)
	binary.LittleEndian.PutUint32(h[12:16], 92)
	binary.LittleEndian.PutUint64(h[24:32], selfLBA)
	binary.LittleEndian.PutUint64(h[32:40], altLBA)
	binary.LittleEndian.PutUint64(h[40:48], gptFirstUsableLBA)
	binary.LittleEndian.PutUint64(h[48:56], total-uint64(gptTailSectors))
	copy(h[56:72], diskGUID[:])
	binary.LittleEndian.PutUint64(h[72:80], tableLBA)
	binary.LittleEndian.PutUint32(h[80:84], gptEntryCount)
	binary.LittleEndian.PutUint32(h[84:88], gptEntrySize)
	binary.LittleEndian.PutUint32(h[88:92], crc32.ChecksumIEEE(entries))
	binary.LittleEndian.PutUint32(h[16:20], crc32.ChecksumIEEE(h[:92]))
	return h
}
