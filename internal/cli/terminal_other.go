//go:build !linux && !darwin && !windows

package cli

import (
	"errors"
	"os"
)

// On unsupported platforms require piped input for passwords.
func terminal(stream any) bool {
	f, ok := stream.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
func hideEcho(*os.File) (func(), error) { return nil, errors.ErrUnsupported }
