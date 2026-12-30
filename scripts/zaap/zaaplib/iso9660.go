package zaap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	isoSectorSize = 2048
	isoPVDOffset  = 16 * isoSectorSize
)

// Unix mode bits stored in Rock Ridge PX records.
const (
	unixModeDir     uint32 = 0o040755
	unixModeFile    uint32 = 0o100644
	unixModeExec    uint32 = 0o100755
	unixModeSymlink uint32 = 0o120777
)

type isoNode struct {
	name     string
	isoID    string
	isDir    bool
	mode     uint32
	data     []byte
	link     string
	inode    uint32
	extent   uint32
	length   uint32
	dataSize uint32
	parent   *isoNode
	children []*isoNode
}

func newISODir(name string) *isoNode {
	return &isoNode{name: name, isDir: true, mode: unixModeDir}
}

func newISOFile(name string, data []byte, mode uint32) *isoNode {
	return &isoNode{name: name, mode: mode, data: data}
}

func newISOSymlink(name, target string) *isoNode {
	return &isoNode{name: name, mode: unixModeSymlink, link: target}
}

func (n *isoNode) add(children ...*isoNode) {
	for _, c := range children {
		c.parent = n
		n.children = append(n.children, c)
	}
}

func isoTree(o Options, meta Metadata) (*isoNode, error) {
	infoPlist, err := InfoPlist(o)
	if err != nil {
		return nil, err
	}
	manifest, err := manifestJSON(meta)
	if err != nil {
		return nil, err
	}
	root := newISODir("")
	app := newISODir(o.BundleName)
	contents := newISODir("Contents")
	macos := newISODir("MacOS")
	resources := newISODir("Resources")
	macos.add(newISOFile(o.BinaryName, o.Binary, unixModeExec))
	resources.add(newISOFile("zaap.json", manifest, unixModeFile))
	contents.add(
		newISOFile("Info.plist", infoPlist, unixModeFile),
		newISOFile("PkgInfo", []byte("APPL????"), unixModeFile),
		macos,
		resources,
	)
	app.add(contents)
	root.add(app, newISOSymlink("Applications", "/Applications"))
	docNames := make([]string, 0, len(o.Docs))
	for name := range o.Docs {
		docNames = append(docNames, name)
	}
	sort.Strings(docNames)
	for _, name := range docNames {
		root.add(newISOFile(name, o.Docs[name], unixModeFile))
	}
	return root, nil
}

func isoSanitize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func uniqueISOName(name string, isDir bool, used map[string]bool) string {
	rawBase, rawExt := name, ""
	if !isDir {
		if idx := strings.LastIndex(name, "."); idx > 0 {
			rawBase, rawExt = name[:idx], name[idx+1:]
		}
	}
	base := isoSanitize(rawBase)
	ext := isoSanitize(rawExt)
	if base == "" {
		if isDir {
			base = "DIR"
		} else {
			base = "FILE"
		}
	}
	if len(ext) > 3 {
		ext = ext[:3]
	}
	for n := 0; ; n++ {
		b := base
		if n == 0 {
			if len(b) > 8 {
				b = b[:8]
			}
		} else {
			suffix := "~" + strconv.Itoa(n)
			keep := 8 - len(suffix)
			if keep < 1 {
				keep = 1
			}
			if len(b) > keep {
				b = b[:keep]
			}
			b += suffix
		}
		candidate := b
		if !isDir {
			if ext != "" {
				candidate += "." + ext
			}
			candidate += ";1"
		}
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

func assignISONames(dir *isoNode) {
	sort.SliceStable(dir.children, func(i, j int) bool {
		return dir.children[i].name < dir.children[j].name
	})
	used := map[string]bool{}
	for _, c := range dir.children {
		c.isoID = uniqueISOName(c.name, c.isDir, used)
	}
	for _, c := range dir.children {
		if c.isDir {
			assignISONames(c)
		}
	}
}

func sortChildrenByISO(dir *isoNode) {
	sort.SliceStable(dir.children, func(i, j int) bool {
		return dir.children[i].isoID < dir.children[j].isoID
	})
	for _, c := range dir.children {
		if c.isDir {
			sortChildrenByISO(c)
		}
	}
}

func assignInodes(root *isoNode) {
	var next uint32 = 1
	var walk func(n *isoNode)
	walk = func(n *isoNode) {
		n.inode = next
		next++
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(root)
}

func bfsDirs(root *isoNode) []*isoNode {
	var out []*isoNode
	queue := []*isoNode{root}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		out = append(out, d)
		for _, c := range d.children {
			if c.isDir {
				queue = append(queue, c)
			}
		}
	}
	return out
}

func putBoth16(b []byte, v uint16) {
	binary.LittleEndian.PutUint16(b[0:2], v)
	binary.BigEndian.PutUint16(b[2:4], v)
}

func putBoth32(b []byte, v uint32) {
	binary.LittleEndian.PutUint32(b[0:4], v)
	binary.BigEndian.PutUint32(b[4:8], v)
}

func isoDate7(t time.Time) [7]byte {
	t = t.UTC()
	year := t.Year() - 1900
	if year < 0 {
		year = 0
	}
	if year > 255 {
		year = 255
	}
	return [7]byte{
		byte(year), byte(t.Month()), byte(t.Day()),
		byte(t.Hour()), byte(t.Minute()), byte(t.Second()), 0,
	}
}

func isoDate17(t time.Time) []byte {
	s := t.UTC().Format("20060102150405") + "00"
	b := make([]byte, 17)
	copy(b, s)
	b[16] = 0
	return b
}

func suspSP() []byte {
	return []byte{'S', 'P', 7, 1, 0xBE, 0xEF, 0}
}

func suspRR(flags byte) []byte {
	return []byte{'R', 'R', 5, 1, flags}
}

func suspNM(name string) []byte {
	b := make([]byte, 0, 5+len(name))
	b = append(b, 'N', 'M', 1, 1, 0)
	b[2] = byte(5 + len(name))
	b = append(b, name...)
	return b
}

func suspPX(mode, nlink, inode uint32) []byte {
	b := make([]byte, 44)
	copy(b, []byte{'P', 'X', 44, 1})
	putBoth32(b[4:12], mode)
	putBoth32(b[12:20], nlink)
	putBoth32(b[20:28], 0) // uid
	putBoth32(b[28:36], 0) // gid
	putBoth32(b[36:44], inode)
	return b
}

func suspTF(date [7]byte) []byte {
	b := make([]byte, 12)
	copy(b, []byte{'T', 'F', 12, 1, 0x02}) // modify time present, short form
	copy(b[5:12], date[:])
	return b
}

// suspSL encodes a single Rock Ridge SL entry. Each component record carries
// its own flags byte; the first component is the root marker (0x08, len 0)
// for absolute targets.
func suspSL(target string) []byte {
	comps := make([]byte, 0, 32)
	addComponent := func(flags byte, data string) {
		comps = append(comps, flags, byte(len(data)))
		comps = append(comps, data...)
	}
	rest := target
	if strings.HasPrefix(rest, "/") {
		addComponent(0x08, "")
		rest = strings.TrimPrefix(rest, "/")
	}
	for _, part := range strings.Split(rest, "/") {
		switch part {
		case "":
			continue
		case ".":
			addComponent(0x02, "")
		case "..":
			addComponent(0x04, "")
		default:
			addComponent(0x00, part)
		}
	}
	b := make([]byte, 0, 5+len(comps))
	b = append(b, 'S', 'L', 0, 1, 0)
	b[2] = byte(5 + len(comps))
	b = append(b, comps...)
	return b
}

type isoRecSpec struct {
	target    *isoNode
	id        []byte
	isDir     bool
	name      string
	link      string
	includeSP bool
}

func dirRecSpecs(dir, parent *isoNode, isRoot bool) []isoRecSpec {
	specs := []isoRecSpec{
		{target: dir, id: []byte{0}, isDir: true, includeSP: isRoot},
		{target: parent, id: []byte{1}, isDir: true},
	}
	for _, c := range dir.children {
		specs = append(specs, isoRecSpec{
			target: c,
			id:     []byte(c.isoID),
			isDir:  c.isDir,
			name:   c.name,
			link:   c.link,
		})
	}
	return specs
}

func buildISORecord(spec isoRecSpec, date [7]byte) ([]byte, error) {
	id := spec.id
	if len(id) == 0 || len(id) > 255 {
		return nil, fmt.Errorf("invalid ISO identifier length %d", len(id))
	}
	mode := spec.target.mode
	nlink := uint32(1)
	flags := byte(0)
	if spec.isDir {
		nlink = 2
		flags = 0x02
	}
	var susp []byte
	if spec.includeSP {
		susp = append(susp, suspSP()...)
	}
	rrFlags := byte(0x01 | 0x80) // PX + TF
	if spec.name != "" {
		rrFlags |= 0x08 // NM
	}
	if spec.link != "" {
		rrFlags |= 0x04 // SL
	}
	susp = append(susp, suspRR(rrFlags)...)
	if spec.name != "" {
		susp = append(susp, suspNM(spec.name)...)
	}
	susp = append(susp, suspPX(mode, nlink, spec.target.inode)...)
	susp = append(susp, suspTF(date)...)
	if spec.link != "" {
		susp = append(susp, suspSL(spec.link)...)
	}

	baseLen := 33 + len(id)
	if len(id)%2 == 0 {
		baseLen++
	}
	recLen := baseLen + len(susp)
	if recLen%2 == 1 {
		susp = append(susp, 0)
		recLen++
	}
	if recLen > 255 {
		return nil, fmt.Errorf("ISO directory record for %q is %d bytes (max 255)", spec.name, recLen)
	}
	rec := make([]byte, recLen)
	rec[0] = byte(recLen)
	rec[1] = 0
	extent := spec.target.extent
	length := spec.target.length
	if spec.target.link != "" {
		extent = 0
		length = 0
	}
	putBoth32(rec[2:10], extent)
	putBoth32(rec[10:18], length)
	copy(rec[18:25], date[:])
	rec[25] = flags
	rec[26] = 0
	rec[27] = 0
	putBoth16(rec[28:32], 1)
	rec[32] = byte(len(id))
	copy(rec[33:33+len(id)], id)
	off := baseLen
	copy(rec[off:], susp)
	return rec, nil
}

func dirSectorCount(records [][]byte) (int, error) {
	sectorOff := 0
	sectors := 1
	for _, rec := range records {
		if len(rec) > isoSectorSize {
			return 0, errors.New("ISO directory record exceeds sector size")
		}
		if sectorOff+len(rec) > isoSectorSize {
			sectors++
			sectorOff = 0
		}
		sectorOff += len(rec)
	}
	return sectors, nil
}

func packDirRecords(records [][]byte) ([]byte, error) {
	sectors, err := dirSectorCount(records)
	if err != nil {
		return nil, err
	}
	out := make([]byte, sectors*isoSectorSize)
	sectorOff := 0
	sector := 0
	for _, rec := range records {
		if sectorOff+len(rec) > isoSectorSize {
			sector++
			sectorOff = 0
		}
		copy(out[sector*isoSectorSize+sectorOff:], rec)
		sectorOff += len(rec)
	}
	return out, nil
}

func buildPathTable(dirs []*isoNode, bigEndian bool) []byte {
	index := make(map[*isoNode]uint16, len(dirs))
	for i, d := range dirs {
		index[d] = uint16(i + 1)
	}
	var out []byte
	for _, d := range dirs {
		id := []byte{0}
		if d.parent != nil {
			id = []byte(d.isoID)
		}
		rec := make([]byte, 0, 10+len(id))
		rec = append(rec, byte(len(id)), 0)
		if bigEndian {
			var b [4]byte
			binary.BigEndian.PutUint32(b[:], d.extent)
			rec = append(rec, b[:]...)
			parent := index[d.parent]
			if d.parent == nil {
				parent = 1
			}
			var p [2]byte
			binary.BigEndian.PutUint16(p[:], parent)
			rec = append(rec, p[:]...)
		} else {
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], d.extent)
			rec = append(rec, b[:]...)
			parent := index[d.parent]
			if d.parent == nil {
				parent = 1
			}
			var p [2]byte
			binary.LittleEndian.PutUint16(p[:], parent)
			rec = append(rec, p[:]...)
		}
		rec = append(rec, id...)
		if len(id)%2 == 1 {
			rec = append(rec, 0)
		}
		out = append(out, rec...)
	}
	return out
}

func isoVolumeID(name string) []byte {
	id := isoSanitize(name)
	if id == "" {
		id = "TASH"
	}
	if len(id) > 32 {
		id = id[:32]
	}
	b := make([]byte, 32)
	for i := range b {
		b[i] = ' '
	}
	copy(b, id)
	return b
}

func padSpace(dst []byte, s string) {
	for i := range dst {
		dst[i] = ' '
	}
	copy(dst, s)
}

func writePVD(pvd []byte, o Options, totalSectors uint32, pathTableSize uint32, lSector, mSector uint32, root *isoNode, dateI7 [7]byte) error {
	if len(pvd) != isoSectorSize {
		return errors.New("PVD must be one ISO sector")
	}
	pvd[0] = 1
	copy(pvd[1:6], "CD001")
	pvd[6] = 1
	pvd[7] = 0
	padSpace(pvd[8:40], "TASH ZAAP")
	copy(pvd[40:72], isoVolumeID(o.VolumeName))
	putBoth32(pvd[80:88], totalSectors)
	putBoth16(pvd[120:124], 1)
	putBoth16(pvd[124:128], 1)
	putBoth16(pvd[128:132], isoSectorSize)
	putBoth32(pvd[132:140], pathTableSize)
	binary.LittleEndian.PutUint32(pvd[140:144], lSector)
	binary.LittleEndian.PutUint32(pvd[144:148], 0)
	binary.BigEndian.PutUint32(pvd[148:152], mSector)
	binary.BigEndian.PutUint32(pvd[152:156], 0)
	// The PVD root directory record is a fixed 34-byte record without a
	// system-use area (Rock Ridge SP lives in the root "." record instead).
	rootRec := make([]byte, 34)
	rootRec[0] = 34
	putBoth32(rootRec[2:10], root.extent)
	putBoth32(rootRec[10:18], root.length)
	copy(rootRec[18:25], dateI7[:])
	rootRec[25] = 0x02
	putBoth16(rootRec[28:32], 1)
	rootRec[32] = 1
	rootRec[33] = 0
	copy(pvd[156:190], rootRec)
	padSpace(pvd[190:318], "TASH "+o.Version+" "+o.Arch)
	padSpace(pvd[318:446], "NYPR STUDIOZ")
	padSpace(pvd[446:574], "TASH ZAAP")
	padSpace(pvd[574:702], "TASH ZAAP "+o.Version)
	padSpace(pvd[702:739], "")
	padSpace(pvd[739:776], "")
	padSpace(pvd[776:813], "")
	copy(pvd[813:830], isoDate17(o.Timestamp))
	copy(pvd[830:847], isoDate17(o.Timestamp))
	for i := 847; i < 864; i++ {
		pvd[i] = '0'
	}
	pvd[863] = 0
	copy(pvd[864:881], isoDate17(o.Timestamp))
	pvd[881] = 1
	return nil
}

// BuildISO builds the pure-Go ISO9660 + Rock Ridge payload for opts.
func BuildISO(opts Options) ([]byte, error) {
	o, err := opts.normalize()
	if err != nil {
		return nil, err
	}
	meta := metadataFor(o, "udif-uncompressed-iso9660")
	root, err := isoTree(o, meta)
	if err != nil {
		return nil, err
	}
	assignISONames(root)
	sortChildrenByISO(root)
	assignInodes(root)

	dirs := bfsDirs(root)
	date := isoDate7(o.Timestamp)

	lTablePlaceholder := buildPathTable(dirs, false)
	pathTableSize := uint32(len(lTablePlaceholder))
	pathTableSectors := (int(pathTableSize) + isoSectorSize - 1) / isoSectorSize
	lSector := uint32(18)
	mSector := lSector + uint32(pathTableSectors)
	nextSector := mSector + uint32(pathTableSectors)

	// Sector sizing pass for directories, then assign directory extents.
	for _, d := range dirs {
		parent := d.parent
		if parent == nil {
			parent = d
		}
		specs := dirRecSpecs(d, parent, d == root)
		recs := make([][]byte, 0, len(specs))
		for _, spec := range specs {
			rec, err := buildISORecord(spec, date)
			if err != nil {
				return nil, err
			}
			recs = append(recs, rec)
		}
		sectors, err := dirSectorCount(recs)
		if err != nil {
			return nil, err
		}
		d.extent = nextSector
		d.length = uint32(sectors * isoSectorSize)
		nextSector += uint32(sectors)
	}

	// File extents in deterministic tree order.
	var files []*isoNode
	var walk func(n *isoNode)
	walk = func(n *isoNode) {
		for _, c := range n.children {
			if c.isDir {
				walk(c)
			} else if len(c.data) > 0 {
				sectors := uint32((len(c.data) + isoSectorSize - 1) / isoSectorSize)
				c.extent = nextSector
				c.length = uint32(len(c.data))
				c.dataSize = sectors
				nextSector += sectors
				files = append(files, c)
			}
		}
	}
	walk(root)

	totalSectors := nextSector
	if uint64(totalSectors)*isoSectorSize > 0xFFFFFFFF {
		return nil, errors.New("ISO image exceeds 4 GiB")
	}
	img := make([]byte, int(totalSectors)*isoSectorSize)

	pvd := img[isoPVDOffset : isoPVDOffset+isoSectorSize]
	if err := writePVD(pvd, o, totalSectors, pathTableSize, lSector, mSector, root, date); err != nil {
		return nil, err
	}
	term := img[17*isoSectorSize : 18*isoSectorSize]
	term[0] = 255
	copy(term[1:6], "CD001")
	term[6] = 1

	lTable := buildPathTable(dirs, false)
	mTable := buildPathTable(dirs, true)
	if len(lTable) != int(pathTableSize) || len(mTable) != len(lTable) {
		return nil, errors.New("path table size mismatch")
	}
	copy(img[int(lSector)*isoSectorSize:], lTable)
	copy(img[int(mSector)*isoSectorSize:], mTable)

	for _, d := range dirs {
		parent := d.parent
		if parent == nil {
			parent = d
		}
		specs := dirRecSpecs(d, parent, d == root)
		recs := make([][]byte, 0, len(specs))
		for _, spec := range specs {
			rec, err := buildISORecord(spec, date)
			if err != nil {
				return nil, err
			}
			recs = append(recs, rec)
		}
		data, err := packDirRecords(recs)
		if err != nil {
			return nil, err
		}
		if len(data) != int(d.length) {
			return nil, fmt.Errorf("directory %q size mismatch: %d vs %d", d.name, len(data), d.length)
		}
		copy(img[int(d.extent)*isoSectorSize:], data)
	}
	for _, f := range files {
		copy(img[int(f.extent)*isoSectorSize:], f.data)
	}
	return img, nil
}
