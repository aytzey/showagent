package session

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var nativeLookupID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

// LookupExact resolves unambiguous native ids without building the session
// list. Callers still use discovery for latest, nonstandard names and misses.
func LookupExact(id string) (Row, bool) {
	var rows []Row
	if len(id) == 36 && sessionIDPattern.MatchString(id) {
		for _, target := range codexScanTargets(defaultCodexHome()) {
			paths := sessionPaths(target.Path, func(path string) bool {
				return strings.Contains(filepath.Base(path), id) &&
					((filepath.Ext(path) == ".jsonl" && sessionIDFromPath(path) == id) || codexRevisionThreadID(path) == id)
			})
			handoffOnly := filepath.Base(target.Path) == "multica-sessions"
			revision := ""
			if !handoffOnly {
				for _, path := range paths {
					if codexIsRevisionPath(path) && path > revision {
						revision = path
					}
				}
			}
			if revision != "" {
				if row, ok := lookupCodexRevision(id, revision); ok {
					rows = append(rows, row)
				}
				continue
			}
			for _, path := range paths {
				if filepath.Ext(path) != ".jsonl" {
					continue
				}
				if row, ok := parseCodex(path); ok && row.ID == id {
					row.HandoffOnly = handoffOnly
					rows = append(rows, row)
				}
			}
		}

		projects := filepath.Join(defaultClaudeHome(), "projects")
		dirs, _ := os.ReadDir(projects)
		for _, dir := range dirs {
			if !dir.IsDir() || dir.Name() == "subagents" {
				continue
			}
			path := filepath.Join(projects, dir.Name(), id+".jsonl")
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				if row, ok := parseClaude(path); ok && row.ID == id {
					rows = append(rows, row)
				}
			}
		}
		piPaths := sessionPaths(defaultPiSessionRoot(), func(path string) bool {
			return filepath.Ext(path) == ".jsonl" && sessionIDFromPath(path) == id
		})
		rows = appendLookupRows(rows, id, piPaths, parsePi)
		rows = append(rows, discoverGeminiMatching(defaultGeminiHome(), id)...)
		rows = append(rows, discoverAntigravityMatching(defaultAntigravityHome(), id)...)
	} else if nativeLookupID.MatchString(id) {
		switch {
		case strings.HasPrefix(id, "session_") && JCodeAvailable():
			paths := sessionPaths(filepath.Join(defaultJCodeHome(), "sessions"), func(path string) bool {
				return filepath.Base(path) == id+".json"
			})
			rows = appendLookupRows(rows, id, paths, parseJCode)
		case strings.HasPrefix(id, "ses_"):
			for _, mimo := range []bool{false, true} {
				if row, ok := lookupOpenCode(opencodeProvider{mimo: mimo}, id); ok {
					rows = append(rows, row)
				}
			}
		}
	}
	if nativeLookupID.MatchString(id) {
		path := filepath.Join(angelXProvider{}.sessions(), id+".json")
		if row, ok := parseAngelX(path); ok {
			rows = append(rows, row)
		}
	}
	if len(rows) != 1 {
		return Row{}, false
	}
	return rows[0], true
}

func lookupCodexRevision(id, fallback string) (Row, bool) {
	ctx, cancel := importContext(context.Background())
	defer cancel()
	if client, err := startCodexHistoryClient(ctx, ""); err == nil {
		defer client.close()
		if thread, err := readCodexNativeThread(ctx, client, id); err == nil {
			if entry, ok := cachedCodexRevision(ctx, client, id, thread, nil); ok {
				return entry.Row, true
			}
		}
	}
	row, ok := codexRevisionRow(codexRevisionFile(fallback))
	row.FirstUser, row.LastUser = "", ""
	return row, ok && row.ID == id
}

func appendLookupRows(rows []Row, id string, paths []string, parse func(string) (Row, bool)) []Row {
	for _, path := range paths {
		if row, ok := parse(path); ok && row.ID == id {
			rows = append(rows, row)
		}
	}
	return rows
}

func lookupOpenCode(p opencodeProvider, id string) (Row, bool) {
	if !ProviderCommandAvailable(p.Name()) || !p.databaseExists() {
		return Row{}, false
	}
	ctx := context.Background()
	if !p.mimo {
		major, err := openCodeMajorVersion(ctx, "")
		if err != nil {
			return Row{}, false
		}
		if major == 2 {
			var native openCode2Session
			if err := openCode2Read(ctx, "/api/session/"+url.PathEscape(id), &native); err != nil ||
				native.ID != id || native.ParentID != "" || native.Time.Archived != 0 {
				return Row{}, false
			}
			entry := opencodeSessionEntry{
				ID: id, Directory: native.Location.Directory, Title: native.Title,
				Created: native.Time.Created, Updated: native.Time.Updated,
			}
			entry.FirstUser, err = openCode2UserPreview(ctx, id, "asc")
			if err == nil {
				entry.LastUser, err = openCode2UserPreview(ctx, id, "desc")
			}
			if err != nil {
				return Row{}, false
			}
			return p.sessionRow(entry)
		}
	}

	// LookupExact only passes ASCII native ids, so the SQL literal is safe.
	query := func(base string) string {
		return strings.TrimSuffix(base, " ORDER BY s.time_updated DESC") + " AND s.id = '" + id + "'"
	}
	output, err := runOpenCodeCLIContext(ctx, p.CommandName(), "", "db", "--format", "json", query(p.sessionQuery()))
	if err != nil && p.mimo {
		output, err = runOpenCodeCLIContext(ctx, p.CommandName(), "", "db", "--format", "json", query(opencodeSessionQuery))
	}
	var entries []opencodeSessionEntry
	if err != nil || decodeOpenCodeJSON(output, &entries) != nil || len(entries) != 1 || entries[0].ID != id {
		return Row{}, false
	}
	return p.sessionRow(entries[0])
}
