package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/jung-kurt/gofpdf"
)

//go:embed public/*
var public embed.FS

type Availability struct {
	Start  string `json:"start"`
	End    string `json:"end"`
	Status string `json:"status,omitempty"`
}
type Answer struct {
	Score    string `json:"score"`
	Comments string `json:"comments"`
}
type Interview struct {
	Date           string            `json:"date"`
	Interviewer    string            `json:"interviewer"`
	OverallScore   string            `json:"overall_score"`
	Recommendation string            `json:"recommendation"`
	Comments       string            `json:"comments"`
	Answers        map[string]Answer `json:"answers"`
}
type Scorecard struct {
	Version       int                     `json:"version"`
	CandidateName string                  `json:"candidate_name"`
	FirstName     string                  `json:"first_name"`
	LastName      string                  `json:"last_name"`
	Phone         string                  `json:"phone"`
	PhoneArea     string                  `json:"phone_area"`
	PhonePrefix   string                  `json:"phone_prefix"`
	PhoneLine     string                  `json:"phone_line"`
	Location      string                  `json:"location"`
	PayBand       string                  `json:"pay_band"`
	PayRate       string                  `json:"pay_rate"`
	LastSection   string                  `json:"last_section,omitempty"`
	Availability  map[string]Availability `json:"availability"`
	Interviews    map[string]Interview    `json:"interviews"`
}
type Competency struct{ Key, Name, Description string }

var competencies = []Competency{
	{"values_others", "Values Others", "Demonstrates genuine care for others. Makes eye contact, smiles, encourages others, and communicates respectfully through conflict."},
	{"teamwork", "Teamwork", "Helps others win. Looks for ways to serve, asks for help when needed, and supports the team."},
	{"excellence", "Excellence (Do Your Best)", "Gives their best regardless of outcome. Perseveres through challenges and encourages others to do their best."},
	{"brand_ambassador", "Brand Ambassador", "Shows integrity and represents themselves and their organizations positively. Speaks respectfully about previous relationships."},
	{"growth_mindset", "Growth Mindset", "Shows initiative and future ambition. Receives feedback and looks for opportunities to improve."},
}
var days = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

func blank() Scorecard {
	return Scorecard{Version: 1, Availability: map[string]Availability{}, Interviews: map[string]Interview{
		"face_to_face": {Answers: map[string]Answer{}}, "final": {Answers: map[string]Answer{}},
	}}
}
func trim(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
func averageGrade(answers map[string]Answer) string {
	points := map[string]int{"A": 4, "B": 3, "C": 2, "D": 1, "F": 0}
	total, count := 0, 0
	for _, comp := range competencies {
		if value, ok := points[answers[comp.Key].Score]; ok {
			total += value
			count++
		}
	}
	if count == 0 {
		return ""
	}
	grades := []string{"F", "D", "C", "B", "A"}
	return grades[(2*total+count)/(2*count)]
}
func combinedGrade(c Scorecard) (string, int, float64) {
	points := map[string]int{"A": 4, "B": 3, "C": 2, "D": 1, "F": 0}
	total, count := 0, 0
	for _, stage := range []string{"face_to_face", "final"} {
		for _, comp := range competencies {
			if value, ok := points[c.Interviews[stage].Answers[comp.Key].Score]; ok {
				total += value
				count++
			}
		}
	}
	if count == 0 {
		return "", 0, 0
	}
	grades := []string{"F", "D", "C", "B", "A"}
	return grades[(2*total+count)/(2*count)], count, float64(total) / float64(count)
}
func normalize(c Scorecard) Scorecard {
	c.Version = 1
	c.CandidateName = trim(c.CandidateName, 120)
	c.FirstName = trim(c.FirstName, 60)
	c.LastName = trim(c.LastName, 60)
	if c.FirstName != "" || c.LastName != "" {
		c.CandidateName = trim(strings.TrimSpace(c.FirstName+" "+c.LastName), 120)
	}
	c.Phone = trim(c.Phone, 80)
	c.PhoneArea = trim(c.PhoneArea, 3)
	c.PhonePrefix = trim(c.PhonePrefix, 3)
	c.PhoneLine = trim(c.PhoneLine, 4)
	if c.PhoneArea != "" || c.PhonePrefix != "" || c.PhoneLine != "" {
		parts := []string{}
		for _, part := range []string{c.PhoneArea, c.PhonePrefix, c.PhoneLine} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		c.Phone = strings.Join(parts, "-")
		if len(c.PhoneArea) == 3 && len(c.PhonePrefix) == 3 && len(c.PhoneLine) == 4 {
			c.Phone = fmt.Sprintf("(%s) %s-%s", c.PhoneArea, c.PhonePrefix, c.PhoneLine)
		}
	}
	c.Location = trim(c.Location, 120)
	if c.Location == "South Rhodes" {
		c.Location = "Southroads"
	}
	c.PayBand = trim(c.PayBand, 120)
	c.PayRate = trim(c.PayRate, 80)
	switch c.LastSection {
	case "candidate", "availability", "face_to_face", "final":
	default:
		c.LastSection = ""
	}
	av := map[string]Availability{}
	for _, d := range days {
		if v, ok := c.Availability[d]; ok {
			if v.Status == "unavailable" {
				av[d] = Availability{Status: "unavailable"}
			} else {
				av[d] = Availability{Start: trim(v.Start, 20), End: trim(v.End, 20), Status: "available"}
			}
		}
	}
	c.Availability = av
	iv := map[string]Interview{}
	for _, stage := range []string{"face_to_face", "final"} {
		x := c.Interviews[stage]
		x.Date = trim(x.Date, 40)
		x.Interviewer = trim(x.Interviewer, 120)
		x.Recommendation = trim(x.Recommendation, 80)
		if x.Recommendation == "Do not hire" {
			x.Recommendation = "Do not Hire"
		}
		if stage == "face_to_face" && x.Recommendation == "Hire" {
			x.Recommendation = "Move to Final Interview"
		}
		x.Comments = trim(x.Comments, 6000)
		answers := map[string]Answer{}
		for _, comp := range competencies {
			a := x.Answers[comp.Key]
			answers[comp.Key] = Answer{trim(a.Score, 40), trim(a.Comments, 3000)}
		}
		x.Answers = answers
		x.OverallScore = averageGrade(answers)
		iv[stage] = x
	}
	c.Interviews = iv
	return c
}
func pdfText(s string) string {
	s = strings.NewReplacer("\u2018", "'", "\u2019", "'", "\u201c", "\"", "\u201d", "\"", "\u2013", "-", "\u2014", "-", "\u2022", "-").Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else {
			b.WriteRune('?')
		}
	}
	return b.String()
}
func pdf(c Scorecard) ([]byte, error) {
	c = normalize(c)
	c = normalize(c)
	p := gofpdf.New("P", "mm", "Letter", "")
	p.SetMargins(14, 14, 14)
	p.SetAutoPageBreak(false, 0)
	p.SetTitle("Team Member Scorecard", false)
	p.SetAuthor("Scoreable", false)
	p.AddPage()
	const left, width = 14.0, 188.0
	ink := [3]int{37, 39, 42}
	muted := [3]int{94, 100, 104}
	accent := [3]int{150, 53, 65}
	lineColor := [3]int{219, 222, 223}
	setText := func(color [3]int) { p.SetTextColor(color[0], color[1], color[2]) }
	fit := func(s string, max float64) string {
		s = strings.Join(strings.Fields(pdfText(s)), " ")
		if s == "" {
			return "-"
		}
		if p.GetStringWidth(s) <= max {
			return s
		}
		r := []rune(s)
		for len(r) > 0 && p.GetStringWidth(string(r)+"...") > max {
			r = r[:len(r)-1]
		}
		return string(r) + "..."
	}
	write := func(x, y, w, h float64, s string, size float64, bold bool, color [3]int, align string) {
		style := ""
		if bold {
			style = "B"
		}
		p.SetFont("Helvetica", style, size)
		setText(color)
		p.SetXY(x, y)
		p.CellFormat(w, h, fit(s, w-1), "", 0, align, false, 0, "")
	}
	rule := func(y float64) {
		p.SetDrawColor(lineColor[0], lineColor[1], lineColor[2])
		p.SetLineWidth(.25)
		p.Line(left, y, left+width, y)
	}
	label := func(x, y, w float64, value string) {
		write(x, y, w, 4, strings.ToUpper(value), 7, true, muted, "L")
	}
	preview := func(x, y, w float64, value string, size float64, color [3]int, maxLines int, lineHeight float64) {
		value = strings.TrimSpace(pdfText(value))
		if value == "" {
			value = "-"
		}
		p.SetFont("Helvetica", "", size)
		lines := p.SplitLines([]byte(value), w-1)
		for i := 0; i < len(lines) && i < maxLines; i++ {
			part := string(lines[i])
			if i == maxLines-1 && len(lines) > maxLines {
				part += "..."
			}
			write(x, y+float64(i)*lineHeight, w, lineHeight, part, size, false, color, "L")
		}
	}

	// A single printable page: identity, availability, interview decisions, and evidence.
	p.SetFillColor(accent[0], accent[1], accent[2])
	p.Rect(left, 14, 2.5, 11, "F")
	write(21, 14, 110, 6, "SCOREABLE", 10, true, ink, "L")
	write(21, 20, 110, 5, "TEAM MEMBER SCORECARD", 7, false, muted, "L")
	finalGrade, gradeCount, gradeAverage := combinedGrade(c)
	write(150, 14, 52, 4, "FINAL GRADE", 7, true, muted, "R")
	write(176, 17.5, 26, 10, finalGrade, 20, true, accent, "R")
	write(150, 25, 52, 4, fmt.Sprintf("%.1f / 4 FROM %d GRADES", gradeAverage, gradeCount), 6.5, false, muted, "R")
	rule(29)
	label(left, 34, width, "Candidate")
	p.SetFont("Helvetica", "B", 21)
	if p.GetStringWidth(pdfText(c.CandidateName)) <= width-1 {
		write(left, 40, width, 12, c.CandidateName, 21, true, ink, "L")
	} else {
		size := 14.0
		p.SetFont("Helvetica", "B", size)
		lines := p.SplitLines([]byte(pdfText(c.CandidateName)), width-1)
		if len(lines) > 2 {
			size = 11
			p.SetFont("Helvetica", "B", size)
			lines = p.SplitLines([]byte(pdfText(c.CandidateName)), width-1)
		}
		for i := 0; i < len(lines) && i < 2; i++ {
			write(left, 40+float64(i)*6, width, 6, string(lines[i]), size, true, ink, "L")
		}
	}
	p.SetFillColor(247, 248, 248)
	p.RoundedRect(left, 54, width, 20, 2, "1234", "F")
	for i, item := range []struct{ label, value string }{{"Phone", c.Phone}, {"Location", c.Location}, {"Pay band", c.PayBand}, {"Pay rate / hour", c.PayRate}} {
		x := left + 4 + float64(i)*46
		label(x, 58, 43, item.label)
		write(x, 64, 43, 7, item.value, 9.5, false, ink, "L")
	}

	write(left, 77, width, 6, "Weekly availability", 11, true, ink, "L")
	for i, day := range days {
		x := left + float64(i%3)*62.7
		y := 84 + float64(i/3)*10
		label(x, y, 60, day)
		value := "Not reviewed"
		color := muted
		if hours, ok := c.Availability[day]; ok {
			if hours.Status == "unavailable" {
				value = "Unavailable"
			} else {
				value = formatAvailabilityTime(hours.Start) + " - " + formatAvailabilityTime(hours.End)
				color = ink
			}
		}
		write(x, y+4, 60, 5, value, 8.3, false, color, "L")
	}
	rule(104)

	write(left, 108, width, 7, "Interview decisions", 12, true, ink, "L")
	for i, stage := range []string{"face_to_face", "final"} {
		x := left + float64(i)*95
		v := c.Interviews[stage]
		title := "Face to face"
		if i == 1 {
			title = "Final interview"
		}
		write(x, 118, 69, 6, title, 10, true, ink, "L")
		write(x+72, 116, 17, 10, v.OverallScore, 17, true, accent, "R")
		write(x, 125, 89, 5, v.Date+"  /  "+v.Interviewer, 8, false, muted, "L")
		write(x, 131, 89, 5, v.Recommendation, 8.5, true, ink, "L")
		label(x, 138, 89, "Interviewer notes")
		preview(x, 144, 88, v.Comments, 8, muted, 5, 3.6)
	}
	rule(163)

	write(left, 167, width, 7, "Core team member competencies", 12, true, ink, "L")
	label(left, 177, 50, "Competency")
	label(74, 177, 54, "Face to face")
	label(137, 177, 65, "Final interview")
	rule(183)
	for i, comp := range competencies {
		y := 184 + float64(i)*16
		if i > 0 {
			rule(y)
		}
		preview(left, y+2, 51, comp.Name, 8.6, ink, 2, 4)
		face := c.Interviews["face_to_face"].Answers[comp.Key]
		final := c.Interviews["final"].Answers[comp.Key]
		write(73, y+1, 8, 7, face.Score, 10, true, accent, "L")
		preview(82, y+1.3, 45, face.Comments, 7.5, muted, 3, 4.3)
		write(136, y+1, 8, 7, final.Score, 10, true, accent, "L")
		preview(145, y+1.3, 55, final.Comments, 7.5, muted, 3, 4.3)
	}
	rule(264)
	write(left, 267, 170, 5, "Note excerpts are shortened to keep this scorecard on one page.", 6.8, false, muted, "L")
	write(185, 267, 17, 5, "1 / 1", 7, true, accent, "R")

	var out bytes.Buffer
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func jsonError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := http.NewRequest("GET", origin, nil)
	return err == nil && u.URL.Host == r.Host
}
func serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	defer func() {
		if v := recover(); v != nil {
			log.Printf("request error: %v", v)
			jsonError(w, 500, "Unexpected server error.")
		}
	}()
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") {
		w.Header().Set("Cache-Control", "no-store")
	}
	if !strings.HasPrefix(path, "/api/") {
		if r.Method != "GET" && r.Method != "HEAD" {
			jsonError(w, 405, "Method not allowed.")
			return
		}
		if path == "/" {
			path = "/index.html"
		}
		if path != "/index.html" && path != "/app.js" && path != "/style.css" {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, public, "public"+path)
		return
	}
	if r.Method != "GET" && !sameOrigin(r) {
		jsonError(w, 403, "Invalid origin.")
		return
	}
	appAPI(w, r)
}
func exportFilename(c Scorecard) string {
	slug := func(s string) string {
		s = regexp.MustCompile(`[^A-Za-z0-9.]+`).ReplaceAllString(trim(s, 60), "-")
		return strings.Trim(s, "-.")
	}
	parts := []string{}
	for _, value := range []string{c.CandidateName, c.PayBand, strings.TrimPrefix(c.PayRate, "$")} {
		if part := slug(value); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return "blank-scorecard.pdf"
	}
	return strings.Join(parts, "-") + ".pdf"
}
func sendPDF(w http.ResponseWriter, raw []byte, name string) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(raw)
}
func main() {
	if err := appStart(); err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		log.Fatal("Invalid APP_PORT")
	}
	host := os.Getenv("APP_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	log.Printf("Scoreable running at http://localhost:%s/", port)
	log.Fatal(http.ListenAndServe(net.JoinHostPort(host, port), http.HandlerFunc(serve)))
}
