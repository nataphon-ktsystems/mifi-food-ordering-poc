//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	usbBulk    = 0xc0185502
	usbClaim   = 0x8004550f
	usbRelease = 0x80045510
)

type usbTransfer struct {
	Endpoint, Length, Timeout uint32
	Data                      *byte
}

type usbPrinter struct {
	file            *os.File
	iface, endpoint uint32
}

func usbValue(dir, name string, base int) uint32 {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ^uint32(0)
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), base, 32)
	if err != nil {
		return ^uint32(0)
	}
	return uint32(v)
}

func usbPrinterPath() string {
	devices, _ := filepath.Glob("/sys/bus/usb/devices/*")
	for _, dev := range devices {
		vendor, product := usbValue(dev, "idVendor", 16), usbValue(dev, "idProduct", 16)
		if (vendor == 0x0483 && product == 0x070b) || (vendor == 0x0416 && product == 0x5011) {
			return "usb:" + dev
		}
	}
	return ""
}

func openUSBPrinter(path string) (*usbPrinter, error) {
	device := strings.TrimPrefix(path, "usb:")
	bus, dev := usbValue(device, "busnum", 10), usbValue(device, "devnum", 10)
	if bus > 999 || dev > 999 {
		return nil, fmt.Errorf("USB printer disappeared")
	}
	interfaces, _ := filepath.Glob(device + ":*")
	for _, iface := range interfaces {
		if usbValue(iface, "bInterfaceClass", 16) != 7 {
			continue
		}
		endpoints, _ := filepath.Glob(filepath.Join(iface, "ep_*"))
		for _, ep := range endpoints {
			number := usbValue(ep, "bEndpointAddress", 16)
			if number >= 0x80 || usbValue(ep, "bmAttributes", 16)&3 != 2 {
				continue
			}
			f, err := os.OpenFile(fmt.Sprintf("/dev/bus/usb/%03d/%03d", bus, dev), os.O_RDWR, 0)
			if err != nil {
				return nil, err
			}
			p := &usbPrinter{file: f, iface: usbValue(iface, "bInterfaceNumber", 16), endpoint: number}
			if _, err = usbIoctl(f, usbClaim, unsafe.Pointer(&p.iface)); err != nil {
				f.Close()
				return nil, err
			}
			return p, nil
		}
	}
	return nil, fmt.Errorf("no printer bulk endpoint")
}

func usbIoctl(file *os.File, command uintptr, data unsafe.Pointer) (int, error) {
	n, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), command, uintptr(data))
	runtime.KeepAlive(data)
	runtime.KeepAlive(file)
	if errno != 0 {
		return 0, errno
	}
	return int(n), nil
}
func (p *usbPrinter) Write(data []byte) (n int, err error) {
	for n < len(data) {
		chunk := data[n:min(n+4096, len(data))]
		x := usbTransfer{Endpoint: p.endpoint, Length: uint32(len(chunk)), Timeout: 5000, Data: &chunk[0]}
		sent, e := usbIoctl(p.file, usbBulk, unsafe.Pointer(&x))
		if e != nil {
			return n, e
		}
		if sent == 0 {
			return n, fmt.Errorf("USB printer accepted zero bytes")
		}
		n += sent
	}
	return n, nil
}
func (p *usbPrinter) Close() error {
	_, _ = usbIoctl(p.file, usbRelease, unsafe.Pointer(&p.iface))
	return p.file.Close()
}
