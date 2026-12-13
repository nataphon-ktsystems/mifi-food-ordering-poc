//go:build !linux

package main

import (
	"errors"
	"io"
)

func usbPrinterPath() string                        { return "" }
func openUSBPrinter(string) (io.WriteCloser, error) { return nil, errors.New("USBFS requires Linux") }
