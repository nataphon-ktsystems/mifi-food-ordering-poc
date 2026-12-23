package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

const paperWidth = 384

var wifiQREscape = strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`)

func maintenanceAdminURL(publicURL, password string) (string, error) {
	admin, err := url.Parse(publicURL)
	if err != nil || admin.Scheme != "https" || admin.Host == "" || admin.User != nil {
		return "", errors.New("maintenance admin URL requires a public HTTPS address")
	}
	admin.Path, admin.RawPath = "/admin", ""
	admin.RawQuery, admin.ForceQuery = "", false
	admin.Fragment, admin.RawFragment = "password="+password, ""
	return admin.String(), nil
}

func maintenanceReceipt(ssid, key, publicURL string) ([]byte, error) {
	payload := "WIFI:T:WPA;S:" + wifiQREscape.Replace(ssid) + ";P:" + wifiQREscape.Replace(key) + ";;"
	wifi, err := qrReceipt(payload)
	if err != nil {
		return nil, err
	}
	adminURL, err := maintenanceAdminURL(publicURL, key)
	if err != nil {
		return nil, err
	}
	admin, err := qrReceipt(adminURL)
	if err != nil {
		return nil, err
	}
	slip := []byte("\x1b@1. Join maintenance Wi-Fi\nNetwork: " + ssid + "\nWiFi/Admin: " + key + "\nSSH: 192.168.77.1\n\n")
	slip = append(slip, wifi[2:]...)
	slip = append(slip, "2. Open admin\nScan, then tap Sign in.\n\n"...)
	return append(slip, admin[2:]...), nil
}

func customerReceipt(url, table string) ([]byte, error) {
	code, err := qrReceipt(url)
	if err != nil {
		return nil, err
	}
	label := []byte("\x1b@Scan to order\nOpen the menu with your camera.\n\n")
	if table != "" {
		label = append(label, "Table "+table+"\n\n"...)
	}
	return append(label, code[2:]...), nil
}

func textLine(dst *image.Alpha, face *font.Face, text string, y int) {
	runes := []rune(text)
	script := language.Latin
	for _, r := range runes {
		if language.LookupScript(r) == language.Thai {
			script = language.Thai
			break
		}
	}
	var shaper shaping.HarfbuzzShaper
	size := fixed.I(24)
	shape := func() shaping.Output {
		return shaper.Shape(shaping.Input{Text: runes, RunEnd: len(runes), Face: face, Size: size, Script: script})
	}
	line := shape()
	if line.Advance > fixed.I(paperWidth-16) {
		size = size * fixed.I(paperWidth-16) / line.Advance
		line = shape()
	}
	scale := float32(size) / 64 / float32(face.Upem())
	pen := float32(8)
	raster := vector.NewRasterizer(paperWidth, dst.Bounds().Dy())
	for _, glyph := range line.Glyphs {
		if outline, ok := face.GlyphDataOutline(glyph.GlyphID); ok {
			x0 := pen + float32(glyph.XOffset)/64
			y0 := float32(y) - float32(glyph.YOffset)/64
			point := func(p ot.SegmentPoint) (float32, float32) { return x0 + p.X*scale, y0 - p.Y*scale }
			for _, segment := range outline.Segments {
				x, y := point(segment.Args[0])
				switch segment.Op {
				case ot.SegmentOpMoveTo:
					raster.ClosePath()
					raster.MoveTo(x, y)
				case ot.SegmentOpLineTo:
					raster.LineTo(x, y)
				case ot.SegmentOpQuadTo:
					x2, y2 := point(segment.Args[1])
					raster.QuadTo(x, y, x2, y2)
				case ot.SegmentOpCubeTo:
					x2, y2 := point(segment.Args[1])
					x3, y3 := point(segment.Args[2])
					raster.CubeTo(x, y, x2, y2, x3, y3)
				}
			}
			raster.ClosePath()
		}
		pen += float32(glyph.Advance) / 64
	}
	raster.Draw(dst, dst.Bounds(), image.NewUniform(color.Alpha{A: 255}), image.Point{})
}

func escpos(img image.Image, black func(color.Color) bool) []byte {
	b := new(bytes.Buffer)
	b.Write([]byte{0x1b, 0x40})
	bounds := img.Bounds()
	stride := (bounds.Dx() + 7) / 8
	for top := 0; top < bounds.Dy(); top += 128 {
		height := min(128, bounds.Dy()-top)
		b.Write([]byte{0x1d, 0x76, 0x30, 0, byte(stride), byte(stride >> 8), byte(height), byte(height >> 8)})
		for y := top; y < top+height; y++ {
			for group := 0; group < stride; group++ {
				var bits byte
				for bit := 0; bit < 8; bit++ {
					x := group*8 + bit
					if x < bounds.Dx() && black(img.At(bounds.Min.X+x, bounds.Min.Y+y)) {
						bits |= 128 >> bit
					}
				}
				b.WriteByte(bits)
			}
		}
	}
	b.WriteString("\n\n\n")
	return b.Bytes()
}
func qrReceipt(url string) ([]byte, error) {
	qr, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	// Use whole modules and retain the quiet zone on narrow receipt paper.
	bitmap := qr.Bitmap()
	side := len(bitmap)
	scale := min(8, 336/side)
	if scale < 1 {
		return nil, errors.New("QR is too large")
	}
	img := image.NewAlpha(image.Rect(0, 0, paperWidth, side*scale+20))
	left := (paperWidth - side*scale) / 2
	for y, row := range bitmap {
		for x, on := range row {
			if on {
				for dy := 0; dy < scale; dy++ {
					for dx := 0; dx < scale; dx++ {
						img.SetAlpha(left+x*scale+dx, 10+y*scale+dy, color.Alpha{A: 255})
					}
				}
			}
		}
	}
	return escpos(img, opaque), nil
}
func opaque(c color.Color) bool { _, _, _, a := c.RGBA(); return a >= 0x8000 }

func orderReceipt(o Order, fontFile string) ([]byte, error) {
	f, e := os.Open(fontFile)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	face, e := font.ParseTTF(f)
	if e != nil {
		return nil, e
	}
	lines := []string{fmt.Sprintf("Order #%d / Table %s", o.ID, o.Table), "--------------------------------"}
	total := 0
	for _, line := range o.Lines {
		sum := line.Satang * line.Quantity
		total += sum
		lines = append(lines, fmt.Sprintf("%d × %s", line.Quantity, line.Name))
		for _, option := range line.Options {
			lines = append(lines, "    + "+option)
		}
		if line.Note != "" {
			lines = append(lines, "    คำขอเพิ่มเติม")
			note := []rune(line.Note)
			for len(note) > 0 {
				end := min(len(note), 16)
				lines = append(lines, "    "+string(note[:end]))
				note = note[end:]
			}
		}
		lines = append(lines, fmt.Sprintf("    %d.%02d THB", sum/100, sum%100))
	}
	lines = append(lines, "--------------------------------", fmt.Sprintf("Total %d.%02d THB", total/100, total%100))
	var buf []byte
	for i, line := range lines {
		img := image.NewAlpha(image.Rect(0, 0, paperWidth, 35))
		textLine(img, face, line, 26)
		encoded := escpos(img, opaque)
		if i == 0 {
			buf = append(buf, encoded[:len(encoded)-3]...)
		} else {
			buf = append(buf, encoded[2:len(encoded)-3]...)
		}
	}
	return append(buf, '\n', '\n', '\n'), nil
}
func (a *App) printerPath() string {
	if a.printer != "" {
		return a.printer
	}
	for _, pattern := range []string{"/dev/usb/lp*", "/dev/lp*"} {
		matches, _ := filepath.Glob(pattern)
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return usbPrinterPath()
}
func (a *App) printLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		a.printNext()
	}
}
func (a *App) printNext() {
	path := a.printerPath()
	a.Lock()
	if !a.wifiPrintUntil.IsZero() && !time.Now().Before(a.wifiPrintUntil) {
		a.wifiPrintUntil = time.Time{}
	}
	if path == "" {
		a.lastPrint = "Waiting for USB printer"
		a.Unlock()
		return
	}
	a.lastPrint = "USB printer connected"
	index := -1
	var order Order
	for i, item := range a.db.Orders {
		if item.State == "Queued" {
			index = i
			order = item
			break
		}
	}
	qr := a.db.QRPending
	tableLink := a.db.QRTableLink
	table := a.db.TableLinks[tableLink]
	wifiUntil := a.wifiPrintUntil
	provisionSlip := a.db.Provisioning
	autoSlip := provisionSlip && a.db.ProvisionSlipPending
	wifi := !qr && (autoSlip || !wifiUntil.IsZero()) && a.wifiSSID != "" && a.wifiKey != ""
	if !qr && !wifi && index < 0 {
		a.Unlock()
		return
	}
	a.printInFlight = true
	a.Unlock()
	defer func() { a.Lock(); a.printInFlight = false; a.Unlock() }()
	var payload []byte
	var err error
	if qr {
		target := a.publicURL
		if tableLink != "" {
			var parsed *url.URL
			parsed, err = url.Parse(target)
			if err == nil {
				query := parsed.Query()
				query.Set("table_qr", tableLink)
				parsed.RawQuery = query.Encode()
				target = parsed.String()
			}
		}
		if err == nil {
			payload, err = customerReceipt(target, table)
		}
	} else if wifi {
		payload, err = maintenanceReceipt(a.wifiSSID, a.wifiKey, a.publicURL)
		if provisionSlip && err == nil {
			payload = append(payload, "QC CHECKLIST\nUnit: "+a.wifiSSID+"\n"...)
			for _, check := range []string{"Cold boot on shipping power", "LTE and public ordering page", "Wi-Fi and admin QR", "Thai order, options and totals"} {
				payload = append(payload, "[ ] "+check+"\n"...)
			}
			payload = append(payload, "[ ] Physical print and scan\n"...)
			if a.cutPaper {
				payload = append(payload, "[ ] Automatic paper cut\n"...)
			}
			payload = append(payload, '\n', '\n', '\n')
		}
	} else {
		payload, err = orderReceipt(order, a.font)
	}
	if err != nil {
		a.Lock()
		a.lastPrint = "Receipt rendering failed"
		a.Unlock()
		log.Print(err)
		return
	}
	if a.cutPaper {
		// ESC/POS GS V 66 0 feeds to the cutter and performs a partial cut.
		payload = append(payload, 0x1d, 0x56, 66, 0)
	}
	var printer io.WriteCloser
	if strings.HasPrefix(path, "usb:") {
		printer, err = openUSBPrinter(path)
	} else {
		printer, err = os.OpenFile(path, os.O_WRONLY, 0)
	}
	if err != nil {
		a.Lock()
		a.lastPrint = "USB printer could not be opened"
		a.Unlock()
		return
	}
	if !qr && !wifi {
		a.Lock()
		a.db.Orders[index].State = "Sending"
		err = a.save()
		if err != nil {
			a.db.Orders[index].State = "Queued"
		}
		a.Unlock()
		if err != nil {
			printer.Close()
			return
		}
	}
	n, err := printer.Write(payload)
	if err == nil && n != len(payload) {
		err = io.ErrShortWrite
	}
	closeErr := printer.Close()
	if err == nil {
		err = closeErr
	}
	a.Lock()
	defer a.Unlock()
	if qr {
		a.db.QRPending = false
		a.db.QRTableLink = ""
	} else if wifi {
		a.db.ProvisionSlipPending = false
		if a.wifiPrintUntil == wifiUntil {
			a.wifiPrintUntil = time.Time{}
		}
	} else if err != nil {
		a.db.Orders[index].State = "Check printer — incomplete write"
	} else {
		a.db.Orders[index].State = "Sent to printer"
	}
	if err != nil {
		a.lastPrint = "Printer write failed"
		log.Print(err)
	}
	if err = a.save(); err != nil {
		log.Print("save print result: ", err)
	}
}
