package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupRestoresFreshInstance(t *testing.T) {
	previousDB, previousName, previousSecret := db, adminName, adminSecret
	t.Cleanup(func() {
		if db != nil {
			db.Close()
		}
		db, adminName, adminSecret = previousDB, previousName, previousSecret
	})
	call := func(method, path string, body []byte, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		out := httptest.NewRecorder()
		serve(out, req)
		return out
	}
	loginAdmin := func(password string) (*http.Cookie, string) {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
		out := call("POST", "/api/login", body, nil, "")
		if out.Code != 200 {
			t.Fatalf("admin login: %d %s", out.Code, out.Body.String())
		}
		cookie := out.Result().Cookies()[0]
		me := call("GET", "/api/me", nil, cookie, "")
		var identity struct {
			CSRF string `json:"csrf"`
		}
		if err := json.Unmarshal(me.Body.Bytes(), &identity); err != nil || identity.CSRF == "" {
			t.Fatalf("admin session: %s %v", me.Body.String(), err)
		}
		return cookie, identity.CSRF
	}
	if err := initDB(filepath.Join(t.TempDir(), "source.sqlite"), "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	adminCookie, csrf := loginAdmin(testAdminPassword)
	user := call("POST", "/api/users", []byte(`{"first_name":"Editor","last_name":"Person"}`), adminCookie, csrf)
	if user.Code != 201 {
		t.Fatalf("create account: %s", user.Body.String())
	}
	var credentials struct{ Username, Password string }
	if err := json.Unmarshal(user.Body.Bytes(), &credentials); err != nil {
		t.Fatal(err)
	}
	card := call("POST", "/api/scorecards", []byte(`{}`), adminCookie, csrf)
	if card.Code != 201 {
		t.Fatalf("create scorecard: %d %s", card.Code, card.Body.String())
	}
	backup := call("GET", "/api/backup", nil, adminCookie, "")
	if backup.Code != 200 || !strings.Contains(backup.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download: %d", backup.Code)
	}
	if bytes.Contains(backup.Body.Bytes(), []byte(testAdminPassword)) || bytes.Contains(backup.Body.Bytes(), []byte(credentials.Password)) {
		t.Fatal("backup contains a plaintext password")
	}
	var content backupFile
	if err := json.Unmarshal(backup.Body.Bytes(), &content); err != nil || len(content.Users) != 1 || len(content.Scorecards) != 1 {
		t.Fatalf("backup content: %v %+v", err, content)
	}

	db.Close()
	if err := initDB(filepath.Join(t.TempDir(), "destination.sqlite"), "admin", "different-admin-password"); err != nil {
		t.Fatal(err)
	}
	newAdminCookie, newCSRF := loginAdmin("different-admin-password")
	if out := call("POST", "/api/backup", backup.Body.Bytes(), nil, ""); out.Code != 401 {
		t.Fatalf("anonymous restore: %d", out.Code)
	}
	if out := call("POST", "/api/backup", backup.Body.Bytes(), newAdminCookie, ""); out.Code != 403 {
		t.Fatalf("restore without CSRF: %d", out.Code)
	}
	bad := call("POST", "/api/backup", []byte(`{"format":"invalid"}`), newAdminCookie, newCSRF)
	if bad.Code != 400 {
		t.Fatalf("invalid backup: %d", bad.Code)
	}
	restored := call("POST", "/api/backup", backup.Body.Bytes(), newAdminCookie, newCSRF)
	if restored.Code != 200 {
		t.Fatalf("restore: %d %s", restored.Code, restored.Body.String())
	}
	if out := call("GET", "/api/scorecards", nil, newAdminCookie, ""); out.Code != 200 || !bytes.Contains(out.Body.Bytes(), []byte(`"id":1`)) {
		t.Fatalf("restored scorecard: %s", out.Body.String())
	}
	teamLogin, _ := json.Marshal(map[string]string{"username": credentials.Username, "password": credentials.Password})
	teamSession := call("POST", "/api/login", teamLogin, nil, "")
	if teamSession.Code != 200 {
		t.Fatalf("restored team login: %d", teamSession.Code)
	}
	if out := call("GET", "/api/backup", nil, teamSession.Result().Cookies()[0], ""); out.Code != 404 {
		t.Fatalf("team member downloaded backup: %d", out.Code)
	}
	oldAdmin, _ := json.Marshal(map[string]string{"username": "admin", "password": testAdminPassword})
	if out := call("POST", "/api/login", oldAdmin, nil, ""); out.Code != 401 {
		t.Fatalf("backup restored old admin password: %d", out.Code)
	}
}
