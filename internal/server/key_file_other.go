//go:build !windows

package server

func restrictKeyFile(path string) error {
	return nil
}
