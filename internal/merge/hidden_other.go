//go:build !darwin

package merge

// clearHidden is a no-op where there is no hidden file flag.
func clearHidden(path string) error { return nil }

func isHidden(path string) (bool, error) { return false, nil }
