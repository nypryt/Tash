package zaap

import (
	"fmt"
	"sort"
	"strings"
)

const (
	hfsModeDir     uint32 = 0o040755
	hfsModeFile    uint32 = 0o100644
	hfsModeExec    uint32 = 0o100755
	hfsModeSymlink uint32 = 0o120777
)

// bundleTree renders the Tash.app bundle, Applications symlink and docs as
// an in-memory HFS+ tree for BuildHFS.
func bundleTree(o Options, meta Metadata) (*hfsNode, error) {
	infoPlist, err := InfoPlist(o)
	if err != nil {
		return nil, err
	}
	manifest, err := manifestJSON(meta)
	if err != nil {
		return nil, err
	}
	root := &hfsNode{Name: "", IsDir: true}
	app := &hfsNode{Name: o.BundleName, IsDir: true, UnixMode: hfsModeDir}
	contents := &hfsNode{Name: "Contents", IsDir: true, UnixMode: hfsModeDir}
	macos := &hfsNode{Name: "MacOS", IsDir: true, UnixMode: hfsModeDir}
	resources := &hfsNode{Name: "Resources", IsDir: true, UnixMode: hfsModeDir}
	macos.Children = []*hfsNode{
		{Name: o.BinaryName, Data: o.Binary, UnixMode: hfsModeExec},
	}
	resources.Children = []*hfsNode{
		{Name: "zaap.json", Data: manifest, UnixMode: hfsModeFile},
	}
	contents.Children = []*hfsNode{
		{Name: "Info.plist", Data: infoPlist, UnixMode: hfsModeFile},
		{Name: "PkgInfo", Data: []byte("APPL????"), UnixMode: hfsModeFile},
		macos,
		resources,
	}
	app.Children = []*hfsNode{contents}
	root.Children = append(root.Children, app,
		&hfsNode{Name: "Applications", IsSymlink: true, Data: []byte("/Applications"), UnixMode: hfsModeSymlink},
	)
	docNames := make([]string, 0, len(o.Docs))
	for name := range o.Docs {
		docNames = append(docNames, name)
	}
	sort.Strings(docNames)
	for _, name := range docNames {
		root.Children = append(root.Children, &hfsNode{
			Name: name, Data: o.Docs[name], UnixMode: hfsModeFile,
		})
	}
	if err := validateHFSTree(root, ""); err != nil {
		return nil, fmt.Errorf("hfs: %w", err)
	}
	return root, nil
}

func validateHFSTree(n *hfsNode, prefix string) error {
	if n.Name != "" {
		if _, err := ValidateRelPath(n.Name); err != nil {
			return err
		}
		if len([]rune(n.Name)) > 255 {
			return fmt.Errorf("name %q is too long for HFS+", n.Name)
		}
	}
	seen := map[string]string{}
	for _, c := range n.Children {
		key := strings.ToLower(c.Name)
		if prev, dup := seen[key]; dup {
			return fmt.Errorf("duplicate name %q (%s)", c.Name, prev)
		}
		seen[key] = prefix + c.Name
		if err := validateHFSTree(c, prefix+c.Name+"/"); err != nil {
			return err
		}
	}
	return nil
}
