package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type Item struct {
	ExtraLabel      string `json:",omitempty"`
	ExtraMax        int    `json:",omitempty"`
	Category        string `json:",omitempty"`
	Name            string
	Satang          int
	Active          bool
	Choices, Extras []Option
	Soup            []Option `json:",omitempty"`
}
type Line struct {
	Name             string
	Satang, Quantity int
	Options          []string
	Note             string `json:",omitempty"`
}
type Order struct {
	ID      int
	Table   string
	Lines   []Line
	State   string
	Created time.Time
}
type Database struct {
	MenuVersion                        string            `json:",omitempty"`
	TableLinks                         map[string]string `json:",omitempty"`
	QRTableLink                        string            `json:",omitempty"`
	StoreName                          string            `json:",omitempty"`
	Items                              []Item
	Orders                             []Order
	QRPending                          bool
	Provisioning, ProvisionSlipPending bool
	QCPassed                           string
}
type App struct {
	sync.Mutex
	db                                       Database
	path, password, publicURL, printer, font string
	wifiSSID, wifiKey                        string
	sessions                                 map[string]time.Time
	lastPrint                                string
	wifiPrintUntil                           time.Time
	cutPaper                                 bool
	printInFlight                            bool
}
type View struct {
	MenuVersion                      string
	Table, TableLink                 string
	StoreName                        string
	Items                            []Item
	Orders                           []Order
	URL, Printer, Message, Token     string
	Admin, Login                     bool
	ProblemBack, WiFiSSID, WiFiState string
	Lang, OrderID                    string
	Today, Overall                   Sales
	QCChecks                         []string
}

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Funcs(template.FuncMap{
	"money":   func(n int) string { return fmt.Sprintf("%d.%02d", n/100, n%100) },
	"choices": formatChoices,
}).Parse(pageHTML))

func (a *App) save() error {
	data, err := json.Marshal(a.db)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".orders-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), a.path); err != nil {
		return err
	}
	return nil
}

func render(w http.ResponseWriter, v View) { renderStatus(w, http.StatusOK, v) }

func renderStatus(w http.ResponseWriter, status int, v View) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := page.Execute(w, v); err != nil {
		log.Print(err)
	}
}
func problem(w http.ResponseWriter, r *http.Request, status int, message string) {
	admin := strings.HasPrefix(r.URL.Path, "/admin")
	back := "/"
	if admin {
		back = "/admin"
	} else if link := r.URL.Query().Get("table_qr"); link != "" {
		back = "/?table_qr=" + url.QueryEscape(link)
	}
	renderStatus(w, status, View{Lang: viewLanguage(r), Admin: admin, Message: message, ProblemBack: back})
}

func wifiState() string {
	links, _ := filepath.Glob("/sys/class/net/phy*-ap*/operstate")
	for _, link := range links {
		state, err := os.ReadFile(link)
		if err == nil && strings.TrimSpace(string(state)) == "up" {
			return "Broadcasting"
		}
	}
	return "Offline"
}
func validTable(table string) bool { return clean(table, 8) && strings.Trim(table, "0123456789") == "" }

func clean(s string, max int) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func price(s string) (int, error) {
	p := strings.Split(s, ".")
	if len(p) > 2 || p[0] == "" || len(p[0]) > 4 {
		return 0, fmt.Errorf("invalid price")
	}
	for _, part := range p {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("invalid price")
			}
		}
	}
	whole, _ := strconv.Atoi(p[0])
	cents := 0
	if len(p) == 2 {
		if len(p[1]) < 1 || len(p[1]) > 2 {
			return 0, fmt.Errorf("invalid price")
		}
		cents, _ = strconv.Atoi(p[1])
		if len(p[1]) == 1 {
			cents *= 10
		}
	}
	return whole*100 + cents, nil
}
func (a *App) serve(w http.ResponseWriter, r *http.Request) {
	if lang := r.URL.Query().Get("lang"); r.Method == "GET" && (lang == "th" || lang == "en") {
		http.SetCookie(w, &http.Cookie{Name: "shop_lang", Value: lang, Path: "/", SameSite: http.SameSiteLaxMode, MaxAge: 31536000})
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 32768)
		if r.ParseForm() != nil {
			problem(w, r, http.StatusBadRequest, "Invalid form")
			return
		}
	}
	cookie, _ := r.Cookie("shop_session")
	token := ""
	if cookie != nil {
		token = cookie.Value
	}
	if r.Method == "POST" && r.URL.Path == "/admin/login" {
		if bcrypt.CompareHashAndPassword([]byte(a.password), []byte(r.PostForm.Get("password"))) != nil {
			renderStatus(w, http.StatusUnauthorized, View{Lang: viewLanguage(r), Login: true, Message: "Sign-in failed. Check your password."})
			return
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			problem(w, r, 503, "Sign-in unavailable")
			return
		}
		token = hex.EncodeToString(key[:])
		a.Lock()
		for k, e := range a.sessions {
			if time.Now().After(e) {
				delete(a.sessions, k)
			}
		}
		a.sessions[token] = time.Now().Add(8 * time.Hour)
		a.Unlock()
		http.SetCookie(w, &http.Cookie{Name: "shop_session", Value: token, Path: "/admin", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 28800})
		http.Redirect(w, r, "/admin", 303)
		return
	}
	a.Lock()
	defer a.Unlock()
	admin := time.Now().Before(a.sessions[token])
	tableLink := r.URL.Query().Get("table_qr")
	lockedTable := a.db.TableLinks[tableLink]
	if tableLink != "" && lockedTable == "" {
		renderStatus(w, http.StatusBadRequest, View{Lang: viewLanguage(r), Message: "This table QR is no longer valid.", ProblemBack: "/"})
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		render(w, View{Lang: viewLanguage(r), Items: a.db.Items, MenuVersion: a.db.MenuVersion, Table: lockedTable, TableLink: tableLink, StoreName: a.db.StoreName})
	case r.Method == "GET" && r.URL.Path == "/placed":
		render(w, View{Lang: viewLanguage(r), StoreName: a.db.StoreName, Table: lockedTable, TableLink: tableLink, OrderID: r.URL.Query().Get("id")})
	case r.Method == "GET" && r.URL.Path == "/admin":
		if !admin {
			render(w, View{Lang: viewLanguage(r), Login: true})
			return
		}
		recent := make([]Order, 0, 20)
		for i := len(a.db.Orders) - 1; i >= 0 && len(recent) < 20; i-- {
			recent = append(recent, a.db.Orders[i])
		}
		msg := a.lastPrint
		if msg == "" {
			msg = "Waiting for USB printer"
		}
		today, overall := sales(a.db.Orders, time.Now())
		render(w, View{Lang: viewLanguage(r), Today: today, Overall: overall, Admin: true, Token: token, StoreName: a.db.StoreName, Items: a.db.Items, Orders: recent, URL: a.publicURL, Printer: msg, WiFiSSID: a.wifiSSID, WiFiState: wifiState(), QCChecks: checksFor(a.db.Provisioning, a.cutPaper)})
	case r.Method == "POST" && r.URL.Path == "/order":
		if a.db.MenuVersion != "" && r.PostForm.Get("menu_version") != a.db.MenuVersion {
			problem(w, r, http.StatusConflict, "The menu has changed. Open it again before ordering.")
			return
		}
		table := strings.TrimSpace(r.PostForm.Get("table"))
		if lockedTable != "" {
			table = lockedTable
		}
		if !validTable(table) {
			problem(w, r, http.StatusBadRequest, "Enter a table number.")
			return
		}
		order := Order{ID: len(a.db.Orders) + 1, Table: table, Created: time.Now().UTC(), State: "Queued"}
		for i, item := range a.db.Items {
			if !item.Active {
				continue
			}
			raw := r.PostForm.Get(fmt.Sprintf("q%d", i))
			if raw == "" {
				continue
			}
			n, e := strconv.Atoi(raw)
			if e != nil || n < 0 || n > 20 {
				problem(w, r, http.StatusBadRequest, "Quantities must be between 0 and 20.")
				return
			}
			if n > 0 {
				line := Line{Name: item.Name, Satang: item.Satang, Quantity: n}
				if !addOption(&line, item.Choices, r.PostForm.Get(fmt.Sprintf("c%d", i)), true) ||
					!addOption(&line, item.Soup, r.PostForm.Get(fmt.Sprintf("s%d", i)), true) ||
					!addExtras(&line, item, r.PostForm[fmt.Sprintf("e%d", i)]) {
					problem(w, r, http.StatusBadRequest, "Choose a valid menu option.")
					return
				}
				line.Note = strings.TrimSpace(r.PostForm.Get(fmt.Sprintf("note%d", i)))
				if line.Note != "" && !clean(line.Note, 80) {
					problem(w, r, http.StatusBadRequest, "Enter a note of at most 80 characters on one line.")
					return
				}
				order.Lines = append(order.Lines, line)
			}
		}
		if len(order.Lines) == 0 {
			problem(w, r, http.StatusBadRequest, "Choose at least one item.")
			return
		}
		a.db.Orders = append(a.db.Orders, order)
		if a.save() != nil {
			a.db.Orders = a.db.Orders[:len(a.db.Orders)-1]
			problem(w, r, 503, "Could not save order")
			return
		}
		location := fmt.Sprintf("/placed?id=%d", order.ID)
		if tableLink != "" {
			location += "&table_qr=" + url.QueryEscape(tableLink)
		}
		http.Redirect(w, r, location, 303)
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/admin/"):
		if !admin || subtle.ConstantTimeCompare([]byte(token), []byte(r.PostForm.Get("token"))) != 1 {
			problem(w, r, 403, "Sign in again")
			return
		}
		before := a.db
		before.Items = append([]Item(nil), a.db.Items...)
		switch r.URL.Path {
		case "/admin/store":
			name := strings.TrimSpace(r.PostForm.Get("store_name"))
			if name != "" && !clean(name, 80) {
				problem(w, r, http.StatusBadRequest, "Enter a store name of at most 80 characters.")
				return
			}
			previous := a.db.StoreName
			a.db.StoreName = name
			if err := a.save(); err != nil {
				a.db.StoreName = previous
				problem(w, r, http.StatusInternalServerError, "Could not save change")
				return
			}
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		case "/admin/finish-provisioning":
			a.finishProvisioning(w, r, before)
			return
		case "/admin/logout":
			delete(a.sessions, token)
		case "/admin/qr":
			if a.publicURL == "" {
				problem(w, r, http.StatusBadRequest, "Public URL is not configured.")
				return
			}
			if a.db.QRPending {
				problem(w, r, http.StatusConflict, "A customer QR slip is already queued.")
				return
			}
			table := strings.TrimSpace(r.PostForm.Get("table"))
			link := ""
			if table != "" {
				if !validTable(table) {
					problem(w, r, http.StatusBadRequest, "Enter a table number.")
					return
				}
				for key, value := range a.db.TableLinks {
					if value == table {
						link = key
						break
					}
				}
				if link == "" {
					var key [16]byte
					if _, err := rand.Read(key[:]); err != nil {
						problem(w, r, http.StatusServiceUnavailable, "Could not save change")
						return
					}
					link = hex.EncodeToString(key[:])
					a.db.TableLinks = maps.Clone(a.db.TableLinks)
					if a.db.TableLinks == nil {
						a.db.TableLinks = make(map[string]string)
					}
					a.db.TableLinks[link] = table
				}
			}
			a.db.QRTableLink = link
			a.db.QRPending = true
		case "/admin/wifi-qr":
			if a.wifiSSID == "" || a.wifiKey == "" {
				problem(w, r, http.StatusBadRequest, "Maintenance Wi-Fi is not configured.")
				return
			}
			if _, err := maintenanceAdminURL(a.publicURL, a.wifiKey); err != nil {
				problem(w, r, http.StatusBadRequest, "Public URL is not configured.")
				return
			}
			if time.Now().Before(a.wifiPrintUntil) {
				problem(w, r, http.StatusConflict, "A maintenance slip is already queued.")
				return
			}
			a.wifiPrintUntil = time.Now().Add(time.Minute)
			http.Redirect(w, r, "/admin", http.StatusSeeOther)
			return
		case "/admin/menu":
			name := strings.TrimSpace(r.PostForm.Get("name"))
			p, e := price(strings.TrimSpace(r.PostForm.Get("price")))
			if !clean(name, 45) || e != nil {
				problem(w, r, http.StatusBadRequest, "Enter an item name and price.")
				return
			}
			choices, choicesOK := parseChoices(r.PostForm.Get("choices"))
			extras, extrasOK := parseChoices(r.PostForm.Get("extras"))
			soup, soupOK := parseChoices(r.PostForm.Get("soup"))
			if !choicesOK || !extrasOK || !soupOK {
				problem(w, r, http.StatusBadRequest, "Enter one option per line as name | price.")
				return
			}
			category := strings.TrimSpace(r.PostForm.Get("category"))
			if category != "" && !clean(category, 60) {
				problem(w, r, http.StatusBadRequest, "Enter a category of at most 60 characters.")
				return
			}
			item := Item{Category: category, Name: name, Satang: p, Active: r.PostForm.Get("active") == "on", Choices: choices, Extras: extras, Soup: soup}
			id := r.PostForm.Get("id")
			if id == "" {
				if len(a.db.Items) >= 80 {
					problem(w, r, http.StatusBadRequest, "Menu limit reached.")
					return
				}
				a.db.Items = append(a.db.Items, item)
			} else {
				i, e := strconv.Atoi(id)
				if e != nil || i < 0 || i >= len(a.db.Items) {
					problem(w, r, http.StatusBadRequest, "Unknown item.")
					return
				}
				item.ExtraMax = a.db.Items[i].ExtraMax
				item.ExtraLabel = a.db.Items[i].ExtraLabel
				a.db.Items[i] = item
			}
		default:
			problem(w, r, http.StatusNotFound, "That page could not be found.")
			return
		}
		if a.save() != nil {
			a.db = before
			problem(w, r, 503, "Could not save change")
			return
		}
		http.Redirect(w, r, "/admin", 303)
	default:
		problem(w, r, http.StatusNotFound, "That page could not be found.")
	}
}
func main() {
	if len(os.Args) == 3 && os.Args[1] == "initialize-provisioning" {
		if err := initializeProvisioning(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "sample-receipt" {
		sample := Order{ID: 1, Table: "7", Lines: []Line{{Name: "ข้าวผัดกุ้ง", Satang: 6500, Quantity: 2, Options: []string{"พิเศษ"}}, {Name: "น้ำเปล่า", Satang: 1000, Quantity: 1}}}
		data, err := orderReceipt(sample, os.Args[2])
		if err != nil {
			log.Fatal(err)
		}
		if _, err := os.Stdout.Write(data); err != nil {
			log.Fatal(err)
		}
		return
	}

	if len(os.Args) == 2 && os.Args[1] == "hash" {
		b, e := io.ReadAll(io.LimitReader(os.Stdin, 73))
		if e != nil || len(b) < 12 || len(b) > 72 {
			log.Fatal("Use a password of 12–72 bytes")
		}
		h, e := bcrypt.GenerateFromPassword(b, 11)
		if e != nil {
			log.Fatal(e)
		}
		fmt.Println(string(h))
		return
	}
	dir := os.Getenv("SHOP_DIR")
	if dir == "" {
		dir = "."
	}
	hash, e := os.ReadFile(filepath.Join(dir, "admin.hash"))
	if e != nil {
		log.Fatal(e)
	}
	addr := os.Getenv("SHOP_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	url := os.Getenv("SHOP_PUBLIC_URL")
	if url == "" {
		b, _ := os.ReadFile(filepath.Join(dir, "public-url"))
		url = strings.TrimSpace(string(b))
	}
	a := &App{path: filepath.Join(dir, "orders.json"), password: strings.TrimSpace(string(hash)), publicURL: url, printer: os.Getenv("SHOP_PRINTER"), font: filepath.Join(dir, "Thai.ttf"), sessions: make(map[string]time.Time)}
	if _, err := os.Stat(filepath.Join(dir, "printer-cut.enabled")); err == nil {
		a.cutPaper = true
	} else if !os.IsNotExist(err) {
		log.Fatal(err)
	}
	if ssid, e := os.ReadFile(filepath.Join(dir, "wifi-ssid")); e == nil {
		if key, e := os.ReadFile(filepath.Join(dir, "wifi-key")); e == nil {
			a.wifiSSID = strings.TrimSpace(string(ssid))
			a.wifiKey = strings.TrimSpace(string(key))
		}
	}
	if b, e := os.ReadFile(a.path); e == nil {
		if e = json.Unmarshal(b, &a.db); e != nil {
			log.Fatal(e)
		}
	} else if !os.IsNotExist(e) {
		log.Fatal(e)
	}
	go a.printLoop()
	log.Fatal((&http.Server{Addr: addr, Handler: http.HandlerFunc(a.serve), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}).ListenAndServe())
}
