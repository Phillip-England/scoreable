package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testAdminPassword = "unit-test-only-password"

func TestLegacyAccountMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(`CREATE TABLE app_users (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL, role TEXT NOT NULL, created_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(`INSERT INTO app_users(email,password_hash,role,created_at) VALUES('editor@example.com','old-hash','user','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	old := db
	t.Cleanup(func() { db.Close(); db = old })
	if err = initDB(path, "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	var username string
	if err = db.QueryRow(`SELECT username FROM app_users WHERE role='user'`).Scan(&username); err != nil || username != "editor@example.com" {
		t.Fatalf("legacy user lost: %q %v", username, err)
	}
}

func TestPDFGeneration(t *testing.T) {
	c := blank()
	c.LastSection = "face_to_face"
	c.CandidateName = "Test Candidate"
	c.Phone = "555-0100"
	c.Availability["monday"] = Availability{Start: "16:00", End: "23:00"}
	face := c.Interviews["face_to_face"]
	face.Interviewer = "Test Interviewer"
	face.Answers["teamwork"] = Answer{"A", "Volunteers in her community."}
	c.Interviews["face_to_face"] = face
	raw, err := pdf(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatal("missing PDF header")
	}
	if bytes.Contains(raw, []byte("%SCOREABLE-DATA")) {
		t.Fatal("PDF contains a hidden scorecard payload")
	}
	if pages := bytes.Count(raw, []byte("<</Type /Page\n")); pages != 1 {
		t.Fatalf("scorecard must have one page: %d", pages)
	}
}
func TestPDFLongNotes(t *testing.T) {
	c := blank()
	face := c.Interviews["face_to_face"]
	face.Comments = strings.Repeat("Evidence from a demanding shift and how the candidate responded. ", 80)
	c.Interviews["face_to_face"] = face
	raw, err := pdf(c)
	if err != nil {
		t.Fatal(err)
	}
	if pages := bytes.Count(raw, []byte("<</Type /Page\n")); pages != 1 {
		t.Fatalf("scorecard must remain one page even with long notes: %d", pages)
	}
}
func TestAverageGradeOnPartialScorecard(t *testing.T) {
	c := blank()
	face := c.Interviews["face_to_face"]
	face.Answers["teamwork"] = Answer{Score: "A"}
	face.Answers["excellence"] = Answer{Score: "B"}
	c.Interviews["face_to_face"] = face
	got := normalize(c)
	if got.Interviews["face_to_face"].OverallScore != "A" || got.Interviews["final"].OverallScore != "" {
		t.Fatalf("unexpected partial grades: %#v", got.Interviews)
	}
	raw, err := pdf(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatal("partial scorecard PDF was not generated")
	}
}
func TestCombinedGradeUsesEveryInterviewScore(t *testing.T) {
	c := blank()
	face := c.Interviews["face_to_face"]
	face.Answers["teamwork"] = Answer{Score: "A"}
	c.Interviews["face_to_face"] = face
	final := c.Interviews["final"]
	for _, comp := range competencies {
		final.Answers[comp.Key] = Answer{Score: "B"}
	}
	c.Interviews["final"] = final
	grade, count, average := combinedGrade(c)
	if grade != "B" || count != 6 || average != 19.0/6.0 {
		t.Fatalf("pooled grade = %s, %.2f from %d scores, want B, 3.17 from 6", grade, average, count)
	}
}
func TestAvailabilityRules(t *testing.T) {
	c := blank()
	c.Availability["sunday"] = Availability{Start: "09:00", End: "17:00"}
	_, missing := completeness(c)
	if !strings.Contains(strings.Join(missing, ","), "at least one available day") {
		t.Fatalf("Sunday counted as availability: %v", missing)
	}
	if _, ok := normalize(c).Availability["sunday"]; ok {
		t.Fatal("Sunday retained in normalized scorecard")
	}
	c.Availability["monday"] = Availability{}
	_, missing = completeness(c)
	joined := strings.Join(missing, ",")
	if !strings.Contains(joined, "monday start time") || !strings.Contains(joined, "monday end time") {
		t.Fatalf("selected day without hours was accepted: %v", missing)
	}
	c.Availability["monday"] = Availability{Start: "09:30", End: "17:30"}
	_, missing = completeness(c)
	joined = strings.Join(missing, ",")
	if strings.Contains(joined, "availability") || strings.Contains(joined, "available day") || strings.Contains(joined, "monday start time") {
		t.Fatalf("one available day was not accepted: %v", missing)
	}
	c.Availability["monday"] = Availability{Start: "14:00", End: "13:30"}
	_, missing = completeness(c)
	if !strings.Contains(strings.Join(missing, ","), "monday end time after start") {
		t.Fatalf("end before start was accepted: %v", missing)
	}
	c.Availability["monday"] = Availability{Start: "09:30", End: "17:30"}
	for _, day := range days[1:] {
		c.Availability[day] = Availability{Status: "unavailable"}
	}
	_, missing = completeness(c)
	if strings.Contains(strings.Join(missing, ","), "availability") || strings.Contains(strings.Join(missing, ","), "start time") {
		t.Fatalf("fully reviewed week was rejected: %v", missing)
	}
	c.Availability["monday"] = Availability{Start: "09:15", End: "17:30", Status: "available"}
	_, missing = completeness(c)
	if !strings.Contains(strings.Join(missing, ","), "monday start time") {
		t.Fatalf("off-quarter time was accepted: %v", missing)
	}
	c.Availability["monday"] = Availability{Status: "unavailable"}
	_, missing = completeness(c)
	if !strings.Contains(strings.Join(missing, ","), "at least one available day") {
		t.Fatalf("fully unavailable week was accepted: %v", missing)
	}
	if got := formatAvailabilityTime("17:15"); got != "5:15 PM" {
		t.Fatalf("PDF time: %q", got)
	}
}
func TestLocationChoices(t *testing.T) {
	c := blank()
	c.Location = "Centralized"
	_, missing := completeness(c)
	if !strings.Contains(strings.Join(missing, ","), "valid location") {
		t.Fatal("retired location remains valid")
	}
}
func TestScorecardDataMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "availability.sqlite")
	previous := db
	t.Cleanup(func() { db.Close(); db = previous })
	if err := initDB(path, "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	c := blank()
	c.Availability["sunday"] = Availability{Start: "09:00", End: "17:00"}
	c.Location = "South Rhodes"
	raw, _ := json.Marshal(c)
	result, err := db.Exec(`INSERT INTO app_scorecards(data,revision,updated_at) VALUES(?,1,?)`, string(raw), now())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	onlyLocation := blank()
	onlyLocation.Location = "South Rhodes"
	raw, _ = json.Marshal(onlyLocation)
	locationResult, err := db.Exec(`INSERT INTO app_scorecards(data,revision,updated_at) VALUES(?,1,?)`, string(raw), now())
	if err != nil {
		t.Fatal(err)
	}
	locationID, _ := locationResult.LastInsertId()
	previouslyPassed := blank()
	face := previouslyPassed.Interviews["face_to_face"]
	face.Recommendation = "Do not Hire"
	previouslyPassed.Interviews["face_to_face"] = face
	raw, _ = json.Marshal(previouslyPassed)
	passedResult, err := db.Exec(`INSERT INTO app_scorecards(data,revision,updated_at) VALUES(?,1,?)`, string(raw), now())
	if err != nil {
		t.Fatal(err)
	}
	passedID, _ := passedResult.LastInsertId()
	db.Close()
	if err := initDB(path, "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	got, revision, err := getCard(id)
	if err != nil || revision != 2 {
		t.Fatalf("migration failed: revision %d, %v", revision, err)
	}
	if _, ok := got.Availability["sunday"]; ok {
		t.Fatal("Sunday still stored in SQLite")
	}
	if got.Location != "Southroads" {
		t.Fatalf("location spelling was not updated: %q", got.Location)
	}
	got, revision, err = getCard(locationID)
	if err != nil || revision != 2 || got.Location != "Southroads" {
		t.Fatalf("location-only migration failed: revision %d, location %q, %v", revision, got.Location, err)
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM app_scorecards WHERE id=?`, passedID).Scan(&state); err != nil || state != "passed" {
		t.Fatalf("existing Do Not Hire scorecard was not moved to Passed: %q, %v", state, err)
	}
}
func TestSplitCandidateFields(t *testing.T) {
	c := blank()
	c.FirstName, c.LastName = "Test", "Candidate"
	c.PhoneArea, c.PhonePrefix, c.PhoneLine = "315", "555", "0199"
	got := normalize(c)
	if got.CandidateName != "Test Candidate" || got.Phone != "(315) 555-0199" {
		t.Fatalf("candidate fields were not combined: %#v", got)
	}
	if filename := exportFilename(got); filename != "Test-Candidate.pdf" {
		t.Fatalf("unexpected filename: %s", filename)
	}
}
func TestHTTPWorkflow(t *testing.T) {
	old := db
	t.Cleanup(func() { db.Close(); db = old })
	if err := initDB(filepath.Join(t.TempDir(), "test.sqlite"), "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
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
	unauthorized := call("GET", "/api/scorecards", nil, nil, "")
	if unauthorized.Code != 401 {
		t.Fatalf("unauthorized status: %d", unauthorized.Code)
	}
	if unauthorized.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API responses must not be cached")
	}
	for _, path := range []string{"/.env", "/config/.env", "/data/scoreable-current.sqlite", "/previews/Test-Candidate.pdf"} {
		if out := call("GET", path, nil, nil, ""); out.Code != 404 {
			t.Fatalf("private file path %s returned %d", path, out.Code)
		}
	}
	login := call("POST", "/api/login", map[string]string{"username": "admin", "password": testAdminPassword}, nil, "")
	if login.Code != 200 {
		t.Fatalf("login: %s", login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	me := call("GET", "/api/me", nil, cookie, "")
	var identity struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &identity); err != nil || identity.CSRF == "" {
		t.Fatalf("me: %s %v", me.Body.String(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	usersRequest := httptest.NewRequest("GET", "/api/users", nil).WithContext(ctx)
	usersRequest.AddCookie(cookie)
	usersResponse := httptest.NewRecorder()
	serve(usersResponse, usersRequest)
	if usersResponse.Code != 200 || !strings.Contains(usersResponse.Body.String(), `"role":"admin"`) {
		t.Fatalf("admin account list after login: %d %s", usersResponse.Code, usersResponse.Body.String())
	}
	for _, endpoint := range []string{"/api/import", "/api/template"} {
		out := call("GET", endpoint, nil, cookie, "")
		if out.Code != 404 {
			t.Fatalf("retired endpoint %s is still available: %d", endpoint, out.Code)
		}
	}
	if out := call("POST", "/api/import", map[string]any{}, cookie, identity.CSRF); out.Code != 404 {
		t.Fatalf("PDF import is still available: %d", out.Code)
	}
	denied := call("POST", "/api/scorecards", map[string]any{}, cookie, "")
	if denied.Code != 403 {
		t.Fatalf("missing CSRF: %d", denied.Code)
	}
	if out := call("POST", "/api/users", map[string]string{"first_name": " ", "last_name": "Person"}, cookie, identity.CSRF); out.Code != 400 {
		t.Fatalf("accepted account without first name: %d", out.Code)
	}
	if profile := call("PUT", "/api/me", map[string]string{"first_name": "Admin", "last_name": "User"}, cookie, identity.CSRF); profile.Code != 200 {
		t.Fatalf("admin profile: %s", profile.Body.String())
	}
	user := call("POST", "/api/users", map[string]string{"first_name": "Editor", "last_name": "Person"}, cookie, identity.CSRF)
	if user.Code != 201 {
		t.Fatalf("user: %s", user.Body.String())
	}
	var credentials struct{ Username, Password string }
	if err := json.Unmarshal(user.Body.Bytes(), &credentials); err != nil || credentials.Username == "" || len(credentials.Password) != 64 {
		t.Fatalf("generated credentials: %s %v", user.Body.String(), err)
	}
	editorLogin := call("POST", "/api/login", map[string]string{"username": credentials.Username, "password": credentials.Password}, nil, "")
	if editorLogin.Code != 200 {
		t.Fatalf("editor login: %s", editorLogin.Body.String())
	}
	editorCookie := editorLogin.Result().Cookies()[0]
	editorMe := call("GET", "/api/me", nil, editorCookie, "")
	var editorIdentity struct {
		CSRF string `json:"csrf"`
	}
	if err := json.Unmarshal(editorMe.Body.Bytes(), &editorIdentity); err != nil {
		t.Fatal(err)
	}
	forbidden := call("POST", "/api/users", map[string]string{"username": "other", "password": "another-long-password"}, editorCookie, editorIdentity.CSRF)
	if forbidden.Code != 404 {
		t.Fatalf("editor created a user: %d", forbidden.Code)
	}
	created := call("POST", "/api/scorecards", map[string]any{}, cookie, identity.CSRF)
	if created.Code != 201 {
		t.Fatalf("create: %s", created.Body.String())
	}
	var item struct {
		ID       int64     `json:"id"`
		Revision int       `json:"revision"`
		Stage    string    `json:"stage"`
		Card     Scorecard `json:"card"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil || item.Stage != "New" {
		t.Fatalf("create data: %s %v", created.Body.String(), err)
	}
	for _, day := range days {
		if item.Card.Availability[day].Status != "unavailable" {
			t.Fatalf("new scorecard %s is not unavailable: %+v", day, item.Card.Availability[day])
		}
	}
	path := "/api/scorecards/" + strconv.FormatInt(item.ID, 10)
	incomplete := call("POST", path+"/export", map[string]any{}, cookie, identity.CSRF)
	if incomplete.Code != 422 || !strings.Contains(incomplete.Body.String(), "missing") {
		t.Fatalf("incomplete card exported: %d %s", incomplete.Code, incomplete.Body.String())
	}
	c := blank()
	c.FirstName = "Test"
	c.LastName = "Candidate"
	c.Phone = "3155550199"
	c.Location = "Utica"
	c.PayBand = "Band 2"
	c.PayRate = "$14.50"
	c.Availability["monday"] = Availability{Start: "9 AM", End: "5 PM"}
	for _, day := range days[1:] {
		c.Availability[day] = Availability{Status: "unavailable"}
	}
	for _, stage := range []string{"face_to_face", "final"} {
		iv := c.Interviews[stage]
		iv.Date = "2026-12-11"
		iv.Interviewer = "Editor"
		iv.Recommendation = "Hire"
		iv.Comments = "Strong candidate"
		for _, comp := range competencies {
			iv.Answers[comp.Key] = Answer{"A", "Clear example"}
		}
		c.Interviews[stage] = iv
	}
	c.Interviews["final"] = Interview{Date: "not-a-date", Interviewer: "Editor", Recommendation: "Hire", Comments: "Strong candidate", Answers: c.Interviews["final"].Answers}
	_, invalidFields := completeness(c)
	if !strings.Contains(strings.Join(invalidFields, ","), "final interview valid date") {
		t.Fatalf("invalid date passed completeness: %v", invalidFields)
	}
	final := c.Interviews["final"]
	final.Date = "2026-12-11"
	c.Interviews["final"] = final
	saved := call("PUT", path, map[string]any{"card": c, "revision": 1}, cookie, identity.CSRF)
	if saved.Code != 200 || !strings.Contains(saved.Body.String(), "Ready to export") {
		t.Fatalf("save: %s", saved.Body.String())
	}
	var savedPayload struct {
		Card Scorecard `json:"card"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &savedPayload); err != nil {
		t.Fatal(err)
	}
	for _, interviewStage := range []string{"face_to_face", "final"} {
		interview := savedPayload.Card.Interviews[interviewStage]
		if interview.Interviewer != "Admin User" || interview.Date != time.Now().UTC().Format("2006-01-02") {
			t.Fatalf("%s attribution was not stamped by server: %+v", interviewStage, interview)
		}
	}
	editorRead := call("GET", path, nil, editorCookie, "")
	if editorRead.Code != 200 {
		t.Fatalf("editor cannot read shared card: %d", editorRead.Code)
	}
	conflict := call("PUT", path, map[string]any{"card": c, "revision": 1}, cookie, identity.CSRF)
	if conflict.Code != 409 {
		t.Fatalf("conflict: %d", conflict.Code)
	}
	export := call("POST", path+"/export", map[string]any{}, cookie, identity.CSRF)
	if export.Code != 200 || !bytes.HasPrefix(export.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("export: %d %s", export.Code, export.Body.String())
	}
	token := export.Header().Get("X-Export-Token")
	if token == "" {
		t.Fatal("missing export token")
	}
	stillHere := call("GET", path, nil, cookie, "")
	if stillHere.Code != 200 {
		t.Fatal("export deleted before confirmation")
	}
	if listing := call("GET", "/api/scorecards", nil, cookie, ""); !strings.Contains(listing.Body.String(), `"state":"active"`) {
		t.Fatalf("Hire candidate left Candidates before export confirmation: %s", listing.Body.String())
	}
	confirm := call("POST", path+"/confirm-export", map[string]string{"token": token}, cookie, identity.CSRF)
	if confirm.Code != 200 {
		t.Fatalf("confirm: %s", confirm.Body.String())
	}
	retained := call("GET", path, nil, cookie, "")
	if retained.Code != 200 {
		t.Fatalf("completed scorecard missing: %d", retained.Code)
	}
	listing := call("GET", "/api/scorecards", nil, cookie, "")
	if !strings.Contains(listing.Body.String(), `"state":"completed"`) {
		t.Fatalf("completed scorecard not listed: %s", listing.Body.String())
	}
	if reexport := call("POST", path+"/export", map[string]any{}, cookie, identity.CSRF); reexport.Code != 200 || !bytes.HasPrefix(reexport.Body.Bytes(), []byte("%PDF-")) || reexport.Header().Get("X-Export-Token") != "" {
		t.Fatalf("completed scorecard cannot re-export: %d", reexport.Code)
	}
	if out := call("DELETE", path, map[string]int{"revision": 2}, cookie, identity.CSRF); out.Code != 200 {
		t.Fatalf("completed scorecard could not move to graveyard: %s", out.Body.String())
	}
	if out := call("POST", path+"/export", map[string]any{}, cookie, identity.CSRF); out.Code != 409 {
		t.Fatalf("graveyard scorecard exported: %d", out.Code)
	}
	passed := call("POST", "/api/scorecards", map[string]any{}, cookie, identity.CSRF)
	var passedItem struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(passed.Body.Bytes(), &passedItem); err != nil {
		t.Fatal(err)
	}
	passedPath := "/api/scorecards/" + strconv.FormatInt(passedItem.ID, 10)
	passedFinal := c.Interviews["final"]
	passedFinal.Recommendation = "Do not Hire"
	c.Interviews["final"] = passedFinal
	if out := call("PUT", passedPath, map[string]any{"card": c, "revision": 1}, cookie, identity.CSRF); out.Code != 200 || !strings.Contains(out.Body.String(), `"state":"passed"`) {
		t.Fatalf("Do Not Hire candidate did not move to Passed on save: %s", out.Body.String())
	}
	passedExport := call("POST", passedPath+"/export", map[string]any{}, cookie, identity.CSRF)
	if passedExport.Code != 200 || passedExport.Header().Get("X-Export-Token") != "" {
		t.Fatalf("passed re-export should not require confirmation: %s", passedExport.Body.String())
	}
	if out := call("POST", passedPath+"/confirm-export", map[string]string{"token": strings.Repeat("a", 64)}, cookie, identity.CSRF); out.Code != 409 {
		t.Fatalf("Passed candidate accepted export confirmation: %d", out.Code)
	}
	if out := call("POST", passedPath+"/resurrect", map[string]int{"revision": 1}, cookie, identity.CSRF); out.Code != 409 {
		t.Fatalf("stale resurrection accepted: %d", out.Code)
	}
	if out := call("POST", passedPath+"/resurrect", map[string]int{"revision": 2}, cookie, identity.CSRF); out.Code != 200 || !strings.Contains(out.Body.String(), `"state":"active"`) {
		t.Fatalf("Passed candidate did not return to Candidates: %s", out.Body.String())
	}
	var restoredRaw, restoredState string
	if err := db.QueryRow(`SELECT data,state FROM app_scorecards WHERE id=?`, passedItem.ID).Scan(&restoredRaw, &restoredState); err != nil {
		t.Fatal(err)
	}
	var restored Scorecard
	if err := json.Unmarshal([]byte(restoredRaw), &restored); err != nil || restoredState != "active" || isPassed(restored) {
		t.Fatalf("resurrected candidate retained passed status: %q, %v", restoredState, err)
	}
	if out := call("POST", passedPath+"/resurrect", map[string]int{"revision": 3}, cookie, identity.CSRF); out.Code != 409 {
		t.Fatalf("active candidate was resurrected again: %d", out.Code)
	}
	incompletePassed := call("POST", "/api/scorecards", map[string]any{}, cookie, identity.CSRF)
	var incompleteItem struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(incompletePassed.Body.Bytes(), &incompleteItem); err != nil {
		t.Fatal(err)
	}
	incompletePath := "/api/scorecards/" + strconv.FormatInt(incompleteItem.ID, 10)
	incompleteCard := blank()
	incompleteFace := incompleteCard.Interviews["face_to_face"]
	incompleteFace.Recommendation = "Do not Hire"
	incompleteCard.Interviews["face_to_face"] = incompleteFace
	if out := call("PUT", incompletePath, map[string]any{"card": incompleteCard, "revision": 1}, cookie, identity.CSRF); out.Code != 200 || !strings.Contains(out.Body.String(), `"state":"passed"`) {
		t.Fatalf("incomplete Do Not Hire candidate did not move to Passed: %s", out.Body.String())
	}
	if out := call("POST", incompletePath+"/export", map[string]any{}, cookie, identity.CSRF); out.Code != 422 {
		t.Fatalf("incomplete Passed scorecard exported: %d", out.Code)
	}
	if out := call("DELETE", incompletePath, map[string]int{"revision": 2}, cookie, identity.CSRF); out.Code != 200 {
		t.Fatalf("incomplete Passed scorecard did not move to Graveyard: %s", out.Body.String())
	}
	incompleteActive := call("POST", "/api/scorecards", map[string]any{}, cookie, identity.CSRF)
	var activeItem struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(incompleteActive.Body.Bytes(), &activeItem); err != nil {
		t.Fatal(err)
	}
	activePath := "/api/scorecards/" + strconv.FormatInt(activeItem.ID, 10)
	if out := call("DELETE", activePath, map[string]int{"revision": 1}, cookie, identity.CSRF); out.Code != 200 {
		t.Fatalf("incomplete active scorecard did not move to Graveyard: %s", out.Body.String())
	}
	var graveyardState string
	if err := db.QueryRow(`SELECT state FROM app_scorecards WHERE id=?`, activeItem.ID).Scan(&graveyardState); err != nil || graveyardState != "graveyard" {
		t.Fatalf("incomplete active scorecard state = %q, %v", graveyardState, err)
	}
	passedFinal.Recommendation = "Hire"
	c.Interviews["final"] = passedFinal
	second := call("POST", "/api/scorecards", map[string]any{}, cookie, identity.CSRF)
	var secondItem struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &secondItem); err != nil {
		t.Fatal(err)
	}
	secondPath := "/api/scorecards/" + strconv.FormatInt(secondItem.ID, 10)
	if out := call("PUT", secondPath, map[string]any{"card": c, "revision": 1}, cookie, identity.CSRF); out.Code != 200 {
		t.Fatalf("second save: %s", out.Body.String())
	}
	secondExport := call("POST", secondPath+"/export", map[string]any{}, cookie, identity.CSRF)
	if secondExport.Code != 200 {
		t.Fatalf("second export: %s", secondExport.Body.String())
	}
	c.PayBand = "Band 3"
	if out := call("PUT", secondPath, map[string]any{"card": c, "revision": 2}, editorCookie, editorIdentity.CSRF); out.Code != 200 {
		t.Fatalf("shared edit: %s", out.Body.String())
	}
	stale := call("POST", secondPath+"/confirm-export", map[string]string{"token": secondExport.Header().Get("X-Export-Token")}, cookie, identity.CSRF)
	if stale.Code != 409 {
		t.Fatalf("stale export deleted edited card: %d", stale.Code)
	}
	if out := call("DELETE", secondPath, map[string]int{"revision": 2}, cookie, identity.CSRF); out.Code != 409 {
		t.Fatalf("stale delete removed edited card: %d", out.Code)
	}
	if out := call("DELETE", secondPath, map[string]int{"revision": 3}, cookie, ""); out.Code != 403 {
		t.Fatalf("delete without CSRF: %d", out.Code)
	}
	if out := call("DELETE", secondPath, map[string]int{"revision": 3}, editorCookie, editorIdentity.CSRF); out.Code != 200 {
		t.Fatalf("delete scorecard: %s", out.Body.String())
	}
	if out := call("GET", secondPath, nil, cookie, ""); out.Code != 200 {
		t.Fatalf("graveyard scorecard missing: %d", out.Code)
	}
	if out := call("POST", secondPath+"/permanent-delete", map[string]int{"revision": 3}, editorCookie, editorIdentity.CSRF); out.Code != 200 {
		t.Fatalf("permanent delete: %s", out.Body.String())
	}
	if out := call("GET", secondPath, nil, cookie, ""); out.Code != 404 {
		t.Fatalf("permanently deleted scorecard remained: %d", out.Code)
	}
}

func TestAdminAccountManagement(t *testing.T) {
	old := db
	t.Cleanup(func() { db.Close(); db = old })
	if err := initDB(filepath.Join(t.TempDir(), "accounts.sqlite"), "admin", testAdminPassword); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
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
	login := func(username, password string) (*http.Cookie, string, int) {
		out := call("POST", "/api/login", map[string]string{"username": username, "password": password}, nil, "")
		if out.Code != 200 {
			return nil, "", out.Code
		}
		cookie := out.Result().Cookies()[0]
		me := call("GET", "/api/me", nil, cookie, "")
		var identity struct {
			CSRF string `json:"csrf"`
		}
		if err := json.Unmarshal(me.Body.Bytes(), &identity); err != nil {
			t.Fatal(err)
		}
		return cookie, identity.CSRF, out.Code
	}
	adminCookie, adminCSRF, code := login("admin", testAdminPassword)
	if code != 200 {
		t.Fatal("admin login failed")
	}
	created := call("POST", "/api/users", map[string]string{"first_name": "Editor", "last_name": "Person"}, adminCookie, adminCSRF)
	if created.Code != 201 {
		t.Fatalf("create editor: %s", created.Body.String())
	}
	var credentials struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &credentials); err != nil || !usernamePattern.MatchString(credentials.Username) || len(credentials.Password) != 64 {
		t.Fatalf("generated credentials: %s %v", created.Body.String(), err)
	}
	seen := map[string]bool{strings.ToLower(credentials.Username): true}
	for range 3 {
		another := call("POST", "/api/users", map[string]string{"first_name": "Another", "last_name": "Person"}, adminCookie, adminCSRF)
		var next struct{ Username, Password string }
		if err := json.Unmarshal(another.Body.Bytes(), &next); another.Code != 201 || err != nil || seen[strings.ToLower(next.Username)] || len(next.Password) != 64 {
			t.Fatalf("generated account was not unique: %d %s %v", another.Code, another.Body.String(), err)
		}
		seen[strings.ToLower(next.Username)] = true
	}
	var adminID, editorID int64
	adminID = 0
	if err := db.QueryRow(`SELECT id FROM app_users WHERE username=?`, credentials.Username).Scan(&editorID); err != nil || editorID != credentials.ID {
		t.Fatal(err)
	}
	userPath := "/api/users/" + strconv.FormatInt(editorID, 10)
	adminPath := "/api/users/" + strconv.FormatInt(adminID, 10)
	editorCookie, editorCSRF, code := login(credentials.Username, credentials.Password)
	if code != 200 {
		t.Fatal("editor login failed")
	}
	if out := call("PUT", userPath+"/password", nil, editorCookie, editorCSRF); out.Code != 404 {
		t.Fatalf("editor reset account: %d", out.Code)
	}
	if out := call("DELETE", userPath, nil, editorCookie, editorCSRF); out.Code != 404 {
		t.Fatalf("editor deleted account: %d", out.Code)
	}
	if out := call("PUT", adminPath+"/password", nil, adminCookie, adminCSRF); out.Code != 404 {
		t.Fatalf("bootstrap admin password changed: %d", out.Code)
	}
	if out := call("DELETE", adminPath, nil, adminCookie, adminCSRF); out.Code != 404 {
		t.Fatalf("bootstrap admin deleted: %d", out.Code)
	}
	if out := call("PUT", userPath+"/password", nil, adminCookie, ""); out.Code != 403 {
		t.Fatalf("reset without CSRF: %d", out.Code)
	}
	reset := call("PUT", userPath+"/password", nil, adminCookie, adminCSRF)
	if reset.Code != 200 {
		t.Fatalf("reset: %s", reset.Body.String())
	}
	var newCredentials struct {
		Password string `json:"password"`
	}
	if err := json.Unmarshal(reset.Body.Bytes(), &newCredentials); err != nil || len(newCredentials.Password) != 64 || newCredentials.Password == credentials.Password {
		t.Fatalf("reset credentials: %s %v", reset.Body.String(), err)
	}
	if out := call("GET", "/api/me", nil, editorCookie, ""); out.Code != 401 {
		t.Fatalf("old session survived reset: %d", out.Code)
	}
	if _, _, code := login(credentials.Username, credentials.Password); code == 200 {
		t.Fatal("old password survived reset")
	}
	editorCookie, editorCSRF, code = login(credentials.Username, newCredentials.Password)
	if code != 200 {
		t.Fatal("new password did not work")
	}
	card := call("POST", "/api/scorecards", map[string]any{}, editorCookie, editorCSRF)
	if card.Code != 201 {
		t.Fatalf("editor scorecard: %s", card.Body.String())
	}
	var item struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(card.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	deleted := call("DELETE", userPath, nil, adminCookie, adminCSRF)
	if deleted.Code != 200 {
		t.Fatalf("delete: %s", deleted.Body.String())
	}
	if out := call("GET", "/api/me", nil, editorCookie, ""); out.Code != 401 {
		t.Fatalf("session survived deletion: %d", out.Code)
	}
	if _, _, code := login(credentials.Username, newCredentials.Password); code == 200 {
		t.Fatal("deleted account can log in")
	}
	if out := call("GET", "/api/scorecards/"+strconv.FormatInt(item.ID, 10), nil, adminCookie, ""); out.Code != 200 {
		t.Fatalf("scorecard lost with deleted account: %d", out.Code)
	}
	var updatedBy sql.NullInt64
	if err := db.QueryRow(`SELECT updated_by FROM app_scorecards WHERE id=?`, item.ID).Scan(&updatedBy); err != nil || updatedBy.Valid {
		t.Fatalf("deleted account reference remained: %v %v", updatedBy, err)
	}
}
