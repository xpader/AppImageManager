//go:build unix

package manager

import "syscall"

// statDev extracts the st_dev field from an os.Stat syscall result.
func statDev(sys any) uint64 {
	if st, ok := sys.(*syscall.Stat_t); ok {
		return st.Dev
	}
	return 0
}
