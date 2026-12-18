package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var db *sql.DB
var adminName, adminSecret string
var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,31}$`)

func initDB(path, adminUsername, adminPassword string) error {
	if !usernamePattern.MatchString(adminUsername) || len(adminPassword) < 16 {
		return errors.New("ADMIN_USERNAME must be a username and ADMIN_PASSWORD must have at least 16 characters")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	conn.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`, `PRAGMA busy_timeout=5000`, `PRAGMA secure_delete=ON`,
		`CREATE TABLE IF NOT EXISTS app_users (id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('admin','user')), first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS admin_sessions (token_hash TEXT PRIMARY KEY, csrf_token TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS admin_profile (id INTEGER PRIMARY KEY CHECK(id=1), first_name TEXT NOT NULL DEFAULT '', last_name TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS app_sessions (token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES app_users(id) ON DELETE CASCADE, csrf_token TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS app_scorecards (id INTEGER PRIMARY KEY, data TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 1, updated_at TEXT NOT NULL, updated_by INTEGER REFERENCES app_users(id), export_token TEXT, export_revision INTEGER)`,
	} {
		if _, err = conn.Exec(q); err != nil {
			conn.Close()
			return err
		}
	}
	var hasState bool
	cardColumns, err := conn.Query(`PRAGMA table_info(app_scorecards)`)
	if err != nil {
		conn.Close()
		return err
	}
	for cardColumns.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue sql.NullString
		if err = cardColumns.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			cardColumns.Close()
			conn.Close()
			return err
		}
		if name == "state" {
			hasState = true
		}
	}
	if err = cardColumns.Err(); err != nil {
		cardColumns.Close()
		conn.Close()
		return err
	}
	cardColumns.Close()
	if !hasState {
		if _, err = conn.Exec(`ALTER TABLE app_scorecards ADD COLUMN state TEXT NOT NULL DEFAULT 'active'`); err != nil {
			conn.Close()
			return err
		}
	}
	// Keep accounts created by the earlier email-based version of this database.
	columns, err := conn.Query(`PRAGMA table_info(app_users)`)
	if err != nil {
		conn.Close()
		return err
	}
	hasEmail, hasUsername, hasFirstName, hasLastName := false, false, false, false
	for columns.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue sql.NullString
		if err = columns.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			columns.Close()
			conn.Close()
			return err
		}
		if name == "email" {
			hasEmail = true
		}
		if name == "username" {
			hasUsername = true
		}
		if name == "first_name" {
			hasFirstName = true
		}
		if name == "last_name" {
			hasLastName = true
		}
	}
	if err = columns.Err(); err != nil {
		columns.Close()
		conn.Close()
		return err
	}
	columns.Close()
	if hasEmail && !hasUsername {
		if _, err = conn.Exec(`ALTER TABLE app_users RENAME COLUMN email TO username`); err != nil {
			conn.Close()
			return err
		}
	}
	if !hasFirstName {
		if _, err = conn.Exec(`ALTER TABLE app_users ADD COLUMN first_name TEXT NOT NULL DEFAULT ''`); err != nil {
			conn.Close()
			return err
		}
	}
	if !hasLastName {
		if _, err = conn.Exec(`ALTER TABLE app_users ADD COLUMN last_name TEXT NOT NULL DEFAULT ''`); err != nil {
			conn.Close()
			return err
		}
	}
	if err := os.Chmod(path, 0600); err != nil {
		conn.Close()
		return err
	}
	// Update older scorecards to the current schedule and location spelling.
	rows, err := conn.Query(`SELECT id,data,state FROM app_scorecards`)
	if err != nil {
		conn.Close()
		return err
	}
	type sundayUpdate struct {
		id   int64
		data string
	}
	updates := []sundayUpdate{}
	passedIDs := []int64{}
	for rows.Next() {
		var id int64
		var raw, state string
		if err = rows.Scan(&id, &raw, &state); err != nil {
			rows.Close()
			conn.Close()
			return err
		}
		var card Scorecard
		if json.Unmarshal([]byte(raw), &card) != nil {
			continue
		}
		if state == "active" && isPassed(card) {
			passedIDs = append(passedIDs, id)
		}
		_, hasSunday := card.Availability["sunday"]
		oldLocation := card.Location == "South Rhodes"
		if !hasSunday && !oldLocation {
			continue
		}
		delete(card.Availability, "sunday")
		if oldLocation {
			card.Location = "Southroads"
		}
		data, e := json.Marshal(card)
		if e != nil {
			rows.Close()
			conn.Close()
			return e
		}
		updates = append(updates, sundayUpdate{id, string(data)})
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		conn.Close()
		return err
	}
	rows.Close()
	for _, update := range updates {
		if _, err = conn.Exec(`UPDATE app_scorecards SET data=?,revision=revision+1,export_token=NULL,export_revision=NULL WHERE id=?`, update.data, update.id); err != nil {
			conn.Close()
			return err
		}
	}
	for _, id := range passedIDs {
		if _, err = conn.Exec(`UPDATE app_scorecards SET state='passed',export_token=NULL,export_revision=NULL WHERE id=? AND state='active'`, id); err != nil {
			conn.Close()
			return err
		}
	}
	if len(updates) > 0 || len(passedIDs) > 0 {
		if _, err = conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
			conn.Close()
			return err
		}
	}
	// Remove legacy bootstrap accounts and their sessions. Credentials now live only in the environment.
	for _, q := range []string{
		`DELETE FROM app_sessions WHERE user_id IN (SELECT id FROM app_users WHERE role='admin')`,
		`UPDATE app_scorecards SET updated_by=NULL WHERE updated_by IN (SELECT id FROM app_users WHERE role='admin')`,
		`DELETE FROM app_users WHERE role='admin'`,
		`DELETE FROM admin_sessions`,
		`INSERT OR IGNORE INTO admin_profile(id) VALUES(1)`,
	} {
		if _, err = conn.Exec(q); err != nil {
			conn.Close()
			return err
		}
	}
	adminName, adminSecret = strings.ToLower(strings.TrimSpace(adminUsername)), adminPassword
	db = conn
	return nil
}
func nullableUser(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
func loadProfile(id int64, first, last *string) error {
	if id == 0 {
		return db.QueryRow(`SELECT first_name,last_name FROM admin_profile WHERE id=1`).Scan(first, last)
	}
	return db.QueryRow(`SELECT first_name,last_name FROM app_users WHERE id=?`, id).Scan(first, last)
}
func saveProfile(id int64, first, last string) error {
	if id == 0 {
		_, err := db.Exec(`INSERT INTO admin_profile(id,first_name,last_name) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET first_name=excluded.first_name,last_name=excluded.last_name`, first, last)
		return err
	}
	_, err := db.Exec(`UPDATE app_users SET first_name=?,last_name=? WHERE id=?`, first, last, id)
	return err
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func randomPassword() (string, error) {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func randomUsername() (string, error) {
	first := []string{"Amber", "Brave", "Bright", "Calm", "Clever", "Cozy", "Curious", "Dandy", "Daring", "Easy", "Fancy", "Funny", "Gentle", "Happy", "Jolly", "Kind", "Lucky", "Merry", "Misty", "Nimble", "Peppy", "Plucky", "Quiet", "Rapid", "Ready", "Sunny", "Swift", "Tidy", "Witty", "Zesty"}
	second := []string{"Badger", "Bunny", "Cloud", "Comet", "Cricket", "Daisy", "Falcon", "Fern", "Finch", "Fox", "Garden", "Heron", "Kite", "Lantern", "Maple", "Meadow", "Otter", "Panda", "Pebble", "Robin", "Rocket", "Seat", "Sparrow", "Star", "Tiger", "Tulip", "Willow", "Wren"}
	a, err := rand.Int(rand.Reader, big.NewInt(int64(len(first))))
	if err != nil {
		return "", err
	}
	b, err := rand.Int(rand.Reader, big.NewInt(int64(len(second))))
	if err != nil {
		return "", err
	}
	return first[a.Int64()] + second[b.Int64()], nil
}
func createGeneratedUser(firstName, lastName string) (int64, string, string, error) {
	password, err := randomPassword()
	if err != nil {
		return 0, "", "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return 0, "", "", err
	}
	for attempt := 0; attempt < 100; attempt++ {
		username, err := randomUsername()
		if err != nil {
			return 0, "", "", err
		}
		if attempt >= 40 {
			suffix, err := randomToken()
			if err != nil {
				return 0, "", "", err
			}
			username += suffix[:8]
		}
		var used int64
		err = db.QueryRow(`SELECT id FROM app_users WHERE lower(username)=?`, strings.ToLower(username)).Scan(&used)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return 0, "", "", err
		}
		result, err := db.Exec(`INSERT OR IGNORE INTO app_users(username,password_hash,role,first_name,last_name,created_at) VALUES(?,?,'user',?,?,?)`, username, hash, firstName, lastName, now())
		if err != nil {
			return 0, "", "", err
		}
		if added, err := result.RowsAffected(); err != nil || added == 0 {
			if err != nil {
				return 0, "", "", err
			}
			continue
		}
		id, err := result.LastInsertId()
		return id, username, password, err
	}
	return 0, "", "", errors.New("could not find an unused username")
}
func tokenHash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		jsonError(w, 400, "Invalid request.")
		return false
	}
	return true
}
func currentUser(r *http.Request) (int64, string, string, string, bool) {
	c, err := r.Cookie("scoreable_session")
	if err != nil || len(c.Value) != 64 {
		return 0, "", "", "", false
	}
	var id int64
	var username, role, csrf string
	if err := db.QueryRow(`SELECT csrf_token FROM admin_sessions WHERE token_hash=? AND expires_at>?`, tokenHash(c.Value), now()).Scan(&csrf); err == nil {
		return 0, adminName, "admin", csrf, true
	}
	err = db.QueryRow(`SELECT u.id,u.username,u.role,s.csrf_token FROM app_sessions s JOIN app_users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>?`, tokenHash(c.Value), now()).Scan(&id, &username, &role, &csrf)
	return id, username, role, csrf, err == nil
}
func sessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: "scoreable_session", Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", MaxAge: maxAge})
}
func login(w http.ResponseWriter, r *http.Request) {
	var v struct{ Username, Password string }
	if !readJSON(w, r, &v) {
		return
	}
	var id int64
	var hash []byte
	isAdmin := strings.EqualFold(strings.TrimSpace(v.Username), adminName)
	valid := false
	if isAdmin {
		valid = len(v.Password) == len(adminSecret) && subtle.ConstantTimeCompare([]byte(v.Password), []byte(adminSecret)) == 1
	} else {
		err := db.QueryRow(`SELECT id,password_hash FROM app_users WHERE lower(username)=? AND role='user'`, strings.ToLower(strings.TrimSpace(v.Username))).Scan(&id, &hash)
		valid = err == nil && bcrypt.CompareHashAndPassword(hash, []byte(v.Password)) == nil
	}
	if !valid {
		jsonError(w, 401, "Invalid username or password.")
		return
	}
	token, e := randomToken()
	if e != nil {
		jsonError(w, 500, "Could not start session.")
		return
	}
	csrf, e := randomToken()
	if e != nil {
		jsonError(w, 500, "Could not start session.")
		return
	}
	expiry := time.Now().Add(12 * time.Hour).UTC().Format(time.RFC3339Nano)
	if isAdmin {
		_, e = db.Exec(`INSERT INTO admin_sessions(token_hash,csrf_token,expires_at) VALUES(?,?,?)`, tokenHash(token), csrf, expiry)
	} else {
		_, e = db.Exec(`INSERT INTO app_sessions(token_hash,user_id,csrf_token,expires_at) VALUES(?,?,?,?)`, tokenHash(token), id, csrf, expiry)
	}
	if e != nil {
		jsonError(w, 500, "Could not start session.")
		return
	}
	sessionCookie(w, r, token, 12*3600)
	respond(w, 200, map[string]bool{"ok": true})
}
func parseAvailabilityTime(value string) (time.Time, bool) {
	for _, layout := range []string{"15:04", "3 PM", "3:04 PM", "3PM", "3:04PM"} {
		if t, err := time.Parse(layout, strings.ToUpper(strings.TrimSpace(value))); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
func formatAvailabilityTime(value string) string {
	if t, ok := parseAvailabilityTime(value); ok {
		return t.Format("3:04 PM")
	}
	return "—"
}
func completeness(c Scorecard) (string, []string) {
	c = normalize(c)
	missing := []string{}
	required := []struct{ v, label string }{{c.FirstName, "first name"}, {c.LastName, "last name"}, {c.Phone, "phone"}, {c.Location, "location"}, {c.PayBand, "pay band"}, {c.PayRate, "pay rate"}}
	for _, x := range required {
		if x.v == "" {
			missing = append(missing, x.label)
		}
	}
	if c.Location != "" && c.Location != "Southroads" && c.Location != "Utica" {
		missing = append(missing, "valid location")
	}
	digits := regexp.MustCompile(`\D`).ReplaceAllString(c.Phone, "")
	if c.Phone != "" && len(digits) != 10 {
		missing = append(missing, "10-digit phone number")
	}
	if c.PayRate != "" {
		n, e := strconv.ParseFloat(strings.TrimPrefix(c.PayRate, "$"), 64)
		if e != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			missing = append(missing, "valid pay rate")
		}
	}
	availableDays := 0
	for _, d := range days {
		a, reviewed := c.Availability[d]
		if !reviewed {
			continue
		}
		if a.Status == "unavailable" {
			continue
		}
		availableDays++
		start, startOK := parseAvailabilityTime(a.Start)
		end, endOK := parseAvailabilityTime(a.End)
		startOK = startOK && start.Minute()%30 == 0
		endOK = endOK && end.Minute()%30 == 0
		if !startOK {
			missing = append(missing, d+" start time")
		}
		if !endOK {
			missing = append(missing, d+" end time")
		}
		if startOK && endOK && !end.After(start) {
			missing = append(missing, d+" end time after start")
		}
	}
	if availableDays == 0 {
		missing = append(missing, "at least one available day")
	}
	candidateReady := len(missing) == 0
	faceReady := interviewMissing(c.Interviews["face_to_face"], "face to face", "face_to_face", &missing)
	finalReady := interviewMissing(c.Interviews["final"], "final interview", "final", &missing)
	switch {
	case !candidateReady:
		return "New", missing
	case !faceReady:
		return "Awaiting face to face", missing
	case !finalReady:
		return "Awaiting final interview", missing
	default:
		return "Ready to export", missing
	}
}
func interviewMissing(x Interview, label, interviewStage string, missing *[]string) bool {
	before := len(*missing)
	for _, v := range []struct{ value, name string }{{x.Date, "date"}, {x.Interviewer, "interviewer"}, {x.Recommendation, "recommendation"}, {x.Comments, "comments"}} {
		if v.value == "" {
			*missing = append(*missing, label+" "+v.name)
		}
	}
	if x.Date != "" {
		if _, err := time.Parse("2006-01-02", x.Date); err != nil {
			*missing = append(*missing, label+" valid date")
		}
	}
	validRecommendation := (interviewStage == "face_to_face" && (x.Recommendation == "Move to Final Interview" || x.Recommendation == "Do not Hire")) || (interviewStage == "final" && (x.Recommendation == "Hire" || x.Recommendation == "Do not Hire"))
	if x.Recommendation != "" && !validRecommendation {
		*missing = append(*missing, label+" valid recommendation")
	}
	for _, comp := range competencies {
		a := x.Answers[comp.Key]
		if !strings.Contains("|A|B|C|D|F|", "|"+a.Score+"|") || a.Score == "" {
			*missing = append(*missing, label+" "+comp.Name+" score")
		}
		if a.Comments == "" {
			*missing = append(*missing, label+" "+comp.Name+" comments")
		}
	}
	return len(*missing) == before
}
func interviewFormComplete(x Interview, stage string) bool {
	validRecommendation := stage == "face_to_face" && (x.Recommendation == "Move to Final Interview" || x.Recommendation == "Do not Hire") || stage == "final" && (x.Recommendation == "Hire" || x.Recommendation == "Do not Hire")
	if !validRecommendation || x.Comments == "" {
		return false
	}
	for _, comp := range competencies {
		a := x.Answers[comp.Key]
		if !strings.Contains("|A|B|C|D|F|", "|"+a.Score+"|") || a.Score == "" || a.Comments == "" {
			return false
		}
	}
	return true
}
func getCard(id int64) (Scorecard, int, error) {
	var raw string
	var rev int
	err := db.QueryRow(`SELECT data,revision FROM app_scorecards WHERE id=?`, id).Scan(&raw, &rev)
	var c Scorecard
	if err == nil {
		err = json.Unmarshal([]byte(raw), &c)
	}
	return c, rev, err
}
func isPassed(c Scorecard) bool {
	c = normalize(c)
	return c.Interviews["face_to_face"].Recommendation == "Do not Hire" || c.Interviews["final"].Recommendation == "Do not Hire"
}
func cardPayload(id int64, c Scorecard, rev int, state string) any {
	stage, missing := completeness(c)
	return map[string]any{"id": id, "card": c, "revision": rev, "stage": stage, "missing": missing, "state": state}
}
func parseID(path string) (int64, string, bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/api/scorecards/"), "/")
	if len(parts) > 2 {
		return 0, "", false
	}
	id, e := strconv.ParseInt(parts[0], 10, 64)
	if e != nil || id < 1 {
		return 0, "", false
	}
	if len(parts) == 1 {
		return id, "", true
	}
	return id, parts[1], true
}
func manageUser(w http.ResponseWriter, r *http.Request, path string) {
	reset := r.Method == "PUT" && strings.HasSuffix(path, "/password")
	if reset {
		path = strings.TrimSuffix(path, "/password")
	} else if r.Method != "DELETE" {
		jsonError(w, 404, "Not found.")
		return
	}
	id, err := strconv.ParseInt(path, 10, 64)
	if err != nil || id < 1 {
		jsonError(w, 404, "Account not found.")
		return
	}
	var hash []byte
	var password string
	if reset {
		password, err = randomPassword()
		if err != nil {
			jsonError(w, 500, "Could not reset password.")
			return
		}
		hash, err = bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			jsonError(w, 500, "Could not reset password.")
			return
		}
	}
	tx, err := db.Begin()
	if err != nil {
		jsonError(w, 500, "Could not update account.")
		return
	}
	defer tx.Rollback()
	if reset {
		result, err := tx.Exec(`UPDATE app_users SET password_hash=? WHERE id=? AND role='user'`, hash, id)
		if err != nil {
			jsonError(w, 500, "Could not reset password.")
			return
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			jsonError(w, 404, "Account not found.")
			return
		}
	} else {
		var role string
		if err := tx.QueryRow(`SELECT role FROM app_users WHERE id=?`, id).Scan(&role); err != nil || role != "user" {
			jsonError(w, 404, "Account not found.")
			return
		}
		if _, err := tx.Exec(`UPDATE app_scorecards SET updated_by=NULL WHERE updated_by=?`, id); err != nil {
			jsonError(w, 500, "Could not remove account.")
			return
		}
	}
	if _, err := tx.Exec(`DELETE FROM app_sessions WHERE user_id=?`, id); err != nil {
		jsonError(w, 500, "Could not update sessions.")
		return
	}
	if !reset {
		if _, err := tx.Exec(`DELETE FROM app_users WHERE id=? AND role='user'`, id); err != nil {
			jsonError(w, 500, "Could not remove account.")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		jsonError(w, 500, "Could not update account.")
		return
	}
	if reset {
		respond(w, 200, map[string]any{"password": password})
	} else {
		respond(w, 200, map[string]bool{"ok": true})
	}
}

func appAPI(w http.ResponseWriter, r *http.Request) {
	if db == nil {
		jsonError(w, 503, "Database unavailable.")
		return
	}
	p := r.URL.Path
	if p == "/api/login" && r.Method == "POST" {
		login(w, r)
		return
	}
	uid, username, role, csrf, ok := currentUser(r)
	if !ok {
		jsonError(w, 401, "Please sign in.")
		return
	}
	if r.Method != "GET" && r.Header.Get("X-CSRF-Token") != csrf {
		jsonError(w, 403, "Invalid session token.")
		return
	}
	switch {
	case p == "/api/backup" && r.Method == "GET" && role == "admin":
		exportBackup(w)
	case p == "/api/backup" && r.Method == "POST" && role == "admin":
		importBackup(w, r)
	case p == "/api/me" && r.Method == "GET":
		var firstName, lastName string
		if e := loadProfile(uid, &firstName, &lastName); e != nil {
			jsonError(w, 500, "Could not load profile.")
			return
		}
		respond(w, 200, map[string]any{"username": username, "role": role, "csrf": csrf, "first_name": firstName, "last_name": lastName})
	case p == "/api/me" && r.Method == "PUT":
		var v struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		firstName, lastName := trim(v.FirstName, 60), trim(v.LastName, 60)
		if firstName == "" || lastName == "" {
			jsonError(w, 400, "First name and last name are required.")
			return
		}
		if e := saveProfile(uid, firstName, lastName); e != nil {
			jsonError(w, 500, "Could not save profile.")
			return
		}
		respond(w, 200, map[string]string{"first_name": firstName, "last_name": lastName})
	case p == "/api/logout" && r.Method == "POST":
		if c, e := r.Cookie("scoreable_session"); e == nil {
			_, _ = db.Exec(`DELETE FROM app_sessions WHERE token_hash=?`, tokenHash(c.Value))
			_, _ = db.Exec(`DELETE FROM admin_sessions WHERE token_hash=?`, tokenHash(c.Value))
		}
		sessionCookie(w, r, "", -1)
		respond(w, 200, map[string]bool{"ok": true})
	case p == "/api/users" && r.Method == "GET" && role == "admin":
		var af, al string
		if e := loadProfile(0, &af, &al); e != nil {
			jsonError(w, 500, "Could not load admin profile.")
			return
		}
		rows, e := db.Query(`SELECT id,username,role,first_name,last_name FROM app_users ORDER BY username`)
		if e != nil {
			jsonError(w, 500, "Could not list users.")
			return
		}
		defer rows.Close()
		users := []any{}
		users = append(users, map[string]any{"id": 0, "username": adminName, "role": "admin", "first_name": af, "last_name": al})
		for rows.Next() {
			var id int64
			var em, rl, firstName, lastName string
			if rows.Scan(&id, &em, &rl, &firstName, &lastName) == nil {
				users = append(users, map[string]any{"id": id, "username": em, "role": rl, "first_name": firstName, "last_name": lastName})
			}
		}
		respond(w, 200, users)
	case p == "/api/users" && r.Method == "POST" && role == "admin":
		var v struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		firstName, lastName := trim(v.FirstName, 60), trim(v.LastName, 60)
		if firstName == "" || lastName == "" {
			jsonError(w, 400, "First name and last name are required.")
			return
		}
		id, username, password, e := createGeneratedUser(firstName, lastName)
		if e != nil {
			jsonError(w, 500, "Could not create user.")
			return
		}
		respond(w, 201, map[string]any{"id": id, "username": username, "password": password, "first_name": firstName, "last_name": lastName})
	case strings.HasPrefix(p, "/api/users/") && role == "admin" && (r.Method == "PUT" || r.Method == "DELETE"):
		manageUser(w, r, strings.TrimPrefix(p, "/api/users/"))
	case p == "/api/scorecards" && r.Method == "GET":
		rows, e := db.Query(`SELECT id,data,revision,updated_at,state FROM app_scorecards ORDER BY updated_at DESC`)
		if e != nil {
			jsonError(w, 500, "Could not load queue.")
			return
		}
		defer rows.Close()
		out := []any{}
		for rows.Next() {
			var id int64
			var raw, updated, state string
			var rev int
			if rows.Scan(&id, &raw, &rev, &updated, &state) != nil {
				continue
			}
			var c Scorecard
			if json.Unmarshal([]byte(raw), &c) != nil {
				continue
			}
			stage, missing := completeness(c)
			out = append(out, map[string]any{"id": id, "name": c.CandidateName, "stage": stage, "state": state, "missing_count": len(missing), "updated_at": updated, "revision": rev})
		}
		respond(w, 200, out)
	case p == "/api/scorecards" && r.Method == "POST":
		c := blank()
		for _, day := range days {
			c.Availability[day] = Availability{Status: "unavailable"}
		}
		raw, _ := json.Marshal(c)
		result, e := db.Exec(`INSERT INTO app_scorecards(data,updated_at,updated_by) VALUES(?,?,?)`, string(raw), now(), nullableUser(uid))
		if e != nil {
			jsonError(w, 500, "Could not create scorecard.")
			return
		}
		id, _ := result.LastInsertId()
		respond(w, 201, cardPayload(id, c, 1, "active"))
	case strings.HasPrefix(p, "/api/scorecards/"):
		id, action, valid := parseID(p)
		if !valid {
			jsonError(w, 404, "Not found.")
			return
		}
		cardAPI(w, r, uid, id, action)
	default:
		jsonError(w, 404, "Not found.")
	}
}
func cardAPI(w http.ResponseWriter, r *http.Request, uid, id int64, action string) {
	c, rev, e := getCard(id)
	if e != nil {
		jsonError(w, 404, "Scorecard not found.")
		return
	}
	var state string
	if e = db.QueryRow(`SELECT state FROM app_scorecards WHERE id=?`, id).Scan(&state); e != nil {
		jsonError(w, 404, "Scorecard not found.")
		return
	}
	switch {
	case action == "" && r.Method == "GET":
		respond(w, 200, cardPayload(id, c, rev, state))
	case action == "" && r.Method == "PUT":
		if state != "active" {
			jsonError(w, 409, "Only active scorecards can be edited.")
			return
		}
		var v struct {
			Card           Scorecard `json:"card"`
			Revision       int       `json:"revision"`
			TimezoneOffset int       `json:"timezone_offset"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		if v.Revision != rev {
			respond(w, 409, cardPayload(id, c, rev, state))
			return
		}
		if v.TimezoneOffset < -840 || v.TimezoneOffset > 840 {
			jsonError(w, 400, "Invalid timezone offset.")
			return
		}
		updated := normalize(v.Card)
		for _, stage := range []string{"face_to_face", "final"} {
			previous := c.Interviews[stage]
			interview := updated.Interviews[stage]
			interview.Date, interview.Interviewer = previous.Date, previous.Interviewer
			if interviewFormComplete(interview, stage) && (!interviewFormComplete(previous, stage) || previous.Date == "" || previous.Interviewer == "") {
				var firstName, lastName string
				if e := loadProfile(uid, &firstName, &lastName); e != nil {
					jsonError(w, 500, "Could not load profile.")
					return
				}
				if firstName == "" || lastName == "" {
					jsonError(w, 422, "Add your first and last name in Settings before completing an interview.")
					return
				}
				interview.Interviewer = firstName + " " + lastName
				interview.Date = time.Now().UTC().Add(-time.Duration(v.TimezoneOffset) * time.Minute).Format("2006-01-02")
			}
			updated.Interviews[stage] = interview
		}
		c = updated
		nextState := "active"
		if isPassed(c) {
			nextState = "passed"
		}
		raw, _ := json.Marshal(c)
		result, e := db.Exec(`UPDATE app_scorecards SET data=?,revision=revision+1,updated_at=?,updated_by=?,state=?,export_token=NULL,export_revision=NULL WHERE id=? AND revision=? AND state='active'`, string(raw), now(), nullableUser(uid), nextState, id, rev)
		if e != nil {
			jsonError(w, 500, "Could not save scorecard.")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			latest, r2, _ := getCard(id)
			_ = db.QueryRow(`SELECT state FROM app_scorecards WHERE id=?`, id).Scan(&state)
			respond(w, 409, cardPayload(id, latest, r2, state))
			return
		}
		respond(w, 200, cardPayload(id, c, rev+1, nextState))
	case action == "" && r.Method == "DELETE":
		var v struct {
			Revision int `json:"revision"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		if v.Revision != rev {
			jsonError(w, 409, "This scorecard changed. Refresh the queue before deleting it.")
			return
		}
		if state == "graveyard" {
			jsonError(w, 409, "Use permanent delete in the graveyard.")
			return
		}
		result, e := db.Exec(`UPDATE app_scorecards SET state='graveyard',updated_at=?,export_token=NULL,export_revision=NULL WHERE id=? AND revision=? AND state=?`, now(), id, rev, state)
		if e != nil {
			jsonError(w, 500, "Could not delete scorecard.")
			return
		}
		if deleted, _ := result.RowsAffected(); deleted == 0 {
			jsonError(w, 409, "This scorecard changed. Refresh the queue before deleting it.")
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
	case action == "resurrect" && r.Method == "POST":
		if state != "passed" {
			jsonError(w, 409, "Only passed candidates can be resurrected.")
			return
		}
		var v struct {
			Revision int `json:"revision"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		if v.Revision != rev {
			jsonError(w, 409, "This scorecard changed. Refresh the queue and try again.")
			return
		}
		for _, stage := range []string{"face_to_face", "final"} {
			interview := c.Interviews[stage]
			if strings.EqualFold(interview.Recommendation, "Do not Hire") {
				interview.Recommendation = ""
				c.Interviews[stage] = interview
			}
		}
		raw, _ := json.Marshal(c)
		result, e := db.Exec(`UPDATE app_scorecards SET data=?,state='active',revision=revision+1,updated_at=?,updated_by=?,export_token=NULL,export_revision=NULL WHERE id=? AND revision=? AND state='passed'`, string(raw), now(), nullableUser(uid), id, rev)
		if e != nil {
			jsonError(w, 500, "Could not resurrect candidate.")
			return
		}
		if n, _ := result.RowsAffected(); n == 0 {
			jsonError(w, 409, "This scorecard changed. Refresh the queue and try again.")
			return
		}
		respond(w, 200, cardPayload(id, c, rev+1, "active"))
	case action == "permanent-delete" && r.Method == "POST":
		if state != "graveyard" {
			jsonError(w, 409, "Only graveyard scorecards can be permanently deleted.")
			return
		}
		var v struct {
			Revision int `json:"revision"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		result, e := db.Exec(`DELETE FROM app_scorecards WHERE id=? AND revision=? AND state='graveyard'`, id, v.Revision)
		if e != nil {
			jsonError(w, 500, "Could not delete scorecard.")
			return
		}
		if n, _ := result.RowsAffected(); n == 0 {
			jsonError(w, 409, "Scorecard changed. Refresh and try again.")
			return
		}
		if _, e := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); e != nil {
			log.Printf("checkpoint after scorecard deletion: %v", e)
		}
		respond(w, 200, map[string]bool{"ok": true})
	case action == "export" && r.Method == "POST":
		if state == "graveyard" {
			jsonError(w, 409, "Scorecard is in the graveyard.")
			return
		}
		stage, missing := completeness(c)
		if len(missing) > 0 {
			respond(w, 422, map[string]any{"error": "Complete the scorecard before export.", "stage": stage, "missing": missing})
			return
		}
		file, e := pdf(c)
		if e != nil {
			jsonError(w, 500, "Could not generate PDF.")
			return
		}
		if state != "active" {
			sendPDF(w, file, exportFilename(c))
			return
		}
		token, e := randomToken()
		if e != nil {
			jsonError(w, 500, "Could not prepare export.")
			return
		}
		result, e := db.Exec(`UPDATE app_scorecards SET export_token=?,export_revision=? WHERE id=? AND revision=?`, tokenHash(token), rev, id, rev)
		if e != nil {
			jsonError(w, 500, "Could not prepare export.")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			jsonError(w, 409, "Scorecard changed. Review it and export again.")
			return
		}
		w.Header().Set("X-Export-Token", token)
		sendPDF(w, file, exportFilename(c))
	case action == "confirm-export" && r.Method == "POST":
		if state != "active" {
			jsonError(w, 409, "Scorecard already exported.")
			return
		}
		var v struct {
			Token string `json:"token"`
		}
		if !readJSON(w, r, &v) {
			return
		}
		if len(v.Token) != 64 {
			jsonError(w, 400, "Invalid export confirmation.")
			return
		}
		if isPassed(c) || normalize(c).Interviews["final"].Recommendation != "Hire" {
			jsonError(w, 409, "Only candidates marked Hire can move to Completed.")
			return
		}
		result, e := db.Exec(`UPDATE app_scorecards SET state='completed',updated_at=?,export_token=NULL,export_revision=NULL WHERE id=? AND state='active' AND export_token=? AND export_revision=revision`, now(), id, tokenHash(v.Token))
		if e != nil {
			jsonError(w, 500, "Could not complete export.")
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			jsonError(w, 409, "Scorecard changed or export was already confirmed. Download it again.")
			return
		}
		respond(w, 200, map[string]string{"state": "completed"})
	default:
		jsonError(w, 404, "Not found.")
	}
}
func dbPath() string {
	if s := os.Getenv("SCOREABLE_DB_PATH"); s != "" {
		return s
	}
	if _, err := os.Stat("/app/scoreable"); err == nil {
		return "/app/data/scoreable-current.sqlite"
	}
	return "data/scoreable-current.sqlite"
}
func appStart() error {
	return initDB(dbPath(), os.Getenv("ADMIN_USERNAME"), os.Getenv("ADMIN_PASSWORD"))
}
