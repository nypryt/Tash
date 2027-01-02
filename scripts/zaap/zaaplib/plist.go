package zaap

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// InfoPlist renders the Tash.app Contents/Info.plist for opts.
func InfoPlist(opts Options) ([]byte, error) {
	o, err := opts.normalize()
	if err != nil {
		return nil, err
	}
	meta := metadataFor(o, "app")
	display := strings.TrimSuffix(o.BundleName, ".app")
	var b bytes.Buffer
	fmt.Fprintf(&b, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	fmt.Fprintf(&b, "<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	fmt.Fprintf(&b, "<plist version=\"1.0\">\n<dict>\n")
	entry := func(key, value string) {
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", xmlEscape(key), xmlEscape(value))
	}
	entry("CFBundleDevelopmentRegion", "en")
	entry("CFBundleDisplayName", display)
	entry("CFBundleExecutable", o.BinaryName)
	entry("CFBundleIdentifier", o.BundleID)
	entry("CFBundleInfoDictionaryVersion", "6.0")
	entry("CFBundleName", display)
	entry("CFBundlePackageType", "APPL")
	entry("CFBundleShortVersionString", o.Version)
	entry("CFBundleVersion", o.Version)
	entry("LSMinimumSystemVersion", o.MinOS)
	fmt.Fprintf(&b, "\t<key>NSHighResolutionCapable</key>\n\t<true/>\n")
	entry("TASHArchitecture", o.Arch)
	entry("TASHBinaryPath", meta.BundleBinaryPath())
	entry("TASHReleaseVersion", o.Version)
	fmt.Fprintf(&b, "</dict>\n</plist>\n")
	return b.Bytes(), nil
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// plistBlock is one UDIF resource-fork block table entry.
type plistBlock struct {
	Attributes string
	CFName     string
	Data       []byte
	ID         string
	Name       string
}

func writePlistBlock(b *bytes.Buffer, e plistBlock) {
	b.WriteString("\t\t\t<dict>\n")
	fmt.Fprintf(b, "\t\t\t\t<key>Attributes</key>\n\t\t\t\t<string>%s</string>\n", xmlEscape(e.Attributes))
	fmt.Fprintf(b, "\t\t\t\t<key>CFName</key>\n\t\t\t\t<string>%s</string>\n", xmlEscape(e.CFName))
	b.WriteString("\t\t\t\t<key>Data</key>\n\t\t\t\t<data>\n")
	encoded := base64.StdEncoding.EncodeToString(e.Data)
	for len(encoded) > 0 {
		n := 68
		if len(encoded) < n {
			n = len(encoded)
		}
		b.WriteString("\t\t\t\t\t")
		b.WriteString(encoded[:n])
		b.WriteString("\n")
		encoded = encoded[n:]
	}
	b.WriteString("\t\t\t\t</data>\n")
	fmt.Fprintf(b, "\t\t\t\t<key>ID</key>\n\t\t\t\t<string>%s</string>\n", xmlEscape(e.ID))
	fmt.Fprintf(b, "\t\t\t\t<key>Name</key>\n\t\t\t\t<string>%s</string>\n", xmlEscape(e.Name))
	b.WriteString("\t\t\t</dict>\n")
}

// resourcePlist renders the UDIF resource-fork XML plist containing the blkx
// tables, partition list and ZAAP metadata.
func resourcePlist(meta Metadata, blkx []plistBlock) []byte {
	var b bytes.Buffer
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	b.WriteString("\t<key>resource-fork</key>\n\t<dict>\n")
	b.WriteString("\t\t<key>blkx</key>\n\t\t<array>\n")
	for _, e := range blkx {
		writePlistBlock(&b, e)
	}
	b.WriteString("\t\t</array>\n")
	b.WriteString("\t\t<key>plst</key>\n\t\t<array>\n")
	writePlistBlock(&b, plistBlock{Attributes: "0x0000", ID: "0", Name: ""}) // plst placeholder, matching hdiutil
	b.WriteString("\t\t</array>\n")
	b.WriteString("\t</dict>\n")
	b.WriteString("\t<key>tash-zaap</key>\n")
	b.WriteString(metadataPlistDict(meta, "\t"))
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

func metadataPlistDict(m Metadata, indent string) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s<dict>\n", indent)
	add := func(k, v string) {
		fmt.Fprintf(&b, "%s\t<key>%s</key>\n%s\t<string>%s</string>\n", indent, xmlEscape(k), indent, xmlEscape(v))
	}
	add("arch", m.Arch)
	add("binary", m.Binary)
	add("binary-path", m.BinaryPath)
	add("binary-sha256", m.BinarySHA256)
	add("binary-size", strconv.FormatInt(m.BinarySize, 10))
	add("bundle", m.Bundle)
	add("bundle-id", m.BundleID)
	add("format", m.Format)
	add("min-os", m.MinOS)
	add("version", m.Version)
	add("volume-name", m.VolumeName)
	fmt.Fprintf(&b, "%s</dict>\n", indent)
	return b.String()
}

// metadataPlistSnippet returns the entries to inject before the closing dict
// of an existing (hdiutil-created) resource plist.
func metadataPlistSnippet(m Metadata) string {
	return "\t<key>tash-zaap</key>\n" + metadataPlistDict(m, "\t")
}

// parsePlist parses an XML property list into Go maps/slices/scalars. It only
// supports the subset used by Info.plist and UDIF resource plists; unknown
// containers are parsed generically.
func parsePlist(data []byte) (map[string]any, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("parse plist: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local != "plist" {
			return nil, fmt.Errorf("parse plist: root element is <%s>, want <plist>", se.Name.Local)
		}
		break
	}
	v, err := parsePlistNextValue(dec)
	if err != nil {
		return nil, err
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("parse plist: top-level value is not a dict")
	}
	return root, nil
}

func parsePlistNextValue(dec *xml.Decoder) (any, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("parse plist: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			return parsePlistElement(dec, t)
		case xml.EndElement:
			return nil, fmt.Errorf("parse plist: unexpected </%s>", t.Name.Local)
		}
	}
}

func parsePlistElement(dec *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "plist":
		return parsePlistNextValue(dec)
	case "dict":
		// The <dict> start element has already been consumed.
		m := map[string]any{}
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("parse plist dict: %w", err)
			}
			switch tt := tok.(type) {
			case xml.EndElement:
				if tt.Name.Local == "dict" {
					return m, nil
				}
			case xml.StartElement:
				if tt.Name.Local != "key" {
					return nil, fmt.Errorf("parse plist dict: unexpected <%s>", tt.Name.Local)
				}
				key, err := readPlistText(dec, "key")
				if err != nil {
					return nil, err
				}
				val, err := parsePlistNextValue(dec)
				if err != nil {
					return nil, err
				}
				m[key] = val
			}
		}
	case "array":
		var a []any
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, fmt.Errorf("parse plist array: %w", err)
			}
			switch tt := tok.(type) {
			case xml.EndElement:
				if tt.Name.Local == "array" {
					return a, nil
				}
			case xml.StartElement:
				val, err := parsePlistElement(dec, tt)
				if err != nil {
					return nil, err
				}
				a = append(a, val)
			}
		}
	case "string":
		return readPlistText(dec, "string")
	case "data":
		text, err := readPlistText(dec, "data")
		if err != nil {
			return nil, err
		}
		compact := strings.Map(func(r rune) rune {
			switch r {
			case ' ', '\t', '\r', '\n':
				return -1
			}
			return r
		}, text)
		b, err := base64.StdEncoding.DecodeString(compact)
		if err != nil {
			return nil, fmt.Errorf("parse plist data: %w", err)
		}
		return b, nil
	case "integer":
		text, err := readPlistText(dec, "integer")
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(text), 0, 64)
		if err != nil {
			return nil, fmt.Errorf("parse plist integer %q: %w", text, err)
		}
		return n, nil
	case "real":
		text, err := readPlistText(dec, "real")
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return nil, fmt.Errorf("parse plist real %q: %w", text, err)
		}
		return f, nil
	case "true":
		if err := skipPlistEnd(dec, "true"); err != nil {
			return nil, err
		}
		return true, nil
	case "false":
		if err := skipPlistEnd(dec, "false"); err != nil {
			return nil, err
		}
		return false, nil
	case "date":
		return readPlistText(dec, "date")
	default:
		if err := skipPlistEnd(dec, start.Name.Local); err != nil {
			return nil, err
		}
		return nil, nil
	}
}

func readPlistText(dec *xml.Decoder, tag string) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return "", fmt.Errorf("parse plist: unexpected EOF in <%s>", tag)
			}
			return "", fmt.Errorf("parse plist: %w", err)
		}
		switch tt := tok.(type) {
		case xml.CharData:
			b.Write([]byte(tt))
		case xml.EndElement:
			if tt.Name.Local == tag {
				return b.String(), nil
			}
		case xml.StartElement:
			// Nested markup is not expected in scalar plist values.
			if err := skipPlistEnd(dec, tt.Name.Local); err != nil {
				return "", err
			}
		}
	}
}

func skipPlistEnd(dec *xml.Decoder, tag string) error {
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return fmt.Errorf("parse plist: unexpected EOF in <%s>", tag)
			}
			return err
		}
		if ee, ok := tok.(xml.EndElement); ok && ee.Name.Local == tag {
			return nil
		}
	}
}

func plistMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func plistStringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return ""
	}
}

func metadataFromPlistMap(m map[string]any) (Metadata, error) {
	if m == nil {
		return Metadata{}, errors.New("missing tash-zaap plist metadata")
	}
	meta := Metadata{
		Version:      plistStringField(m, "version"),
		Arch:         plistStringField(m, "arch"),
		Bundle:       plistStringField(m, "bundle"),
		BundleID:     plistStringField(m, "bundle-id"),
		Binary:       plistStringField(m, "binary"),
		BinaryPath:   plistStringField(m, "binary-path"),
		BinarySHA256: strings.ToLower(plistStringField(m, "binary-sha256")),
		Format:       plistStringField(m, "format"),
		VolumeName:   plistStringField(m, "volume-name"),
		MinOS:        plistStringField(m, "min-os"),
	}
	if s := plistStringField(m, "binary-size"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 0 {
			return Metadata{}, fmt.Errorf("invalid binary-size %q", s)
		}
		meta.BinarySize = n
	}
	if meta.Version == "" || meta.Arch == "" || meta.Binary == "" || meta.BinaryPath == "" || meta.BinarySHA256 == "" {
		return Metadata{}, errors.New("incomplete tash-zaap plist metadata")
	}
	if _, err := NormalizeArch(meta.Arch); err != nil {
		return Metadata{}, err
	}
	return meta, nil
}
