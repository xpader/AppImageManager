// Package atomicfile writes files via a temporary file and rename, so
// directory watchers (GFileMonitor, KDirWatch, inotify) see a create/rename
// event instead of an in-place overwrite.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write atomically writes data to path with permissions perm. The temporary
// file lives in the target directory so the final rename stays on the same
// filesystem, and it is removed if any step fails.
func Write(path string, data []byte, perm os.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".aim-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(perm); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	return nil
}
