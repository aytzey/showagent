package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestClaudeResumeSwitchesOnlyOnVerifiedMismatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell stub for claude auth status")
	}
	row, original := newClaudeTrimFixture(t)
	records := strings.ReplaceAll(`{"type":"session-owner","sessionId":"ID","organizationUuid":"old","accountUuid":"from","via":"login"}
{"type":"assistant","sessionId":"ID","uuid":"fragment","message":{"role":"assistant","content":[{"type":"thinking","signature":"discard"}]}}
{"type":"assistant","sessionId":"ID","uuid":"reply","parentUuid":"fragment","requestRef":"discard","message":{"role":"assistant","content":[{"type":"redacted_thinking","data":"discard"},{"type":"text","text":"answer"},{"type":"tool_use","id":"tool","input":{"n":9007199254740993}}]}}
{"type":"user","sessionId":"ID","parentUuid":"reply","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool","content":"result"}]}}
{"type":"system","subtype":"compact_boundary","compactMetadata":{"preservedSegment":{"headUuid":"fragment"}}}
{"type":"api-request-blob","message":{"role":"assistant","content":[{"type":"thinking","signature":"discard"},{"type":"text","text":"answer"}]}}
{"type":"api-request","tail":["discard"]}
{"type":"session-owner","sessionId":"ID","organizationUuid":"old","accountUuid":"from","via":"login"}
`, `"ID"`, `"`+row.ID+`"`)
	original = append(original, records...)
	if err := os.WriteFile(row.File, original, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := Transcript(row)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(`#!/bin/sh
[ "$*" = "auth status --json" ] || exit 1
printf '%s' "$TEST_CLAUDE_AUTH"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	auth := fmt.Sprintf(`{"loggedIn":true,"authMethod":"claude.ai","orgId":"new","projectsDirectory":%q}`, filepath.Join(defaultClaudeHome(), "projects"))
	t.Setenv("TEST_CLAUDE_AUTH", auth)
	config := filepath.Join(defaultClaudeHome(), ".claude.json")
	approved := `{"oauthAccount":{"accountUuid":"to","organizationUuid":"new"},"approvedAccountMoves":{"login:from:old>login:to:new":true}}`
	for _, prefs := range []string{"{}", strings.Replace(approved, ":true", ":false", 1),
		strings.Replace(approved, "from:", "someone:", 1), strings.Replace(approved, "to:", "other:", 1)} {
		writeFile(t, config, prefs)
		if err := prepareClaudeResume(row); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(row.File); err != nil || !bytes.Equal(data, original) {
			t.Fatal("changed session without approval for this account pair")
		}
	}
	writeFile(t, config, approved)
	for _, status := range []string{"invalid", "{}", strings.Replace(auth, "new", "old", 1),
		strings.Replace(auth, "true", "false", 1), strings.Replace(auth, "/projects", "/other", 1)} {
		t.Setenv("TEST_CLAUDE_AUTH", status)
		if err := prepareClaudeResume(row); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(row.File); err != nil || !bytes.Equal(data, original) {
			t.Fatalf("changed session for status %q", status)
		}
	}
	t.Setenv("TEST_CLAUDE_AUTH", auth)
	for range 2 {
		if err := prepareClaudeResume(row); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := filepath.Glob(row.File + ".showagent-*.bak")
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one backup, got %v, %v", backups, err)
	}
	if data, err := os.ReadFile(backups[0]); err != nil || !bytes.Equal(data, original) {
		t.Fatal("backup differs from original")
	}
	data, err := os.ReadFile(row.File)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"session-owner", "thinking", "api-request", "discard"} {
		if bytes.Contains(data, []byte(unwanted)) {
			t.Errorf("retained %q", unwanted)
		}
	}
	for _, want := range []string{`"uuid":"fragment"`, `"parentUuid":"fragment"`, `"headUuid":"fragment"`, "tool_result", "9007199254740993"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("lost %q", want)
		}
	}
	after, err := Transcript(row)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("changed visible transcript: %v", err)
	}
	if rows := discoverClaude(defaultClaudeHome()); len(rows) != 1 || rows[0].ID != row.ID {
		t.Fatalf("unexpected sessions: %v", rows)
	}
}

func TestClaudeOrganizationSwitchRejectsUnsafeHistory(t *testing.T) {
	row, original := newClaudeTrimFixture(t)
	source := claudeOwner{Type: "session-owner", SessionID: row.ID, OrganizationUUID: "old", AccountUUID: "from", Via: "login"}
	owner, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	original = append(original, append(owner, '\n')...)
	for _, extra := range []string{"{", `{"type":"user","sessionId":"different"}`, ""} {
		data := append(original, extra...)
		if err := os.WriteFile(row.File, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if extra == "" {
			writeFile(t, filepath.Join(defaultClaudeHome(), "sessions", "live.json"),
				fmt.Sprintf(`{"sessionId":%q,"pid":%d}`, row.ID, os.Getpid()))
		}
		if _, err := moveClaudeSession(row, source); err == nil {
			t.Fatal("accepted unsafe session")
		}
		if current, err := os.ReadFile(row.File); err != nil || !bytes.Equal(current, data) {
			t.Fatal("failed migration changed original")
		}
		if files, err := filepath.Glob(row.File + ".*"); err != nil || len(files) != 0 {
			t.Fatalf("failed migration left files: %v, %v", files, err)
		}
	}
}
