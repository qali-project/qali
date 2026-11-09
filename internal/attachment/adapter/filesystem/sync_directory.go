//go:build !windows

package filesystem

import "os"

// The production Linux volume must persist directory entries before the DB can
// commit a reference. The encrypted file itself has already been fsynced.
func syncDirectory(root *os.Root, name string) error {
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return dir.Sync()
}
