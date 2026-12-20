//go:build !windows

package platform

import "os"

// Admin reports whether the process is running as root.
func Admin() bool { return os.Geteuid() == 0 }
