//go:build linux && arm64

package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unsafe"
)

type chipInfo struct {
	Name, Label [32]byte
	Lines       uint32
}

type lineRequest struct {
	Offsets  [64]uint32
	Flags    uint32
	Values   [64]byte
	Consumer [32]byte
	Lines    uint32
	FD       int32
}

func ioctl(fd uintptr, request uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func holdSIMEnable() error {
	chip, err := os.Open("/dev/gpiochip0")
	if err != nil {
		return err
	}
	defer chip.Close()
	var info chipInfo
	if err := ioctl(chip.Fd(), 0x8044b401, unsafe.Pointer(&info)); err != nil {
		return err
	}
	if strings.TrimRight(string(info.Label[:]), "\x00") != "1000000.pinctrl" || info.Lines != 122 {
		return fmt.Errorf("unexpected GPIO controller: %q, %d lines", info.Label, info.Lines)
	}
	request := lineRequest{Flags: 1 << 1, Lines: 1}
	request.Offsets[0] = 1
	request.Values[0] = 1
	copy(request.Consumer[:], "foodshop-sim-enable")
	if err := ioctl(chip.Fd(), 0xc16cb403, unsafe.Pointer(&request)); err != nil {
		return fmt.Errorf("request TLMM GPIO 1 as output high: %w", err)
	}
	defer syscall.Close(int(request.FD))
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(stop)
	<-stop
	return nil
}

func main() {
	if err := holdSIMEnable(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
