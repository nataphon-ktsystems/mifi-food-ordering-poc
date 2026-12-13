package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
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
	Name   string
	Satang int
	Active bool
}
type Line struct {
	Name             string
	Satang, Quantity int
}
type Order struct {
	ID      int
	Table   string
	Lines   []Line
	State   string
	Created time.Time
}
type Database struct {
	Items       []Item
	Orders      []Order
	QRPending   bool
	WiFiPending bool
}
type App struct {
	sync.Mutex
	db                                       Database
	path, password, publicURL, printer, font string
	wifiSSID, wifiKey                        string
	sessions                                 map[string]time.Time
	lastPrint                                string
}
type View struct {
	Items                            []Item
	Orders                           []Order
	URL, Printer, Message, Token     string
	Admin, Login                     bool
	ProblemBack, WiFiSSID, WiFiState string
}

var page = template.Must(template.New("page").Funcs(template.FuncMap{"money": func(n int) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }}).Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Table Orders</title><style>
*{box-sizing:border-box}body{margin:0;background:#f8f5ed;color:#252b24;font:16px system-ui,sans-serif}main{max-width:46rem;margin:auto;padding:1.4rem}header{display:flex;justify-content:space-between;align-items:center;border-bottom:2px solid #41503b;margin-bottom:1.4rem}a{color:#315438}form,article{background:white;border:1px solid #e1ded4;padding:1rem;margin:.8rem 0;border-radius:.6rem}label{display:block;margin:.5rem 0}input,button{font:inherit;padding:.55rem;border:1px solid #8b9581;border-radius:.35rem}input{max-width:100%}input[type=number]{width:5rem}button{background:#315438;color:white;cursor:pointer}article p{margin:.4rem 0}.menu{display:grid;grid-template-columns:1fr auto;align-items:center;border-bottom:1px solid #ddd;padding:.35rem 0}.status{color:#3e5739;overflow-wrap:anywhere}.problem{border-left:4px solid #a04732}.problem p{color:#742f20}.button{display:inline-block;background:#315438;color:white;padding:.55rem .8rem;border-radius:.35rem;text-decoration:none}
</style><main><header><h1>{{if .Admin}}Shop admin{{else}}Table Orders{{end}}</h1>{{if .Admin}}<a href="/">Menu</a>{{else}}<a href="/admin">Admin</a>{{end}}</header>
{{if .ProblemBack}}<article class="problem" role="alert"><p>{{.Message}}</p><a class="button" href="{{.ProblemBack}}">{{if .Admin}}Back to admin{{else}}Back to menu{{end}}</a></article>{{else}}
{{if .Message}}<p class="status" role="status">{{.Message}}</p>{{end}}
{{if .Admin}}
<p>Printer: {{.Printer}}</p><p class="status">{{.URL}}</p>
<form method="post" action="/admin/qr"><input type="hidden" name="token" value="{{.Token}}"><button>Print customer QR</button></form>
{{if .WiFiSSID}}<form method="post" action="/admin/wifi-qr"><input type="hidden" name="token" value="{{.Token}}"><label>Maintenance Wi-Fi · {{.WiFiSSID}} · {{.WiFiState}}</label><button>Print maintenance Wi-Fi QR</button></form>{{end}}
<h2>Menu</h2>
{{range $id,$item := .Items}}<form method="post" action="/admin/menu"><input type="hidden" name="token" value="{{$.Token}}"><input type="hidden" name="id" value="{{$id}}"><label>Item <input name="name" required maxlength="45" value="{{$item.Name}}"></label><label>Price (฿) <input name="price" required inputmode="decimal" value="{{money $item.Satang}}"></label><label><input type="checkbox" name="active" {{if $item.Active}}checked{{end}}> Available</label><button>Save item</button></form>{{end}}
<form method="post" action="/admin/menu"><input type="hidden" name="token" value="{{.Token}}"><label>New item <input name="name" required maxlength="45"></label><label>Price (฿) <input name="price" required inputmode="decimal"></label><button>Add item</button></form>
<h2>Recent orders</h2>{{range .Orders}}<article><strong>#{{.ID}} · Table {{.Table}}</strong><p>{{.State}}</p>{{range .Lines}}<p>{{.Quantity}} × {{.Name}}</p>{{end}}</article>{{else}}<p>No orders yet.</p>{{end}}
<form method="post" action="/admin/logout"><input type="hidden" name="token" value="{{.Token}}"><button>Sign out</button></form>
{{else if .Login}}
<form method="post" action="/admin/login"><label>Username <input name="username" autocomplete="username" required></label><label>Password <input name="password" type="password" autocomplete="current-password" required></label><button>Sign in</button></form>
{{else}}
{{if .Items}}<form method="post" action="/order"><label>Table number <input name="table" required maxlength="8" inputmode="numeric"></label>{{range $id,$item := .Items}}{{if $item.Active}}<label class="menu"><span>{{$item.Name}} · ฿{{money $item.Satang}}</span><input aria-label="Quantity for {{$item.Name}}" type="number" min="0" max="20" name="q{{$id}}" value="0"></label>{{end}}{{end}}<p><button>Place order</button></p></form>{{else}}<p>The menu is being prepared.</p>{{end}}
{{end}}{{end}}</main></html>`))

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
	}
	renderStatus(w, status, View{Admin: admin, Message: message, ProblemBack: back})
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
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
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
		if r.PostForm.Get("username") != "admin" || bcrypt.CompareHashAndPassword([]byte(a.password), []byte(r.PostForm.Get("password"))) != nil {
			renderStatus(w, http.StatusUnauthorized, View{Login: true, Message: "Sign-in failed. Check your username and password."})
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
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		render(w, View{Items: a.db.Items})
	case r.Method == "GET" && r.URL.Path == "/placed":
		render(w, View{Message: "Order #" + r.URL.Query().Get("id") + " received. Please stay at your table."})
	case r.Method == "GET" && r.URL.Path == "/admin":
		if !admin {
			render(w, View{Login: true})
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
		render(w, View{Admin: true, Token: token, Items: a.db.Items, Orders: recent, URL: a.publicURL, Printer: msg, WiFiSSID: a.wifiSSID, WiFiState: wifiState()})
	case r.Method == "POST" && r.URL.Path == "/order":
		table := strings.TrimSpace(r.PostForm.Get("table"))
		if !clean(table, 8) || strings.Trim(table, "0123456789") != "" {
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
				order.Lines = append(order.Lines, Line{item.Name, item.Satang, n})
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
		http.Redirect(w, r, fmt.Sprintf("/placed?id=%d", order.ID), 303)
	case r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/admin/"):
		if !admin || subtle.ConstantTimeCompare([]byte(token), []byte(r.PostForm.Get("token"))) != 1 {
			problem(w, r, 403, "Sign in again")
			return
		}
		before := a.db
		before.Items = append([]Item(nil), a.db.Items...)
		switch r.URL.Path {
		case "/admin/logout":
			delete(a.sessions, token)
		case "/admin/qr":
			if a.publicURL == "" {
				problem(w, r, http.StatusBadRequest, "Public URL is not configured.")
				return
			}
			a.db.QRPending = true
		case "/admin/wifi-qr":
			if a.wifiSSID == "" || a.wifiKey == "" {
				problem(w, r, http.StatusBadRequest, "Maintenance Wi-Fi is not configured.")
				return
			}
			a.db.WiFiPending = true
		case "/admin/menu":
			name := strings.TrimSpace(r.PostForm.Get("name"))
			p, e := price(strings.TrimSpace(r.PostForm.Get("price")))
			if !clean(name, 45) || e != nil {
				problem(w, r, http.StatusBadRequest, "Enter an item name and price.")
				return
			}
			id := r.PostForm.Get("id")
			if id == "" {
				if len(a.db.Items) >= 80 {
					problem(w, r, http.StatusBadRequest, "Menu limit reached.")
					return
				}
				a.db.Items = append(a.db.Items, Item{name, p, true})
			} else {
				i, e := strconv.Atoi(id)
				if e != nil || i < 0 || i >= len(a.db.Items) {
					problem(w, r, http.StatusBadRequest, "Unknown item.")
					return
				}
				a.db.Items[i] = Item{name, p, r.PostForm.Get("active") == "on"}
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
	if len(os.Args) == 3 && os.Args[1] == "sample-receipt" {
		sample := Order{ID: 1, Table: "7", Lines: []Line{{"ข้าวผัดกุ้ง", 6500, 2}, {"น้ำเปล่า", 1000, 1}}}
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
