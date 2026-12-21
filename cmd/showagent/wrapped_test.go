package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/aytzey/showagent/internal/session"
)

func TestWrappedOnlyExportsAggregateCounts(t *testing.T) {
	setFixtureHomes(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, arg := range []string{"2026", "2026", "--demo"} {
		code, out, stderr := runCLI(t, "wrapped", arg)
		if code != 0 || stderr != "" || !strings.Contains(out, "file:///") {
			t.Fatalf("wrapped %q: %d, %q, %q", arg, code, out, stderr)
		}
	}
	files, err := filepath.Glob("showagent-wrapped-*.html")
	if err != nil || len(files) != 3 {
		t.Fatalf("expected a separate report per run: %v, %v", files, err)
	}
	samples := 0
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("expected private report: %v, %v", info, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		page := string(data)
		for _, private := range []string{codexID, claudeID, "/work/", "first codex", "last claude", ".jsonl", "ZgotmplZ"} {
			if strings.Contains(page, private) {
				t.Fatalf("unexpected content %q in report", private)
			}
		}
		_, svg, found := strings.Cut(page, "<svg ")
		svg, _, end := strings.Cut(svg, "</svg>")
		var card struct {
			Description string `xml:"desc"`
		}
		if !found || !end || xml.Unmarshal([]byte("<svg "+svg+"</svg>"), &card) != nil {
			t.Fatal("invalid SVG card")
		}
		if strings.Contains(page, "Sample skyline") {
			samples++
			if !strings.Contains(card.Description, "1079 sessions") {
				t.Fatal("demo included local data")
			}
		} else if !strings.Contains(card.Description, "2 sessions across 2 workspaces") ||
			!strings.Contains(card.Description, "Jun 2.") || !strings.Contains(card.Description, "Codex 1. Claude 1.") {
			t.Fatalf("incorrect counts: %q", card.Description)
		}
	}
	if samples != 1 {
		t.Fatalf("expected one sample, got %d", samples)
	}
}

func TestWrappedCountsLocalMonthsAndUniqueKnownWorkspaces(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	rows := []session.Row{
		{Provider: session.ProviderCodex, CWD: "/work", LastAt: at.UTC()},
		{Provider: session.ProviderCodex, CWD: "/old", LastAt: at.Add(-time.Second)},
		{Provider: session.ProviderClaude, CWD: "/work", LastAt: at.AddDate(0, 11, 0)},
		{Provider: session.ProviderClaude, CWD: "(unknown cwd)", LastAt: at},
		{Provider: session.ProviderClaude, CWD: "/undated"},
	}
	r := summarizeYear(rows, 2026)
	r.layout()
	if r.Sessions != 3 || r.Workspaces != 1 || r.Months[0].Total != 2 || r.Months[11].Total != 1 ||
		r.Agents[0].Name != "Claude" || len(r.Months[0].Bands) != 2 || len(r.Months[1].Bands) != 0 {
		t.Fatalf("unexpected report: %+v", r)
	}
}

func TestWrappedRejectsBadInputAndEmptyYears(t *testing.T) {
	setFixtureHomes(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"-1"}, {"26"}, {"--html"}, {"2026", "--demo"}} {
		if code, _, _ := runCLI(t, append([]string{"wrapped"}, args...)...); code != 2 {
			t.Errorf("wrapped %v returned %d", args, code)
		}
	}
	if code, _, err := runCLI(t, "wrapped", "2025"); code != 1 || !strings.Contains(err, "--demo") {
		t.Fatalf("unexpected empty year: %d, %s", code, err)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatalf("empty or invalid report wrote files: %v, %v", files, err)
	}
}
