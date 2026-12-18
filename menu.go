package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Option struct {
	Name   string
	Satang int
}

type Sales struct {
	Orders, Items, Satang int
}

func parseChoices(raw string) ([]Option, bool) {
	var options []Option
	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, amount, found := strings.Cut(line, "|")
		name = strings.TrimSpace(name)
		satang, err := price(strings.TrimSpace(amount))
		if !found || !clean(name, 40) || err != nil || len(options) >= 8 {
			return nil, false
		}
		options = append(options, Option{Name: name, Satang: satang})
	}
	return options, true
}

func formatChoices(options []Option) string {
	lines := make([]string, 0, len(options))
	for _, option := range options {
		lines = append(lines, fmt.Sprintf("%s | %d.%02d", option.Name, option.Satang/100, option.Satang%100))
	}
	return strings.Join(lines, "\n")
}

func addOption(line *Line, options []Option, raw string, required bool) bool {
	if raw == "" {
		return !required || len(options) == 0
	}
	i, err := strconv.Atoi(raw)
	if err != nil || i < 0 || i >= len(options) {
		return false
	}
	line.Options = append(line.Options, options[i].Name)
	line.Satang += options[i].Satang
	return true
}

var bangkok = time.FixedZone("ICT", 7*60*60)

func sales(orders []Order, now time.Time) (today, overall Sales) {
	date := now.In(bangkok).Format(time.DateOnly)
	for _, order := range orders {
		totals := Sales{Orders: 1}
		for _, line := range order.Lines {
			totals.Items += line.Quantity
			totals.Satang += line.Quantity * line.Satang
		}
		overall.Orders++
		overall.Items += totals.Items
		overall.Satang += totals.Satang
		if order.Created.In(bangkok).Format(time.DateOnly) == date {
			today.Orders++
			today.Items += totals.Items
			today.Satang += totals.Satang
		}
	}
	return
}

func viewLanguage(r *http.Request) string {
	if lang := r.URL.Query().Get("lang"); lang == "th" || lang == "en" {
		return lang
	}
	if lang, err := r.Cookie("shop_lang"); err == nil && lang.Value == "en" {
		return "en"
	}
	return "th"
}

func (v View) T(english string) string {
	if v.Lang != "en" {
		if thai, ok := thaiText[english]; ok {
			return thai
		}
	}
	return english
}

func (v View) HasMenu() bool {
	for _, item := range v.Items {
		if item.Active {
			return true
		}
	}
	return false
}

var thaiText = map[string]string{
	"Receipts and QR slips printed correctly":         "พิมพ์ใบออเดอร์และสลิป QR ได้ถูกต้อง",
	"Provisioning checks":                             "รายการตรวจสอบก่อนส่งมอบ",
	"Cold boot on shipping power supply and cables":   "เปิดเครื่องจากสถานะปิดด้วยแหล่งจ่ายไฟและสายที่จะส่งมอบ",
	"LTE and public ordering page work":               "LTE และหน้าสั่งอาหารสาธารณะใช้งานได้",
	"Maintenance Wi-Fi and admin QR work":             "Wi-Fi สำหรับดูแลเครื่องและ QR เข้าหน้าจัดการใช้งานได้",
	"Thai order, options and totals verified":         "ตรวจสอบออเดอร์ภาษาไทย ตัวเลือก และยอดรวมแล้ว",
	"Receipts and QR slips printed and cut correctly": "พิมพ์และตัดใบออเดอร์และสลิป QR ได้ถูกต้อง",
	"Finishing erases test menu items, orders, and queued slips and signs out all admin sessions.": "เมื่อเสร็จสิ้น ระบบจะลบเมนูทดสอบ ออเดอร์ และสลิปที่รอพิมพ์ และออกจากระบบทุกเซสชัน",
	"Finish provisioning":                                 "เสร็จสิ้นการเตรียมเครื่อง",
	"Provisioning is closed or a print is in progress.":   "การเตรียมเครื่องสิ้นสุดแล้ว หรือเครื่องกำลังพิมพ์",
	"Complete every provisioning check before finishing.": "กรุณาตรวจสอบให้ครบทุกข้อก่อนเสร็จสิ้น",

	"A maintenance slip is already queued.": "มีสลิปสำหรับดูแลเครื่องรอพิมพ์อยู่แล้ว",
	"Sign-in failed. Check your password.":  "เข้าสู่ระบบไม่สำเร็จ กรุณาตรวจสอบรหัสผ่าน",

	"Table Orders":  "สั่งอาหาร",
	"Shop admin":    "จัดการร้าน",
	"Menu":          "เมนู",
	"Admin":         "จัดการร้าน",
	"Back to admin": "กลับไปหน้าจัดการร้าน",
	"Back to menu":  "กลับไปที่เมนู",
	"Order received. Please stay at your table.": "ได้รับออเดอร์แล้ว กรุณารอที่โต๊ะ",
	"Printer":                    "เครื่องพิมพ์",
	"Waiting for USB printer":    "กำลังรอเครื่องพิมพ์ USB",
	"Broadcasting":               "กำลังเปิดให้เชื่อมต่อ",
	"Offline":                    "ออฟไลน์",
	"Print customer QR":          "พิมพ์ QR สำหรับสั่งอาหาร",
	"Maintenance Wi-Fi":          "Wi-Fi สำหรับดูแลเครื่อง",
	"Print maintenance Wi-Fi QR": "พิมพ์ QR สำหรับเชื่อมต่อ Wi-Fi",
	"Order totals":               "สรุปยอดสั่งอาหาร",
	"Today (Thailand)":           "วันนี้ (เวลาไทย)",
	"All time":                   "ยอดสะสม",
	"orders":                     "ออเดอร์",
	"items":                      "รายการ",
	"Item":                       "ชื่อเมนู",
	"New item":                   "ชื่อเมนูใหม่",
	"Price (฿)":                  "ราคา (บาท)",
	"Choices":                    "ตัวเลือก",
	"Extras":                     "เพิ่มพิเศษ",
	"None":                       "ไม่เพิ่ม",
	"Enter one option per line as name | price.": "ใส่ตัวเลือกบรรทัดละหนึ่งรายการ ในรูปแบบ ชื่อ | ราคา",
	"Prices are added per item.":                 "ราคาที่ระบุจะบวกเพิ่มต่อหนึ่งหน่วย",
	"Available":                                  "เปิดขาย",
	"Save item":                                  "บันทึกเมนู",
	"Add item":                                   "เพิ่มเมนู",
	"Recent orders":                              "ออเดอร์ล่าสุด",
	"Table":                                      "โต๊ะ",
	"Queued":                                     "รอพิมพ์",
	"USB printer connected":                      "เชื่อมต่อเครื่องพิมพ์ USB แล้ว",
	"Receipt rendering failed":                   "สร้างใบเสร็จไม่สำเร็จ",
	"USB printer could not be opened":            "เปิดเครื่องพิมพ์ USB ไม่สำเร็จ",
	"Printer write failed":                       "ส่งข้อมูลไปเครื่องพิมพ์ไม่สำเร็จ",
	"Sending":                                    "กำลังส่งไปเครื่องพิมพ์",
	"Sent to printer":                            "ส่งไปเครื่องพิมพ์แล้ว",
	"Check printer — incomplete write":           "กรุณาตรวจสอบเครื่องพิมพ์ พิมพ์ไม่ครบ",

	"Printed":                              "พิมพ์แล้ว",
	"No orders yet.":                       "ยังไม่มีออเดอร์",
	"Password":                             "รหัสผ่าน",
	"Sign in":                              "เข้าสู่ระบบ",
	"Sign out":                             "ออกจากระบบ",
	"Table number":                         "หมายเลขโต๊ะ",
	"Quantity":                             "จำนวน",
	"Place order":                          "ส่งออเดอร์",
	"The menu is being prepared.":          "ร้านกำลังจัดเตรียมเมนู",
	"Invalid form":                         "ข้อมูลในแบบฟอร์มไม่ถูกต้อง",
	"Sign-in unavailable":                  "เข้าสู่ระบบไม่ได้ในขณะนี้",
	"Enter a table number.":                "กรุณาใส่หมายเลขโต๊ะ",
	"Quantities must be between 0 and 20.": "จำนวนต้องอยู่ระหว่าง 0 ถึง 20",
	"Choose a valid menu option.":          "กรุณาเลือกตัวเลือกจากเมนู",
	"Choose at least one item.":            "กรุณาเลือกอาหารอย่างน้อยหนึ่งรายการ",
	"Could not save order":                 "บันทึกออเดอร์ไม่สำเร็จ",
	"Sign in again":                        "กรุณาเข้าสู่ระบบอีกครั้ง",
	"Public URL is not configured.":        "ยังไม่ได้ตั้งค่าลิงก์สำหรับสั่งอาหาร",
	"Maintenance Wi-Fi is not configured.": "ยังไม่ได้ตั้งค่า Wi-Fi สำหรับดูแลเครื่อง",
	"Enter an item name and price.":        "กรุณาใส่ชื่อเมนูและราคาที่ถูกต้อง",
	"Menu limit reached.":                  "จำนวนเมนูถึงขีดจำกัดแล้ว",
	"Unknown item.":                        "ไม่พบเมนูนี้",
	"That page could not be found.":        "ไม่พบหน้านี้",
	"Could not save change":                "บันทึกการเปลี่ยนแปลงไม่สำเร็จ",
}
