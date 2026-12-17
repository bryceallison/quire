package merge

import "syscall"

// ufHidden is UF_HIDDEN from <sys/stat.h>: the flag Finder uses to hide a file.
const ufHidden = 0x8000

// clearHidden removes the macOS hidden flag from path if it is set.
func clearHidden(path string) error {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return err
	}
	if st.Flags&ufHidden == 0 {
		return nil
	}
	return syscall.Chflags(path, int(st.Flags&^ufHidden))
}

// isHidden reports whether path has the macOS hidden flag (used in tests).
func isHidden(path string) (bool, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return false, err
	}
	return st.Flags&ufHidden != 0, nil
}
