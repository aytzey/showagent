package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/aytzey/showagent/internal/session"
)

//go:embed wrapped.html
var wrappedHTML string

type agentYear struct {
	X, Y   int
	Name   string
	Color  string
	Months [12]int
	Total  int
}

// Keep raw rows and all workspace identifiers out of the template.
type wrappedYear struct {
	Year, Sessions, Workspaces int
	Sample                     bool
	Agents                     []agentYear
	Months                     [12]tower
}

type tower struct {
	Name        string
	X, Y, Total int
	Bands       []windowBand
}

type windowBand struct {
	Color     string
	Y, Height int
}

func summarizeYear(rows []session.Row, year int) wrappedYear {
	counts := make(map[session.Provider][12]int)
	workspaces := make(map[string]bool)
	for _, row := range rows {
		at := row.LastAt.Local()
		if row.LastAt.IsZero() || at.Year() != year {
			continue
		}
		monthly := counts[row.Provider]
		monthly[at.Month()-1]++
		counts[row.Provider] = monthly
		if row.CWD != "" && row.CWD != "(unknown cwd)" {
			workspaces[row.CWD] = true
		}
	}
	report := wrappedYear{Year: year, Workspaces: len(workspaces)}
	for _, provider := range session.ProviderOrder() {
		if months, ok := counts[provider]; ok {
			report.Agents = append(report.Agents, agentYear{Name: session.DisplayName(provider), Months: months})
		}
	}
	return report
}

func sampleYear() wrappedYear {
	return wrappedYear{Year: 2026, Sample: true, Workspaces: 34, Agents: []agentYear{
		{Name: "Codex", Months: [12]int{19, 25, 44, 30, 51, 35, 21, 42, 64, 40, 56, 76}},
		{Name: "Claude", Months: [12]int{12, 33, 28, 18, 35, 27, 19, 28, 40, 28, 39, 44}},
		{Name: "Gemini", Months: [12]int{0, 8, 12, 6, 13, 11, 8, 17, 24, 12, 16, 13}},
		{Name: "OpenCode", Months: [12]int{0, 0, 0, 0, 0, 5, 4, 13, 17, 9, 15, 22}},
	}}
}

func (r *wrappedYear) layout() {
	colors := []string{"#ffce73", "#fc859c", "#79e1cc", "#b49aff", "#89c5ff", "#ecf6a4", "#ff945a", "#efa2ff", "#e7e3ff"}
	peak := 0
	for i, agent := range r.Agents {
		for j, n := range agent.Months {
			r.Agents[i].Total += n
			r.Sessions += n
			r.Months[j].Total += n
			peak = max(peak, r.Months[j].Total)
		}
	}
	slices.SortStableFunc(r.Agents, func(a, b agentYear) int { return b.Total - a.Total })
	for i := range r.Agents {
		r.Agents[i].Color = colors[i%len(colors)]
		r.Agents[i].X = 56 + i%5*1100/min(len(r.Agents), 5)
		r.Agents[i].Y = 642
		if len(r.Agents) > 5 {
			r.Agents[i].Y = 619 + (i/5)*41
		}
	}
	for i := range r.Months {
		m := &r.Months[i]
		m.Name = time.Month(i + 1).String()[:3]
		m.X = 59 + i*92
		if m.Total == 0 {
			continue
		}
		// Keep quiet months visible even when one month dominates the year.
		height := 15 + int(math.Round(247*math.Sqrt(float64(m.Total)/float64(peak))))
		m.Y = 544
		sum := 0
		for _, a := range r.Agents {
			sum += a.Months[i]
			// Round cumulative heights so the stack always reaches its own roof.
			y := 544 - (sum*height+m.Total/2)/m.Total
			if y < m.Y {
				m.Bands = append(m.Bands, windowBand{a.Color, y, m.Y - y})
				m.Y = y
			}
		}
	}
}

func runWrapped(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		return usageError(stderr, "wrapped takes a year or --demo")
	}
	var report wrappedYear
	if len(args) == 1 && args[0] == "--demo" {
		report = sampleYear()
	} else {
		year := time.Now().Year()
		if len(args) == 1 {
			n, err := strconv.Atoi(args[0])
			if err != nil || len(args[0]) != 4 || n < 1000 {
				return usageError(stderr, "wrapped needs a four-digit year or --demo")
			}
			year = n
		}
		report = summarizeYear(session.Discover(), year)
		if len(report.Agents) == 0 {
			_, _ = fmt.Fprintf(stderr, "showagent: no sessions last updated in %d. Try a different year or 'showagent wrapped --demo'.\n", year)
			return 1
		}
	}
	report.layout()
	path, err := saveWrapped(report)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "showagent: saving wrapped report: %v\n", err)
		return 1
	}
	if report.Sample {
		_, _ = fmt.Fprint(stdout, "Sample · ")
	}
	_, _ = fmt.Fprintf(stdout, "%d · Sessions %d · Workspaces %d · Agents %d\nOpen in your browser to save PNG or SVG\n%s\n",
		report.Year, report.Sessions, report.Workspaces, len(report.Agents), path)
	return 0
}

func saveWrapped(report wrappedYear) (string, error) {
	page, err := template.New("wrapped").Funcs(template.FuncMap{
		"mod": func(i, n int) int { return i % n },
	}).Parse(wrappedHTML)
	if err != nil {
		return "", err
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, fmt.Sprintf("showagent-wrapped-%d-*.html", report.Year))
	if err != nil {
		return "", err
	}
	err = page.Execute(file, report)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	path := filepath.ToSlash(file.Name())
	if path[0] != '/' {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String(), nil
}
