package cli

import (
	"os"
	"sync"
	"syscall"
)

func terminal(stream any) bool {
	f, ok := stream.(*os.File)
	var mode uint32
	return ok && syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}

func hideEcho(f *os.File) (func(), error) {
	const echo = 4
	h := syscall.Handle(f.Fd())
	var mode uint32
	if err := syscall.GetConsoleMode(h, &mode); err != nil {
		return nil, err
	}
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
	if ok, _, err := set.Call(uintptr(h), uintptr(mode&^echo)); ok == 0 {
		return nil, err
	}
	return sync.OnceFunc(func() { set.Call(uintptr(h), uintptr(mode)) }), nil
}
