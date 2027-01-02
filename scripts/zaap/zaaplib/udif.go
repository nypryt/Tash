package zaap

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sort"
	"strings"
)

const (
	// FormatPure identifies the deterministic pure-Go UDIF + GPT + HFS+ DMG.
	FormatPure = "udif-uncompressed-hfsplus"
	// FormatNative identifies a compressed UDZO DMG produced by hdiutil.
	FormatNative = "udif-hfsplus"

	udifSectorSize = 512

	udifBlockZero       = 0x00000000
	udifBlockRaw        = 0x00000001
	udifBlockIgnore     = 0x00000002
	udifBlockComment    = 0x7ffffffe
	udifBlockTerminator = 0xffffffff
	udifBlockZlib       = 0x80000005

	udifChecksumCRC32 = 0x00000002
	udifChecksumSize  = 0x20
	udifSignatureKoly = 0x6b6f6c79 // "koly"
	udifSignatureMish = 0x6d697368 // "mish"
)

// Checksum mirrors the 136-byte UDIF checksum structure.
type Checksum struct {
	Type uint32
	Size uint32
	Data [128]byte
}

// IsCRC32 reports whether the checksum carries a CRC32 value.
func (c Checksum) IsCRC32() bool {
	return c.Type == udifChecksumCRC32 && c.Size != 0
}

// Value returns the big-endian 32-bit checksum word in Data[0:4].
func (c Checksum) Value() uint32 {
	return binary.BigEndian.Uint32(c.Data[0:4])
}

func makeCRC32Checksum(v uint32, present bool) Checksum {
	c := Checksum{}
	if present {
		c.Type = udifChecksumCRC32
		c.Size = udifChecksumSize
	}
	binary.BigEndian.PutUint32(c.Data[0:4], v)
	return c
}

// Koly is the 512-byte UDIF trailer ("koly").
type Koly struct {
	Version               uint32
	HeaderSize            uint32
	Flags                 uint32
	RunningDataForkOffset uint64
	DataForkOffset        uint64
	DataForkLength        uint64
	RsrcForkOffset        uint64
	RsrcForkLength        uint64
	SegmentNumber         uint32
	SegmentCount          uint32
	SegmentID             [16]byte
	DataChecksum          Checksum
	XMLOffset             uint64
	XMLLength             uint64
	MasterChecksum        Checksum
	ImageVariant          uint32
	SectorCount           uint64
}

// BLKXRun is one run in a blkx table.
type BLKXRun struct {
	Type          uint32
	Reserved      uint32
	SectorStart   uint64
	SectorCount   uint64
	CompressedOff uint64
	CompressedLen uint64
}

// BLKX is a decoded "mish" blkx table.
type BLKX struct {
	Version          uint32
	FirstSector      uint64
	SectorCount      uint64
	DataStart        uint64
	DecompressBuf    uint32
	BlocksDescriptor uint32
	Checksum         Checksum
	Runs             []BLKXRun
}

// Info is the verified description of a ZAAP DMG.
type Info struct {
	Version      string
	Arch         string
	Bundle       string
	BundleID     string
	BinaryName   string // executable name, e.g. "tash"
	BinaryPath   string // volume-relative path, e.g. Tash.app/Contents/MacOS/tash
	BinarySHA256 string
	BinarySize   int64
	Format       string
	VolumeName   string
	MinOS        string

	Binary     []byte // extracted Mach-O payload for pure/native images
	InfoPlist  []byte
	Manifest   []byte
	RawPayload []byte // raw disk payload (whole image after blkx expansion)

	Files    []string          // sorted volume paths (pure/native format)
	Links    map[string]string // symlinks (Applications -> /Applications)
	Modes    map[string]uint16 // HFS+ unix modes for files (pure format)
	VolumeID string            // volume identifier / HFS+ volume name

	BLKXCount   int
	Koly        Koly
	ResourceXML []byte
}

// CheckBinary verifies that expected is the binary embedded in the image.
func (i *Info) CheckBinary(expected []byte) error {
	sum := sha256.Sum256(expected)
	if got := hex.EncodeToString(sum[:]); i.BinarySHA256 != "" && got != i.BinarySHA256 {
		return fmt.Errorf("embedded binary sha256 %s, metadata says %s", got, i.BinarySHA256)
	}
	if i.BinarySize > 0 && int64(len(expected)) != i.BinarySize {
		return fmt.Errorf("embedded binary size %d, metadata says %d", len(expected), i.BinarySize)
	}
	if i.Binary != nil {
		if !bytes.Equal(i.Binary, expected) {
			return errors.New("extracted bundle binary does not match built binary")
		}
		return nil
	}
	if len(i.RawPayload) > 0 && !bytes.Contains(i.RawPayload, expected) {
		return errors.New("raw disk payload does not contain the built binary")
	}
	return nil
}

func encodeKoly(k Koly) []byte {
	b := make([]byte, 512)
	binary.BigEndian.PutUint32(b[0:4], udifSignatureKoly)
	binary.BigEndian.PutUint32(b[4:8], k.Version)
	binary.BigEndian.PutUint32(b[8:12], k.HeaderSize)
	binary.BigEndian.PutUint32(b[12:16], k.Flags)
	binary.BigEndian.PutUint64(b[16:24], k.RunningDataForkOffset)
	binary.BigEndian.PutUint64(b[24:32], k.DataForkOffset)
	binary.BigEndian.PutUint64(b[32:40], k.DataForkLength)
	binary.BigEndian.PutUint64(b[40:48], k.RsrcForkOffset)
	binary.BigEndian.PutUint64(b[48:56], k.RsrcForkLength)
	binary.BigEndian.PutUint32(b[56:60], k.SegmentNumber)
	binary.BigEndian.PutUint32(b[60:64], k.SegmentCount)
	copy(b[64:80], k.SegmentID[:])
	putChecksum(b[80:216], k.DataChecksum)
	binary.BigEndian.PutUint64(b[216:224], k.XMLOffset)
	binary.BigEndian.PutUint64(b[224:232], k.XMLLength)
	// reserved1 b[232:352] stays zero
	putChecksum(b[352:488], k.MasterChecksum)
	binary.BigEndian.PutUint32(b[488:492], k.ImageVariant)
	binary.BigEndian.PutUint64(b[492:500], k.SectorCount)
	return b
}

func parseKoly(b []byte) (Koly, error) {
	if len(b) != 512 {
		return Koly{}, errors.New("koly trailer must be 512 bytes")
	}
	if binary.BigEndian.Uint32(b[0:4]) != udifSignatureKoly {
		return Koly{}, errors.New("missing koly trailer signature")
	}
	k := Koly{
		Version:               binary.BigEndian.Uint32(b[4:8]),
		HeaderSize:            binary.BigEndian.Uint32(b[8:12]),
		Flags:                 binary.BigEndian.Uint32(b[12:16]),
		RunningDataForkOffset: binary.BigEndian.Uint64(b[16:24]),
		DataForkOffset:        binary.BigEndian.Uint64(b[24:32]),
		DataForkLength:        binary.BigEndian.Uint64(b[32:40]),
		RsrcForkOffset:        binary.BigEndian.Uint64(b[40:48]),
		RsrcForkLength:        binary.BigEndian.Uint64(b[48:56]),
		SegmentNumber:         binary.BigEndian.Uint32(b[56:60]),
		SegmentCount:          binary.BigEndian.Uint32(b[60:64]),
		DataChecksum:          readChecksum(b[80:216]),
		XMLOffset:             binary.BigEndian.Uint64(b[216:224]),
		XMLLength:             binary.BigEndian.Uint64(b[224:232]),
		MasterChecksum:        readChecksum(b[352:488]),
		ImageVariant:          binary.BigEndian.Uint32(b[488:492]),
		SectorCount:           binary.BigEndian.Uint64(b[492:500]),
	}
	copy(k.SegmentID[:], b[64:80])
	if k.Version != 4 {
		return Koly{}, fmt.Errorf("unsupported UDIF version %d", k.Version)
	}
	if k.HeaderSize != 512 {
		return Koly{}, fmt.Errorf("unexpected UDIF header size %d", k.HeaderSize)
	}
	if k.SegmentCount != 0 && k.SegmentCount != 1 {
		return Koly{}, fmt.Errorf("segmented UDIF images are not supported (segment count %d)", k.SegmentCount)
	}
	return k, nil
}

func putChecksum(dst []byte, c Checksum) {
	for i := range dst {
		dst[i] = 0
	}
	binary.BigEndian.PutUint32(dst[0:4], c.Type)
	binary.BigEndian.PutUint32(dst[4:8], c.Size)
	copy(dst[8:136], c.Data[:])
}

func readChecksum(b []byte) Checksum {
	var c Checksum
	c.Type = binary.BigEndian.Uint32(b[0:4])
	c.Size = binary.BigEndian.Uint32(b[4:8])
	copy(c.Data[:], b[8:136])
	return c
}

func encodeBLKX(t *BLKX) []byte {
	b := make([]byte, 204+len(t.Runs)*40)
	binary.BigEndian.PutUint32(b[0:4], udifSignatureMish)
	binary.BigEndian.PutUint32(b[4:8], 1)
	binary.BigEndian.PutUint64(b[8:16], t.FirstSector)
	binary.BigEndian.PutUint64(b[16:24], t.SectorCount)
	binary.BigEndian.PutUint64(b[24:32], t.DataStart)
	binary.BigEndian.PutUint32(b[32:36], t.DecompressBuf)
	binary.BigEndian.PutUint32(b[36:40], t.BlocksDescriptor)
	// reserved1..6 at b[40:64]
	putChecksum(b[64:200], t.Checksum)
	binary.BigEndian.PutUint32(b[200:204], uint32(len(t.Runs)))
	for i, r := range t.Runs {
		off := 204 + i*40
		binary.BigEndian.PutUint32(b[off:off+4], r.Type)
		binary.BigEndian.PutUint32(b[off+4:off+8], r.Reserved)
		binary.BigEndian.PutUint64(b[off+8:off+16], r.SectorStart)
		binary.BigEndian.PutUint64(b[off+16:off+24], r.SectorCount)
		binary.BigEndian.PutUint64(b[off+24:off+32], r.CompressedOff)
		binary.BigEndian.PutUint64(b[off+32:off+40], r.CompressedLen)
	}
	return b
}

func parseBLKX(b []byte) (*BLKX, error) {
	if len(b) < 204 {
		return nil, fmt.Errorf("blkx data is too short (%d bytes)", len(b))
	}
	if binary.BigEndian.Uint32(b[0:4]) != udifSignatureMish {
		return nil, errors.New("blkx data is missing mish signature")
	}
	n := binary.BigEndian.Uint32(b[200:204])
	if uint64(n) > uint64((len(b)-204)/40) || n == 0 {
		return nil, fmt.Errorf("invalid blkx run count %d", n)
	}
	t := &BLKX{
		Version:          binary.BigEndian.Uint32(b[4:8]),
		FirstSector:      binary.BigEndian.Uint64(b[8:16]),
		SectorCount:      binary.BigEndian.Uint64(b[16:24]),
		DataStart:        binary.BigEndian.Uint64(b[24:32]),
		DecompressBuf:    binary.BigEndian.Uint32(b[32:36]),
		BlocksDescriptor: binary.BigEndian.Uint32(b[36:40]),
		Checksum:         readChecksum(b[64:200]),
		Runs:             make([]BLKXRun, 0, n),
	}
	if t.Version != 1 {
		return nil, fmt.Errorf("unsupported blkx version %d", t.Version)
	}
	for i := uint32(0); i < n; i++ {
		off := 204 + int(i)*40
		t.Runs = append(t.Runs, BLKXRun{
			Type:          binary.BigEndian.Uint32(b[off : off+4]),
			Reserved:      binary.BigEndian.Uint32(b[off+4 : off+8]),
			SectorStart:   binary.BigEndian.Uint64(b[off+8 : off+16]),
			SectorCount:   binary.BigEndian.Uint64(b[off+16 : off+24]),
			CompressedOff: binary.BigEndian.Uint64(b[off+24 : off+32]),
			CompressedLen: binary.BigEndian.Uint64(b[off+32 : off+40]),
		})
	}
	return t, nil
}

func segmentID(meta Metadata) [16]byte {
	sum := sha256.Sum256([]byte("tash-zaap-segment-v1:" + meta.Version + ":" + meta.Arch))
	var id [16]byte
	copy(id[:], sum[:16])
	return id
}

// BuildUDIF builds the deterministic pure-Go DMG for opts: an uncompressed
// UDIF container over a GPT-partitioned disk containing an HFS+ volume. The
// HFS+ filesystem holds Tash.app, the Applications symlink and the docs.
// macOS diskimages requires the GPT framing and multiple blkx tables (one per
// partition-map region); a bare single-run image fails to mount ("no volume").
func BuildUDIF(opts Options) ([]byte, error) {
	o, err := opts.normalize()
	if err != nil {
		return nil, err
	}
	meta := metadataFor(o, FormatPure)
	tree, err := bundleTree(o, meta)
	if err != nil {
		return nil, err
	}
	hfsImg, err := BuildHFS(o.VolumeName, tree, o.Timestamp)
	if err != nil {
		return nil, fmt.Errorf("build HFS+ volume: %w", err)
	}
	disk, regions, err := buildGPTDisk(hfsImg, o.VolumeName, o.Version+":"+o.Arch)
	if err != nil {
		return nil, fmt.Errorf("build GPT disk: %w", err)
	}
	if len(disk)%udifSectorSize != 0 {
		return nil, errors.New("DMG disk image is not sector aligned")
	}
	totalSectors := uint64(len(disk) / udifSectorSize)

	var dataFork bytes.Buffer
	var blocks []plistBlock
	tableCRCs := make([]uint32, 0, len(regions))
	for i, region := range regions {
		start := region.FirstSector * udifSectorSize
		end := start + region.Sectors*udifSectorSize
		if end > uint64(len(disk)) || start > end {
			return nil, fmt.Errorf("GPT region %d lies outside disk", i)
		}
		segment := disk[start:end]
		crc := crc32.ChecksumIEEE(segment)
		tableCRCs = append(tableCRCs, crc)
		const chunkSectors = 2048 // 1 MiB, matching hdiutil's blkx runs
		var runs []BLKXRun
		for done := uint64(0); done < region.Sectors; {
			n := region.Sectors - done
			if n > chunkSectors {
				n = chunkSectors
			}
			chunk := segment[done*udifSectorSize : (done+n)*udifSectorSize]
			var zbuf bytes.Buffer
			zw, err := zlib.NewWriterLevel(&zbuf, zlib.DefaultCompression)
			if err != nil {
				return nil, err
			}
			if _, err := zw.Write(chunk); err != nil {
				return nil, err
			}
			if err := zw.Close(); err != nil {
				return nil, err
			}
			compressedOff := uint64(dataFork.Len())
			dataFork.Write(zbuf.Bytes())
			runs = append(runs, BLKXRun{
				Type:          udifBlockZlib,
				SectorStart:   done,
				SectorCount:   n,
				CompressedOff: compressedOff,
				CompressedLen: uint64(zbuf.Len()),
			})
			done += n
		}
		runs = append(runs, BLKXRun{
			Type:          udifBlockTerminator,
			SectorStart:   region.Sectors,
			SectorCount:   0,
			CompressedOff: uint64(dataFork.Len()),
			CompressedLen: 0,
		})
		table := &BLKX{
			Version:          1,
			FirstSector:      region.FirstSector,
			SectorCount:      region.Sectors,
			DataStart:        0,
			DecompressBuf:    0x808,
			BlocksDescriptor: uint32(i),
			Checksum:         makeCRC32Checksum(crc, true),
			Runs:             runs,
		}
		blocks = append(blocks, plistBlock{
			Attributes: "0x0050",
			CFName:     region.Name,
			Data:       encodeBLKX(table),
			ID:         region.ID,
			Name:       region.Name,
		})
	}
	plist := resourcePlist(meta, blocks)
	dataCRC := crc32.ChecksumIEEE(dataFork.Bytes())
	var masterBuf []byte
	for _, c := range tableCRCs {
		masterBuf = append(masterBuf, be32(c)...)
	}
	masterCRC := crc32.ChecksumIEEE(masterBuf)
	koly := Koly{
		Version:               4,
		HeaderSize:            512,
		Flags:                 1,
		RunningDataForkOffset: 0,
		DataForkOffset:        0,
		DataForkLength:        uint64(dataFork.Len()),
		SegmentNumber:         1,
		SegmentCount:          1,
		SegmentID:             segmentID(meta),
		DataChecksum:          makeCRC32Checksum(dataCRC, true),
		XMLOffset:             uint64(dataFork.Len()),
		XMLLength:             uint64(len(plist)),
		MasterChecksum:        makeCRC32Checksum(masterCRC, true),
		ImageVariant:          1, // whole device with partition map
		SectorCount:           totalSectors,
	}
	out := make([]byte, 0, dataFork.Len()+len(plist)+512)
	out = append(out, dataFork.Bytes()...)
	out = append(out, plist...)
	out = append(out, encodeKoly(koly)...)
	return out, nil
}

func be32(v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return b[:]
}

// Verify parses and validates a ZAAP-generated DMG (pure Go or native hdiutil)
// without mounting it.
func Verify(data []byte) (*Info, error) {
	if len(data) < 512 {
		return nil, errors.New("file is too small to be a DMG")
	}
	kolyStart := len(data) - 512
	koly, err := parseKoly(data[kolyStart:])
	if err != nil {
		return nil, err
	}
	if koly.DataForkOffset > uint64(len(data)) || koly.DataForkLength > uint64(len(data))-koly.DataForkOffset {
		return nil, errors.New("UDIF data fork lies outside the file")
	}
	if koly.XMLOffset > uint64(kolyStart) || koly.XMLLength == 0 || koly.XMLLength > uint64(kolyStart)-koly.XMLOffset {
		return nil, errors.New("UDIF XML plist lies outside the file")
	}
	xmlData := data[koly.XMLOffset : koly.XMLOffset+koly.XMLLength]
	root, err := parsePlist(xmlData)
	if err != nil {
		return nil, fmt.Errorf("UDIF resource plist: %w", err)
	}
	metaMap, ok := plistMap(root["tash-zaap"])
	if !ok {
		return nil, errors.New("UDIF resource plist has no tash-zaap metadata")
	}
	meta, err := metadataFromPlistMap(metaMap)
	if err != nil {
		return nil, fmt.Errorf("UDIF metadata: %w", err)
	}
	switch meta.Format {
	case FormatPure, FormatNative:
	default:
		return nil, fmt.Errorf("unsupported ZAAP format %q", meta.Format)
	}
	rf, ok := plistMap(root["resource-fork"])
	if !ok {
		return nil, errors.New("UDIF resource plist has no resource-fork dict")
	}
	blkxArr, ok := rf["blkx"].([]any)
	if !ok || len(blkxArr) == 0 {
		return nil, errors.New("UDIF resource plist has no blkx resources")
	}
	var tables []*BLKX
	for i, entry := range blkxArr {
		m, ok := plistMap(entry)
		if !ok {
			return nil, fmt.Errorf("blkx[%d] is not a dict", i)
		}
		raw, ok := m["Data"].([]byte)
		if !ok || len(raw) == 0 {
			return nil, fmt.Errorf("blkx[%d] has no Data", i)
		}
		t, err := parseBLKX(raw)
		if err != nil {
			return nil, fmt.Errorf("blkx[%d]: %w", i, err)
		}
		tables = append(tables, t)
	}

	dataFork := data[koly.DataForkOffset : koly.DataForkOffset+koly.DataForkLength]
	if koly.DataChecksum.IsCRC32() {
		got := crc32.ChecksumIEEE(dataFork)
		if got != koly.DataChecksum.Value() {
			return nil, fmt.Errorf("UDIF data fork CRC32 0x%08x, trailer says 0x%08x", got, koly.DataChecksum.Value())
		}
	}
	if koly.MasterChecksum.IsCRC32() {
		var buf []byte
		for _, t := range tables {
			if t.Checksum.IsCRC32() {
				buf = append(buf, be32(t.Checksum.Value())...)
			}
		}
		got := crc32.ChecksumIEEE(buf)
		if got != koly.MasterChecksum.Value() {
			return nil, fmt.Errorf("UDIF master CRC32 0x%08x, trailer says 0x%08x", got, koly.MasterChecksum.Value())
		}
	}

	payload, err := expandPayload(dataFork, koly, tables)
	if err != nil {
		return nil, err
	}
	info := &Info{
		Version:      meta.Version,
		Arch:         meta.Arch,
		Bundle:       meta.Bundle,
		BundleID:     meta.BundleID,
		BinaryName:   meta.Binary,
		BinaryPath:   meta.BinaryPath,
		BinarySHA256: meta.BinarySHA256,
		BinarySize:   meta.BinarySize,
		Format:       meta.Format,
		VolumeName:   meta.VolumeName,
		MinOS:        meta.MinOS,
		RawPayload:   payload,
		BLKXCount:    len(tables),
		Koly:         koly,
		ResourceXML:  append([]byte(nil), xmlData...),
	}
	if meta.Format == FormatPure {
		if koly.ImageVariant != 1 {
			return nil, fmt.Errorf("pure ZAAP DMG image variant %d, want 1 (partitioned device)", koly.ImageVariant)
		}
		if err := verifyPureTables(payload, tables); err != nil {
			return nil, err
		}
		fs, err := parseGPTDisk(payload)
		if err != nil {
			return nil, fmt.Errorf("DMG GPT/HFS+ payload: %w", err)
		}
		if err := populateFromHFS(info, meta, fs); err != nil {
			return nil, err
		}
		return info, nil
	}

	if isoDetected(payload) {
		if err := populateFromISO(info, meta, payload); err != nil {
			return nil, err
		}
	} else {
		// Native hdiutil/HFS+ image: we cannot easily parse HFS+, but the
		// binary must be present verbatim in the uncompressed disk image and
		// its architecture marker/checksum are recorded in the metadata.
		prefix, err := machoPrefix(meta.Arch)
		if err != nil {
			return nil, err
		}
		if !bytes.Contains(payload, prefix) {
			return nil, fmt.Errorf("native DMG payload does not contain a %s Mach-O binary", meta.Arch)
		}
		if len(meta.BinarySHA256) != 64 {
			return nil, errors.New("native DMG metadata has invalid binary sha256")
		}
		if _, err := hex.DecodeString(meta.BinarySHA256); err != nil {
			return nil, errors.New("native DMG metadata has invalid binary sha256")
		}
	}
	return info, nil
}

// verifyPureTables checks that the blkx tables cover the whole disk exactly
// once, in order, and that every per-table CRC32 matches its expanded sectors.
func verifyPureTables(payload []byte, tables []*BLKX) error {
	if len(tables) < 2 {
		return fmt.Errorf("pure ZAAP DMG must contain GPT blkx tables (got %d)", len(tables))
	}
	totalSectors := uint64(len(payload) / udifSectorSize)
	cursor := uint64(0)
	for i, t := range tables {
		if t.FirstSector != cursor {
			return fmt.Errorf("blkx[%d] starts at sector %d, want %d", i, t.FirstSector, cursor)
		}
		if t.SectorCount == 0 || t.FirstSector+t.SectorCount > totalSectors {
			return fmt.Errorf("blkx[%d] sector range [%d,+%d) lies outside disk (%d)", i, t.FirstSector, t.SectorCount, totalSectors)
		}
		if !t.Checksum.IsCRC32() {
			return fmt.Errorf("blkx[%d] has no CRC32 checksum", i)
		}
		start := t.FirstSector * udifSectorSize
		end := (t.FirstSector + t.SectorCount) * udifSectorSize
		if got := crc32.ChecksumIEEE(payload[start:end]); got != t.Checksum.Value() {
			return fmt.Errorf("blkx[%d] CRC32 0x%08x does not match payload 0x%08x", i, t.Checksum.Value(), got)
		}
		cursor += t.SectorCount
	}
	if cursor != totalSectors {
		return fmt.Errorf("blkx tables cover %d sectors, disk has %d", cursor, totalSectors)
	}
	return nil
}

func expandPayload(dataFork []byte, koly Koly, tables []*BLKX) ([]byte, error) {
	totalSectors := koly.SectorCount
	if totalSectors == 0 {
		for _, t := range tables {
			if end := t.FirstSector + t.SectorCount; end > totalSectors {
				totalSectors = end
			}
		}
	}
	if totalSectors == 0 || totalSectors > (1<<31)/udifSectorSize {
		return nil, fmt.Errorf("unsupported UDIF sector count %d", totalSectors)
	}
	raw := make([]byte, int(totalSectors)*udifSectorSize)
	for _, t := range tables {
		for ri, run := range t.Runs {
			switch run.Type {
			case udifBlockTerminator:
				continue
			case udifBlockComment:
				continue
			}
			if run.SectorCount == 0 {
				continue
			}
			startSector := t.FirstSector + run.SectorStart
			if startSector+run.SectorCount > uint64(len(raw)/udifSectorSize) {
				return nil, fmt.Errorf("blkx run %d extends past image end", ri)
			}
			start := int(startSector) * udifSectorSize
			expected := int(run.SectorCount) * udifSectorSize
			dst := raw[start : start+expected]
			switch run.Type {
			case udifBlockZero, udifBlockIgnore:
				// already zero
			case udifBlockRaw:
				off := t.DataStart + run.CompressedOff
				if off > uint64(len(dataFork)) || run.CompressedLen > uint64(len(dataFork))-off {
					return nil, fmt.Errorf("blkx raw run %d lies outside data fork", ri)
				}
				chunk := dataFork[off : off+run.CompressedLen]
				if len(chunk) != expected {
					return nil, fmt.Errorf("blkx raw run %d is %d bytes, want %d", ri, len(chunk), expected)
				}
				copy(dst, chunk)
			case udifBlockZlib:
				off := t.DataStart + run.CompressedOff
				if off > uint64(len(dataFork)) || run.CompressedLen > uint64(len(dataFork))-off {
					return nil, fmt.Errorf("blkx zlib run %d lies outside data fork", ri)
				}
				chunk := dataFork[off : off+run.CompressedLen]
				zr, err := zlib.NewReader(bytes.NewReader(chunk))
				if err != nil {
					return nil, fmt.Errorf("blkx zlib run %d: %w", ri, err)
				}
				out, err := io.ReadAll(io.LimitReader(zr, int64(expected)+1))
				closeErr := zr.Close()
				if err != nil {
					return nil, fmt.Errorf("blkx zlib run %d: %w", ri, err)
				}
				if closeErr != nil {
					return nil, fmt.Errorf("blkx zlib run %d: %w", ri, closeErr)
				}
				if len(out) != expected {
					return nil, fmt.Errorf("blkx zlib run %d expands to %d bytes, want %d", ri, len(out), expected)
				}
				copy(dst, out)
			default:
				return nil, fmt.Errorf("unsupported blkx run type 0x%08x", run.Type)
			}
		}
	}
	return raw, nil
}

func isoDetected(payload []byte) bool {
	if len(payload) < 18*isoSectorSize {
		return false
	}
	for sector := 16; sector < 32 && (sector+1)*isoSectorSize <= len(payload); sector++ {
		d := payload[sector*isoSectorSize : (sector+1)*isoSectorSize]
		if string(d[1:6]) == "CD001" {
			return true
		}
	}
	return false
}

func populateFromISO(info *Info, meta Metadata, payload []byte) error {
	fs, err := parseISO(payload)
	if err != nil {
		return fmt.Errorf("DMG ISO payload: %w", err)
	}
	return populateFromFileMap(info, meta, fs.Files, fs.Links, fs.VolumeID, "ISO")
}

func populateFromHFS(info *Info, meta Metadata, fs *hfsFS) error {
	if err := populateFromFileMap(info, meta, fs.Files, fs.Links, fs.VolumeName, "HFS+"); err != nil {
		return err
	}
	if meta.VolumeName != "" && fs.VolumeName != meta.VolumeName {
		return fmt.Errorf("HFS+ volume name %q does not match metadata %q", fs.VolumeName, meta.VolumeName)
	}
	info.Modes = map[string]uint16{}
	for k, v := range fs.Modes {
		info.Modes[k] = v
	}
	return nil
}

func populateFromFileMap(info *Info, meta Metadata, fileMap map[string][]byte, links map[string]string, volumeID, kind string) error {
	info.VolumeID = volumeID
	info.Links = map[string]string{}
	for k, v := range links {
		info.Links[k] = v
	}
	files := make([]string, 0, len(fileMap))
	for name := range fileMap {
		files = append(files, name)
	}
	sort.Strings(files)
	info.Files = files

	binPath, err := ValidateRelPath(meta.BinaryPath)
	if err != nil {
		return fmt.Errorf("metadata binary path: %w", err)
	}
	if binPath != meta.Bundle+"/Contents/MacOS/"+meta.Binary {
		return fmt.Errorf("metadata binary path %q does not match bundle %q binary %q", binPath, meta.Bundle, meta.Binary)
	}
	binData, ok := fileMap[binPath]
	if !ok {
		return fmt.Errorf("DMG %s payload is missing %s", kind, binPath)
	}
	sum := sha256.Sum256(binData)
	if got := hex.EncodeToString(sum[:]); got != meta.BinarySHA256 {
		return fmt.Errorf("%s sha256 %s does not match metadata %s", binPath, got, meta.BinarySHA256)
	}
	if meta.BinarySize > 0 && int64(len(binData)) != meta.BinarySize {
		return fmt.Errorf("%s size %d does not match metadata %d", binPath, len(binData), meta.BinarySize)
	}
	if err := checkMachO(binData, meta.Arch); err != nil {
		return fmt.Errorf("%s: %w", binPath, err)
	}

	infoPlistPath := meta.Bundle + "/Contents/Info.plist"
	infoPlist, ok := fileMap[infoPlistPath]
	if !ok {
		return fmt.Errorf("DMG %s payload is missing %s", kind, infoPlistPath)
	}
	appPlist, err := parsePlist(infoPlist)
	if err != nil {
		return fmt.Errorf("%s: %w", infoPlistPath, err)
	}
	checks := []struct {
		key, want string
	}{
		{"CFBundleExecutable", meta.Binary},
		{"CFBundleIdentifier", meta.BundleID},
		{"CFBundleShortVersionString", meta.Version},
		{"TASHArchitecture", meta.Arch},
		{"TASHBinaryPath", "Contents/MacOS/" + meta.Binary},
	}
	for _, c := range checks {
		if got := plistStringField(appPlist, c.key); got != c.want {
			return fmt.Errorf("%s %s = %q, want %q", infoPlistPath, c.key, got, c.want)
		}
	}

	manifestPath := meta.Bundle + "/Contents/Resources/zaap.json"
	if manifest, ok := fileMap[manifestPath]; ok {
		var m Metadata
		if err := json.Unmarshal(manifest, &m); err != nil {
			return fmt.Errorf("%s: %w", manifestPath, err)
		}
		if m.Version != meta.Version || m.Arch != meta.Arch || m.Binary != meta.Binary || m.BinaryPath != meta.BinaryPath || m.BinarySHA256 != meta.BinarySHA256 {
			return fmt.Errorf("%s does not match resource metadata", manifestPath)
		}
		if m.Bundle != meta.Bundle || m.BundleID != meta.BundleID {
			return fmt.Errorf("%s bundle identity does not match resource metadata", manifestPath)
		}
		info.Manifest = append([]byte(nil), manifest...)
	} else if meta.Format == FormatPure {
		return fmt.Errorf("DMG %s payload is missing %s", kind, manifestPath)
	}

	if meta.Format == FormatPure {
		if info.Links["Applications"] != "/Applications" {
			return fmt.Errorf("Applications symlink target = %q, want /Applications", info.Links["Applications"])
		}
	}
	info.InfoPlist = append([]byte(nil), infoPlist...)
	info.Binary = append([]byte(nil), binData...)
	return nil
}

func machoPrefix(arch string) ([]byte, error) {
	normalized, err := NormalizeArch(arch)
	if err != nil {
		return nil, err
	}
	cpu := uint32(0x01000007) // CPU_TYPE_X86_64
	if normalized == "arm64" {
		cpu = 0x0100000c // CPU_TYPE_ARM64
	}
	prefix := make([]byte, 8)
	copy(prefix[0:4], []byte{0xcf, 0xfa, 0xed, 0xfe})
	binary.LittleEndian.PutUint32(prefix[4:8], cpu)
	return prefix, nil
}

func checkMachO(data []byte, arch string) error {
	normalized, err := NormalizeArch(arch)
	if err != nil {
		return err
	}
	wantCPU := uint32(0x01000007)
	if normalized == "arm64" {
		wantCPU = 0x0100000c
	}
	if len(data) < 8 {
		return errors.New("binary is too small to be a Mach-O executable")
	}
	var cpu uint32
	switch {
	case bytes.Equal(data[0:4], []byte{0xcf, 0xfa, 0xed, 0xfe}):
		cpu = binary.LittleEndian.Uint32(data[4:8])
	case bytes.Equal(data[0:4], []byte{0xfe, 0xed, 0xfa, 0xcf}):
		cpu = binary.BigEndian.Uint32(data[4:8])
	default:
		return errors.New("not a 64-bit Mach-O executable (missing Mach-O magic)")
	}
	if cpu != wantCPU {
		return fmt.Errorf("Mach-O cputype 0x%x does not match %s (want 0x%x)", cpu, normalized, wantCPU)
	}
	return nil
}

// VerifyFile reads path and calls Verify.
func VerifyFile(path string) (*Info, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Verify(data)
}

// CheckFormatSummary returns a short human-readable description.
func (i *Info) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "format=%s version=%s arch=%s bundle=%s binary=%s", i.Format, i.Version, i.Arch, i.Bundle, i.BinaryPath)
	return b.String()
}
