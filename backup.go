package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxBackupBytes = 50 << 20

type backupUser struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	CreatedAt    string `json:"created_at"`
}
type backupCard struct {
	ID        int64           `json:"id"`
	Data      json.RawMessage `json:"data"`
	Revision  int             `json:"revision"`
	UpdatedAt string          `json:"updated_at"`
	UpdatedBy *int64          `json:"updated_by"`
	State     string          `json:"state"`
}
type backupFile struct {
	Format         string       `json:"format"`
	Version        int          `json:"version"`
	AdminFirstName string       `json:"admin_first_name"`
	AdminLastName  string       `json:"admin_last_name"`
	Users          []backupUser `json:"users"`
	Scorecards     []backupCard `json:"scorecards"`
}

func exportBackup(w http.ResponseWriter) {
	tx, err := db.Begin()
	if err != nil {
		jsonError(w, 500, "Could not prepare backup.")
		return
	}
	defer tx.Rollback()
	b := backupFile{Format: "scoreable-backup", Version: 1, Users: []backupUser{}, Scorecards: []backupCard{}}
	if err = tx.QueryRow(`SELECT first_name,last_name FROM admin_profile WHERE id=1`).Scan(&b.AdminFirstName, &b.AdminLastName); err != nil {
		jsonError(w, 500, "Could not read admin profile.")
		return
	}
	rows, err := tx.Query(`SELECT id,username,password_hash,first_name,last_name,created_at FROM app_users WHERE role='user' ORDER BY id`)
	if err != nil {
		jsonError(w, 500, "Could not read accounts.")
		return
	}
	for rows.Next() {
		var u backupUser
		if err = rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.FirstName, &u.LastName, &u.CreatedAt); err != nil {
			break
		}
		b.Users = append(b.Users, u)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		jsonError(w, 500, "Could not read accounts.")
		return
	}
	rows, err = tx.Query(`SELECT id,data,revision,updated_at,updated_by,state FROM app_scorecards ORDER BY id`)
	if err != nil {
		jsonError(w, 500, "Could not read scorecards.")
		return
	}
	for rows.Next() {
		var c backupCard
		var raw string
		if err = rows.Scan(&c.ID, &raw, &c.Revision, &c.UpdatedAt, &c.UpdatedBy, &c.State); err != nil {
			break
		}
		c.Data = json.RawMessage(raw)
		b.Scorecards = append(b.Scorecards, c)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		jsonError(w, 500, "Could not read scorecards.")
		return
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil || len(raw) > maxBackupBytes {
		jsonError(w, 500, "Backup is too large or invalid.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="scoreable-backup.json"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(raw)
}
func validateBackup(b backupFile) error {
	if b.Format != "scoreable-backup" || b.Version != 1 {
		return errors.New("Unsupported backup format.")
	}
	ids := map[int64]bool{}
	names := map[string]bool{}
	for _, u := range b.Users {
		name := strings.ToLower(u.Username)
		if u.ID <= 0 || ids[u.ID] || !usernamePattern.MatchString(u.Username) || name == adminName || names[name] || !strings.HasPrefix(u.PasswordHash, "$2") || len(u.PasswordHash) > 100 {
			return errors.New("Invalid account in backup.")
		}
		ids[u.ID] = true
		names[name] = true
	}
	cardIDs := map[int64]bool{}
	for _, c := range b.Scorecards {
		if c.ID <= 0 || cardIDs[c.ID] || c.Revision < 1 || c.UpdatedAt == "" || (c.State != "active" && c.State != "passed" && c.State != "completed" && c.State != "graveyard") || (c.UpdatedBy != nil && !ids[*c.UpdatedBy]) {
			return errors.New("Invalid scorecard in backup.")
		}
		var card Scorecard
		if json.Unmarshal(c.Data, &card) != nil || card.Version != 1 {
			return errors.New("Invalid scorecard data in backup.")
		}
		cardIDs[c.ID] = true
	}
	return nil
}
func importBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupBytes)
	defer r.Body.Close()
	var b backupFile
	d := json.NewDecoder(r.Body)
	if d.Decode(&b) != nil || d.Decode(new(any)) != io.EOF {
		jsonError(w, 400, "Invalid or oversized backup file.")
		return
	}
	if err := validateBackup(b); err != nil {
		jsonError(w, 400, err.Error())
		return
	}
	tx, err := db.Begin()
	if err != nil {
		jsonError(w, 500, "Could not restore backup.")
		return
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM app_sessions`, `DELETE FROM app_scorecards`, `DELETE FROM app_users`, `DELETE FROM admin_profile`} {
		if _, err = tx.Exec(q); err != nil {
			jsonError(w, 500, "Could not restore backup.")
			return
		}
	}
	if _, err = tx.Exec(`INSERT INTO admin_profile(id,first_name,last_name) VALUES(1,?,?)`, b.AdminFirstName, b.AdminLastName); err != nil {
		jsonError(w, 500, "Could not restore backup.")
		return
	}
	for _, u := range b.Users {
		if _, err = tx.Exec(`INSERT INTO app_users(id,username,password_hash,role,first_name,last_name,created_at) VALUES(?,?,?,'user',?,?,?)`, u.ID, u.Username, u.PasswordHash, u.FirstName, u.LastName, u.CreatedAt); err != nil {
			jsonError(w, 500, "Could not restore backup.")
			return
		}
	}
	for _, c := range b.Scorecards {
		if _, err = tx.Exec(`INSERT INTO app_scorecards(id,data,revision,updated_at,updated_by,state) VALUES(?,?,?,?,?,?)`, c.ID, string(c.Data), c.Revision, c.UpdatedAt, c.UpdatedBy, c.State); err != nil {
			jsonError(w, 500, "Could not restore backup.")
			return
		}
	}
	if err = tx.Commit(); err != nil {
		jsonError(w, 500, "Could not restore backup.")
		return
	}
	respond(w, 200, map[string]any{"ok": true, "users": len(b.Users), "scorecards": len(b.Scorecards)})
}
