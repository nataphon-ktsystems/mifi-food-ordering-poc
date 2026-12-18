package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var provisioningChecks = []string{
	"Cold boot on shipping power supply and cables",
	"LTE and public ordering page work",
	"Maintenance Wi-Fi and admin QR work",
	"Thai order, options and totals verified",
}

func (a *App) finishProvisioning(w http.ResponseWriter, r *http.Request, before Database) {
	if !before.Provisioning || a.printInFlight {
		problem(w, r, http.StatusConflict, "Provisioning is closed or a print is in progress.")
		return
	}
	for _, check := range checksFor(true, a.cutPaper) {
		if r.PostForm.Get(check) != "on" {
			problem(w, r, http.StatusBadRequest, "Complete every provisioning check before finishing.")
			return
		}
	}
	a.db = Database{QCPassed: time.Now().UTC().Format(time.RFC3339)}
	if err := a.save(); err != nil {
		a.db = before
		problem(w, r, http.StatusServiceUnavailable, "Could not save change")
		return
	}
	a.wifiPrintUntil = time.Time{}
	clear(a.sessions)
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func initializeProvisioning(dir string) error {
	keyPath := filepath.Join(dir, "tunnel.key")
	if _, err := os.Stat(keyPath); errors.Is(err, os.ErrNotExist) {
		tempDir, err := os.MkdirTemp(dir, ".tunnel-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tempDir)
		tempKey := filepath.Join(tempDir, "key")
		if err := exec.Command("dropbearkey", "-t", "ed25519", "-f", tempKey).Run(); err != nil {
			return err
		}
		if err := os.Rename(tempKey, keyPath); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	raw, err := exec.Command("dropbearkey", "-y", "-f", keyPath).Output()
	if err != nil {
		return err
	}
	var public []byte
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "ssh-ed25519" {
			public, err = base64.StdEncoding.DecodeString(fields[1])
			if err != nil {
				return err
			}
			break
		}
	}
	if len(public) == 0 {
		return errors.New("missing tunnel public key")
	}
	sum := sha256.Sum256(append(public, 0, '1'))
	label := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16]))

	passwordPath := filepath.Join(dir, "wifi-key")
	password, err := os.ReadFile(passwordPath)
	if errors.Is(err, os.ErrNotExist) {
		var secret [9]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		password = []byte(hex.EncodeToString(secret[:]))
		if err := writePrivateFile(passwordPath, append(password, '\n')); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(strings.TrimSpace(string(password))), 11)
	if err != nil {
		return err
	}
	files := map[string][]byte{
		"wifi-ssid":  []byte("Foodshop-" + label[:8] + "\n"),
		"public-url": []byte("https://" + label + ".srv.us/\n"),
		"admin.hash": hash,
	}
	for name, contents := range files {
		if err := writePrivateFile(filepath.Join(dir, name), contents); err != nil {
			return err
		}
	}
	app := App{path: filepath.Join(dir, "orders.json"), db: Database{Provisioning: true, ProvisionSlipPending: true}}
	if _, err := os.Stat(app.path); errors.Is(err, os.ErrNotExist) {
		return app.save()
	} else {
		return err
	}
}

func writePrivateFile(path string, contents []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".provision-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(contents)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func checksFor(provisioning, cutPaper bool) []string {
	if provisioning {
		checks := append([]string(nil), provisioningChecks...)
		if cutPaper {
			return append(checks, "Receipts and QR slips printed and cut correctly")
		}
		return append(checks, "Receipts and QR slips printed correctly")
	}
	return nil
}
