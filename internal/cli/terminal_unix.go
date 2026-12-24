//go:build linux || darwin

package cli

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// The release targets support termios directly, even in a minimal image
// without a shell or stty. Keep the termios pointer live for the syscall.
func termios(f *os.File, op uintptr, state *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), op, uintptr(unsafe.Pointer(state)))
	if errno != 0 {
		return errno
	}
	return nil
}

func terminal(stream any) bool {
	f, ok := stream.(*os.File)
	return ok && termios(f, getTermios, new(syscall.Termios)) == nil
}

func hideEcho(f *os.File) (func(), error) {
	var before syscall.Termios
	if err := termios(f, getTermios, &before); err != nil {
		return nil, err
	}
	hidden := before
	hidden.Lflag &^= syscall.ECHO
	if err := termios(f, setTermios, &hidden); err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() { _ = termios(f, setTermios, &before) }), nil
}
