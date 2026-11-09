//go:build windows

package filesystem

import "os"

// Windows development uses the synced file and NTFS link publication. Go does
// not expose directory fsync there; production uses the Linux container volume.
func syncDirectory(_ *os.Root, _ string) error { return nil }
