package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDiscoverFindsCodexAndClaudeSessions(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	claudeHome := filepath.Join(root, "claude")
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("JCODE_HOME", filepath.Join(root, "empty-jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("MIMOCODE_HOME", filepath.Join(root, "empty-mimocode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(root, "empty-pi"))
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")

	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "06", "01", "rollout-2026-06-01T12-00-00-aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb.jsonl"), `
{"timestamp":"2026-06-01T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/work/codex"}}
{"timestamp":"2026-06-01T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"first codex message"}]}}
{"timestamp":"2026-06-01T09:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}
{"timestamp":"2026-06-01T09:03:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"last codex message password secret"}]}}
`)

	writeFile(t, filepath.Join(claudeHome, "projects", "-work-claude", "cccccccc-1111-2222-3333-dddddddddddd.jsonl"), `
{"type":"user","message":{"role":"user","content":"first claude message"},"uuid":"1","timestamp":"2026-06-02T10:00:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"ok"}]},"uuid":"2","timestamp":"2026-06-02T10:01:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"last claude message"}]},"uuid":"3","timestamp":"2026-06-02T10:02:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
`)

	rows := Discover()
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	if rows[0].Provider != ProviderClaude {
		t.Fatalf("newest row provider = %s, want claude", rows[0].Provider)
	}
	if rows[0].FirstUser != "first claude message" || rows[0].LastUser != "last claude message" {
		t.Fatalf("unexpected claude messages: %#v", rows[0])
	}
	if rows[1].Provider != ProviderCodex {
		t.Fatalf("second row provider = %s, want codex", rows[1].Provider)
	}
	if rows[1].FirstUser != "first codex message" {
		t.Fatalf("unexpected first codex message: %q", rows[1].FirstUser)
	}
	if rows[1].LastUser != "last codex message password [redacted]" {
		t.Fatalf("unexpected redacted codex last message: %q", rows[1].LastUser)
	}
}

// TestDiscoverFollowsSymlinkedStoreRoot: dotfile managers and shared stores
// often make ~/.claude/projects a symlink; its sessions must still be found
// and reported under the configured path.
func TestDiscoverFollowsSymlinkedStoreRoot(t *testing.T) {
	root := t.TempDir()
	setEmptyHomes(t, root)
	claudeHome := filepath.Join(root, "claude")
	t.Setenv("CLAUDE_HOME", claudeHome)
	shared := filepath.Join(root, "shared", "projects")
	writeFile(t, filepath.Join(shared, "-work-claude", "cccccccc-1111-2222-3333-dddddddddddd.jsonl"), `
{"type":"user","message":{"role":"user","content":"linked claude message"},"uuid":"1","timestamp":"2026-06-02T10:00:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
`)
	if err := os.MkdirAll(claudeHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(claudeHome, "projects")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	rows := Discover()
	if len(rows) != 1 || rows[0].FirstUser != "linked claude message" {
		t.Fatalf("rows = %#v", rows)
	}
	want := filepath.Join(claudeHome, "projects", "-work-claude", "cccccccc-1111-2222-3333-dddddddddddd.jsonl")
	if rows[0].File != want {
		t.Fatalf("file = %q, want the configured path %q", rows[0].File, want)
	}
}

func TestPreviewSanitizesSecretsAndTerminalControlsWithoutFalsePositives(t *testing.T) {
	googleLikeKey := "AI" + "za1234567890abcdefghijklmnop"
	input := `pass the tests; password hunter2; {"password": "admin"}; api_key=` + googleLikeKey + " " +
		"\x1b]52;c;Y2xpcGJvYXJk\x07\x1b[31mred\x1b[0m\u202e"
	got := cleanPreviewText(input)
	if !strings.Contains(got, "pass the tests") {
		t.Fatalf("ordinary text was over-redacted: %q", got)
	}
	if strings.Contains(got, "hunter2") || strings.Contains(got, "admin") || strings.Contains(got, "AIza") || strings.Contains(got, "clipboard") {
		t.Fatalf("preview leaked a secret or terminal payload: %q", got)
	}
	if !strings.Contains(got, `{"password": [redacted]}`) {
		t.Fatalf("JSON password redaction broke the surrounding key syntax: %q", got)
	}
	if strings.ContainsAny(got, "\x1b\x07") || strings.ContainsRune(got, '\u202e') {
		t.Fatalf("preview retained terminal/bidi controls: %q", got)
	}
}

func TestRedactSecretsCoversQuotedAndPrefixedAssignments(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"quoted JSON key", `{"api_key": "quoted-secret"}`, `{"api_key": [redacted]}`},
		{"underscore-prefixed API key", `_API_KEY=underscore-secret`, `_API_KEY=[redacted]`},
		{"prefixed API key", `SERVICE_API_KEY=api-secret`, `SERVICE_API_KEY=[redacted]`},
		{"prefixed access token", `CI_ACCESS_TOKEN=access-secret`, `CI_ACCESS_TOKEN=[redacted]`},
		{"prefixed auth token", `APP_AUTH_TOKEN=auth-secret`, `APP_AUTH_TOKEN=[redacted]`},
		{"prefixed client secret", `OAUTH_CLIENT_SECRET=client-secret`, `OAUTH_CLIENT_SECRET=[redacted]`},
		{"prefixed session token", `WEB_SESSION_TOKEN=session-secret`, `WEB_SESSION_TOKEN=[redacted]`},
		{"prefixed secret key", `APP_SECRET_KEY=key-secret`, `APP_SECRET_KEY=[redacted]`},
		{"AWS secret access key", `AWS_SECRET_ACCESS_KEY=aws-secret`, `AWS_SECRET_ACCESS_KEY=[redacted]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RedactSecrets(tt.input); got != tt.want {
				t.Fatalf("RedactSecrets(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSafeDisplayTextStripsMetadataControlsWithoutRedacting(t *testing.T) {
	input := "workspace\x1b]52;c;Y2xpcGJvYXJk\x07\nnext\u202e password hunter2"
	got := SafeDisplayText(input)
	if got != "workspace next password hunter2" {
		t.Fatalf("SafeDisplayText = %q", got)
	}
}

func TestTranscriptPreservesCodeFormattingAndValues(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "codex.jsonl")
	writeFile(t, path, `
{"timestamp":"2026-06-01T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/work/codex"}}
{"timestamp":"2026-06-01T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"please keep this code:\n\nfunc main() {\n\tprintln(\"ok\")\n}\npassword hunter2\u001b]52;c;YmFk\u0007"}]}}
`)

	turns, err := codexTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 1 {
		t.Fatalf("turns = %d, want 1: %#v", len(turns), turns)
	}
	want := "please keep this code:\n\nfunc main() {\n\tprintln(\"ok\")\n}\npassword hunter2"
	if turns[0].Text != want {
		t.Fatalf("transcript formatting changed:\n got: %q\nwant: %q", turns[0].Text, want)
	}
	if redacted := RedactSecrets(turns[0].Text); strings.Contains(redacted, "hunter2") {
		t.Fatalf("explicit redaction leaked password: %q", redacted)
	}
}

func TestTranscriptSkipsOversizedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codex.jsonl")
	image := `{"type":"response_item","payload":{"type":"custom_tool_call_output","output":"` + strings.Repeat("A", scanBufferMax) + `"}}`
	writeFile(t, path, strings.Replace(codexSourceFixture, "\n{", "\n"+image+"\r\n{", 2))

	turns, err := codexTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Text != "build the feature" || turns[1].Text != "implemented it" {
		t.Fatalf("turns around an oversized line were lost: %#v", turns)
	}
}

func TestDiscoverCodexIncludesMulticaSessionStores(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "multica-sessions", "default", "agent-1", "issue-1", "2026", "07", "15", "rollout-2026-07-15T12-00-00-11111111-2222-3333-4444-555555555555.jsonl")
	content := `{"timestamp":"2026-07-15T12:00:00Z","type":"session_meta","payload":{"id":"11111111-2222-3333-4444-555555555555","cwd":"/work/multica"}}
{"timestamp":"2026-07-15T12:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"continue the local issue"}]}}
`
	writeFile(t, path, content)

	rows := discoverCodex(home)
	if len(rows) != 1 || rows[0].ID != "11111111-2222-3333-4444-555555555555" || rows[0].CWD != "/work/multica" {
		t.Fatalf("unexpected Multica session discovery: %#v", rows)
	}
	if !rows[0].HandoffOnly {
		t.Fatalf("Multica session capability = %#v, want handoff-only", rows[0])
	}
}

func TestJCodeIsOptional(t *testing.T) {
	root := t.TempDir()
	setEmptyHomes(t, root)
	t.Setenv("JCODE_HOME", filepath.Join(root, "jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("PATH", filepath.Join(root, "empty-bin"))

	writeFile(t, filepath.Join(root, "jcode", "sessions", "session_showagent_1_deadbeef.json"), `{
  "id": "session_showagent_1_deadbeef",
  "created_at": "2026-06-03T09:00:00Z",
  "updated_at": "2026-06-03T09:01:00Z",
  "working_dir": "/work/jcode",
  "messages": [{"id":"m1","role":"user","content":[{"type":"text","text":"hello"}],"timestamp":"2026-06-03T09:00:00Z"}]
}`)

	if rows := Discover(); len(rows) != 0 {
		t.Fatalf("jcode should be skipped when command is unavailable, got %d rows", len(rows))
	}
}

func TestDiscoverFindsJCodeSessions(t *testing.T) {
	root := t.TempDir()
	setEmptyHomes(t, root)
	t.Setenv("JCODE_HOME", filepath.Join(root, "jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	withFakeCommand(t, "jcode")

	writeJCodeFixture(t, filepath.Join(root, "jcode", "sessions", "session_showagent_1_deadbeef.json"))

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	row := rows[0]
	if row.Provider != ProviderJCode || row.ID != "session_showagent_1_deadbeef" {
		t.Fatalf("unexpected jcode row: %#v", row)
	}
	if row.CWD != "/work/jcode" || row.FirstUser != "first jcode" || row.LastUser != "last jcode" {
		t.Fatalf("unexpected jcode metadata: %#v", row)
	}
}

func TestClaudeSubagentsAreIgnored(t *testing.T) {
	root := t.TempDir()
	claudeHome := filepath.Join(root, "claude")
	setEmptyHomes(t, root)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	writeFile(t, filepath.Join(claudeHome, "projects", "-work", "session", "subagents", "agent-a.jsonl"), `
{"type":"user","message":{"role":"user","content":"subagent"},"timestamp":"2026-06-02T10:00:00Z","cwd":"/work","sessionId":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb"}
`)

	if rows := Discover(); len(rows) != 0 {
		t.Fatalf("expected no rows, got %d", len(rows))
	}
}

func TestClaudeCommandNoiseIsIgnored(t *testing.T) {
	root := t.TempDir()
	claudeHome := filepath.Join(root, "claude")
	setEmptyHomes(t, root)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	writeFile(t, filepath.Join(claudeHome, "projects", "-work", "cccccccc-1111-2222-3333-dddddddddddd.jsonl"), `
{"type":"user","message":{"role":"user","content":"<local-command-caveat>Caveat text</local-command-caveat>"},"timestamp":"2026-06-02T10:00:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":"<command-name>/model</command-name>"},"timestamp":"2026-06-02T10:01:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":"<local-command-stdout>Set model</local-command-stdout>"},"timestamp":"2026-06-02T10:02:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":"actual first"},"timestamp":"2026-06-02T10:03:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":"actual last"},"timestamp":"2026-06-02T10:04:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
`)

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	if rows[0].FirstUser != "actual first" || rows[0].LastUser != "actual last" {
		t.Fatalf("unexpected previews: %#v", rows[0])
	}
}

func TestClaudeResumeUsesProjectBucketCWD(t *testing.T) {
	root := t.TempDir()
	claudeHome := filepath.Join(root, "claude")
	project := filepath.Join(root, "project")
	nested := filepath.Join(project, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	setEmptyHomes(t, root)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	sessionID := "cccccccc-1111-2222-3333-dddddddddddd"
	writeFile(t, filepath.Join(claudeHome, "projects", claudeProjectDir(project), sessionID+".jsonl"), `
{"type":"user","message":{"role":"user","content":"started in project"},"timestamp":"2026-06-02T10:00:00Z","cwd":"`+project+`","sessionId":"`+sessionID+`"}
{"type":"user","message":{"role":"user","content":"continued in nested dir"},"timestamp":"2026-06-02T10:01:00Z","cwd":"`+nested+`","sessionId":"`+sessionID+`"}
`)

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	if rows[0].CWD != nested {
		t.Fatalf("display cwd = %q, want latest cwd %q", rows[0].CWD, nested)
	}
	if rows[0].resumeCWD() != project {
		t.Fatalf("resume cwd = %q, want Claude project bucket cwd %q", rows[0].resumeCWD(), project)
	}
}

func TestClaudeResumeUsesObservedCWDWhenProjectSlugIsLossy(t *testing.T) {
	root := t.TempDir()
	claudeHome := filepath.Join(root, "claude")
	project := filepath.Join(root, "fable is arama")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	setEmptyHomes(t, root)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	sessionID := "cccccccc-1111-2222-3333-dddddddddddd"
	projectDir := claudeProjectDir(project)
	writeFile(t, filepath.Join(claudeHome, "projects", projectDir, sessionID+".jsonl"), `
{"type":"user","message":{"role":"user","content":"started in project"},"timestamp":"2026-06-02T10:00:00Z","cwd":"`+project+`","sessionId":"`+sessionID+`"}
`)

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	if rows[0].CWD != project {
		t.Fatalf("display cwd = %q, want latest cwd %q", rows[0].CWD, project)
	}
	if rows[0].resumeCWD() != project {
		t.Fatalf("resume cwd = %q, want observed cwd %q", rows[0].resumeCWD(), project)
	}
}

func TestClaudeKeepsWorkspaceAfterReturningHome(t *testing.T) {
	home := t.TempDir()
	setEmptyHomes(t, home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	claudeHome := filepath.Join(home, ".claude")
	t.Setenv("CLAUDE_HOME", claudeHome)
	project := filepath.Join(home, "visa-project")
	sessionID := "cccccccc-1111-2222-3333-dddddddddddd"
	path := filepath.Join(claudeHome, "projects", claudeProjectDir(home), sessionID+".jsonl")
	writeFile(t, path, fmt.Sprintf(`
{"type":"user","message":{"role":"user","content":"start"},"timestamp":"2026-06-02T10:00:00Z","cwd":%q}
{"type":"user","message":{"role":"user","content":"work in project"},"timestamp":"2026-06-02T10:01:00Z","cwd":%q}
{"type":"attachment","attachment":{"type":"environment","changes":[{"field":"workingDirectory","from":%q},{"field":"isGitRepo","from":true}]},"timestamp":"2026-06-02T10:02:00Z","cwd":%q}
{"type":"user","message":{"role":"user","content":"finish"},"timestamp":"2026-06-02T10:03:00Z","cwd":%q}
`, home, project, project, home, home))

	rows := discoverClaude(claudeHome)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if got := rows[0].CWD; got != project {
		t.Errorf("workspace after returning home = %q, want %q", got, project)
	}
	if got := rows[0].resumeCWD(); got != home {
		t.Errorf("resume cwd = %q, want Claude project bucket cwd %q", got, home)
	}
	if rows[0].LastUser != "finish" {
		t.Errorf("last prompt = %q, want finish", rows[0].LastUser)
	}
	direct, ok := LookupExact(sessionID)
	if !ok || direct.CWD != rows[0].CWD || direct.resumeCWD() != rows[0].resumeCWD() {
		t.Errorf("direct lookup workspace = %q and resume cwd = %q (found %t), want %q and %q",
			direct.CWD, direct.resumeCWD(), ok, rows[0].CWD, rows[0].resumeCWD())
	}
}

func TestClaudeDoesNotGuessWorkspaceFromLossyProjectSlug(t *testing.T) {
	root := t.TempDir()
	claudeHome := filepath.Join(root, "claude")
	setEmptyHomes(t, root)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	sessionID := "cccccccc-1111-2222-3333-dddddddddddd"
	// The bucket could mean /tmp/my-project or /tmp/my/project. With no cwd
	// recorded in the file there is no safe way to choose one.
	writeFile(t, filepath.Join(claudeHome, "projects", "-tmp-my-project", sessionID+".jsonl"), `
{"type":"user","message":{"role":"user","content":"hello"},"timestamp":"2026-06-02T10:00:00Z","sessionId":"`+sessionID+`"}
`)

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].CWD != "(unknown cwd)" || rows[0].LaunchCWD != "" {
		t.Fatalf("lossy project slug produced a guessed workspace: %#v", rows[0])
	}
}

func TestClaudeProjectDirMatchesClaudeCLI(t *testing.T) {
	// Expected values are directory names the real claude CLI created on disk
	// for these cwds: every non-alphanumeric character becomes a dash.
	cases := []struct {
		cwd  string
		want string
	}{
		{"/home/aytzey/Documents/fable is arama", "-home-aytzey-Documents-fable-is-arama"},
		{"/home/aytzey/Desktop/2026 Projeler/ANKA-BAYKAR (another copy) repos", "-home-aytzey-Desktop-2026-Projeler-ANKA-BAYKAR--another-copy--repos"},
		{"/home/aytzey/Desktop/Easy money websitesi Ankara Ayrancı", "-home-aytzey-Desktop-Easy-money-websitesi-Ankara-Ayranc-"},
		{"/home/u/my.app_v2", "-home-u-my-app-v2"},
		{"/home/aytzey", "-home-aytzey"},
		{"..", "-unknown-cwd"},
		{"", "-unknown-cwd"},
		{"///", "-unknown-cwd"},
	}
	for _, tc := range cases {
		if got := claudeProjectDir(tc.cwd); got != tc.want {
			t.Errorf("claudeProjectDir(%q) = %q, want %q", tc.cwd, got, tc.want)
		}
	}
}

func TestCodexUsesLatestTurnContextCWD(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	claudeHome := filepath.Join(root, "claude")
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	setEmptyHomes(t, root)
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))

	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "06", "22", "rollout-2026-06-22T09-00-00-aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb.jsonl"), `
{"timestamp":"2026-06-22T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/home/aytug"}}
{"timestamp":"2026-06-22T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"first codex message"}]}}
{"timestamp":"2026-06-22T09:02:00Z","type":"turn_context","payload":{"cwd":"`+project+`"}}
{"timestamp":"2026-06-22T09:03:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"last codex message"}]}}
`)

	rows := Discover()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	if rows[0].CWD != project {
		t.Fatalf("cwd = %q, want latest turn_context cwd %q", rows[0].CWD, project)
	}

	converted, err := Convert(rows[0], ProviderClaude, HandoffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if converted.CWD != project {
		t.Fatalf("converted cwd = %q, want %q", converted.CWD, project)
	}
	if !strings.Contains(converted.File, claudeProjectDir(project)) {
		t.Fatalf("converted path = %q, want project dir %q", converted.File, claudeProjectDir(project))
	}
}

func TestCodexSubagentRolloutsAreIgnored(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	normalID := "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb"
	guardianID := "cccccccc-1111-2222-3333-dddddddddddd"
	voiceID := "eeeeeeee-1111-2222-3333-ffffffffffff"
	sourceOnlyID := "11111111-aaaa-bbbb-cccc-222222222222"
	parentOnlyID := "33333333-aaaa-bbbb-cccc-444444444444"
	nestedSourceOnlyID := "55555555-aaaa-bbbb-cccc-666666666666"

	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-normal.jsonl"), `
{"timestamp":"2026-08-12T09:00:00Z","type":"session_meta","payload":{"id":"`+normalID+`","cwd":"/work/codex","source":"cli","thread_source":"user","session_id":"`+normalID+`"}}
{"timestamp":"2026-08-12T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"real user session"}]}}
`)
	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-guardian.jsonl"), `
{"timestamp":"2026-08-12T09:02:00Z","type":"session_meta","payload":{"id":"`+guardianID+`","cwd":"/work/codex","source":{"subagent":{"other":"guardian"}},"thread_source":"subagent","session_id":"`+normalID+`","parent_thread_id":"`+normalID+`"}}
{"timestamp":"2026-08-12T09:03:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"The following is the Codex agent history whose request action you are assessing..."}]}}
`)
	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-voice.jsonl"), `
{"timestamp":"2026-08-12T09:04:00Z","type":"session_meta","payload":{"id":"`+voiceID+`","cwd":"/work/voice","source":"vscode","thread_source":"realtime_voice","session_id":"`+voiceID+`"}}
{"timestamp":"2026-08-12T09:05:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"real voice session"}]}}
`)
	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-source-only.jsonl"), `
{"timestamp":"2026-08-12T09:06:00Z","type":"session_meta","payload":{"id":"`+sourceOnlyID+`","cwd":"/work/codex","thread_source":"subagent","session_id":"`+normalID+`"}}
`)
	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-parent-only.jsonl"), `
{"timestamp":"2026-08-12T09:07:00Z","type":"session_meta","payload":{"id":"`+parentOnlyID+`","cwd":"/work/codex","session_id":"`+normalID+`","parent_thread_id":"`+normalID+`"}}
`)
	writeFile(t, filepath.Join(codexHome, "sessions", "2026", "08", "12", "rollout-nested-source-only.jsonl"), `
{"timestamp":"2026-08-12T09:08:00Z","type":"session_meta","payload":{"id":"`+nestedSourceOnlyID+`","cwd":"/work/codex","source":{"subagent":{"other":"reviewer"}},"session_id":"`+normalID+`"}}
`)

	rows := discoverCodex(codexHome)
	if len(rows) != 2 {
		t.Fatalf("discoverCodex rows = %d, want the two root sessions: %#v", len(rows), rows)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.ID] = true
	}
	if !seen[normalID] || !seen[voiceID] || seen[guardianID] || seen[sourceOnlyID] || seen[parentOnlyID] || seen[nestedSourceOnlyID] {
		t.Fatalf("unexpected discovered sessions: %#v", rows)
	}
}

func TestHandoffOnlyRowsRejectNativeResumeAndDelete(t *testing.T) {
	row := Row{Provider: ProviderCodex, ID: "multica-session", HandoffOnly: true}
	for name, action := range map[string]func() error{
		"validate resume": func() error { return ValidateResume(row) },
		"resume":          func() error { return Resume(row, ResumeOptions{}) },
		"delete":          func() error { return Delete(row) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := action(); err == nil || !strings.Contains(err.Error(), "handoff-only") {
				t.Fatalf("%s error = %v, want handoff-only rejection", name, err)
			}
		})
	}
}

func TestResumeCommandDangerousMode(t *testing.T) {
	codex := Row{Provider: ProviderCodex, ID: "codex-session"}
	if got := strings.Join(codex.ResumeCommand(ResumeOptions{}), " "); got != "codex resume codex-session" {
		t.Fatalf("codex normal command = %q", got)
	}
	if got := strings.Join(codex.ResumeCommand(ResumeOptions{Dangerous: true}), " "); got != "codex resume --dangerously-bypass-approvals-and-sandbox codex-session" {
		t.Fatalf("codex dangerous command = %q", got)
	}

	claude := Row{Provider: ProviderClaude, ID: "claude-session"}
	if got := strings.Join(claude.ResumeCommand(ResumeOptions{}), " "); got != "claude --resume claude-session" {
		t.Fatalf("claude normal command = %q", got)
	}
	if got := strings.Join(claude.ResumeCommand(ResumeOptions{Dangerous: true}), " "); got != "claude --dangerously-skip-permissions --resume claude-session" {
		t.Fatalf("claude dangerous command = %q", got)
	}

	jcode := Row{Provider: ProviderJCode, ID: "jcode-session"}
	if got := strings.Join(jcode.ResumeCommand(ResumeOptions{}), " "); got != "jcode --no-update --resume jcode-session" {
		t.Fatalf("jcode normal command = %q", got)
	}
	if got := strings.Join(jcode.ResumeCommand(ResumeOptions{Dangerous: true}), " "); got != "jcode --no-update --resume jcode-session" {
		t.Fatalf("jcode dangerous command = %q", got)
	}
}

func TestLaunchDirDoesNotFallbackToCurrentDirectory(t *testing.T) {
	root := t.TempDir()
	dir, err := launchDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if dir != root {
		t.Fatalf("launchDir = %q, want %q", dir, root)
	}

	if dir, err := launchDir("(unknown cwd)"); err != nil || dir != "" {
		t.Fatalf("unknown cwd launchDir = %q, %v; want empty nil", dir, err)
	}

	missing := filepath.Join(root, "missing")
	if _, err := launchDir(missing); err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("missing launchDir err = %v, want workspace not found", err)
	}

	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := launchDir(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file launchDir err = %v, want not a directory", err)
	}
}

func TestConvertCodexToClaudeCreatesSessionFile(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	claudeHome := filepath.Join(root, "claude")
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("JCODE_HOME", filepath.Join(root, "empty-jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))

	sourcePath := filepath.Join(root, "source-codex.jsonl")
	writeFile(t, sourcePath, `
{"timestamp":"2026-06-01T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/work/codex"}}
{"timestamp":"2026-06-01T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"build the feature"}]}}
{"timestamp":"2026-06-01T09:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"implemented it"}]}}
{"timestamp":"2026-06-01T09:03:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"ship it"}]}}
`)

	converted, err := Convert(Row{
		Provider: ProviderCodex,
		ID:       "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",
		CWD:      "/work/app",
		File:     sourcePath,
	}, ProviderClaude, HandoffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if converted.Provider != ProviderClaude {
		t.Fatalf("converted provider = %s, want claude", converted.Provider)
	}
	if converted.ID == "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb" {
		t.Fatal("converted session reused source id")
	}
	if _, err := os.Stat(converted.File); err != nil {
		t.Fatalf("converted file missing: %v", err)
	}
	if !strings.Contains(converted.File, filepath.Join(claudeHome, "projects", "-work-app")) {
		t.Fatalf("converted claude path = %q", converted.File)
	}
	content, err := os.ReadFile(converted.File)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `"model":"<synthetic>"`) {
		t.Fatalf("converted claude assistant model is not synthetic:\n%s", content)
	}
	if !strings.Contains(string(content), `"id":"msg_`) {
		t.Fatalf("converted claude assistant message id is not API-shaped:\n%s", content)
	}
	if !strings.Contains(string(content), `"requestId":"req_`) {
		t.Fatalf("converted claude request id is not API-shaped:\n%s", content)
	}
	if strings.Contains(string(content), `"id":"showagent-`) || strings.Contains(string(content), `"requestId":"showagent-`) {
		t.Fatalf("converted claude file contains old synthetic id format:\n%s", content)
	}

	turns, err := Transcript(converted)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 3 {
		t.Fatalf("converted turns = %d, want 3: %#v", len(turns), turns)
	}
	if turns[0] != (Turn{Role: "user", Text: "build the feature"}) || turns[1] != (Turn{Role: "assistant", Text: "implemented it"}) || turns[2] != (Turn{Role: "user", Text: "ship it"}) {
		t.Fatalf("unexpected converted turns: %#v", turns)
	}

	rows := discoverClaude(claudeHome)
	if len(rows) != 1 {
		t.Fatalf("discoverClaude rows = %d, want 1", len(rows))
	}
	if rows[0].FirstUser != "build the feature" || rows[0].LastUser != "ship it" {
		t.Fatalf("unexpected discovered converted row: %#v", rows[0])
	}
}

func TestConvertClaudeToCodexRespectsScope(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	claudeHome := filepath.Join(root, "claude")
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_HOME", claudeHome)
	t.Setenv("JCODE_HOME", filepath.Join(root, "empty-jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))

	sourcePath := filepath.Join(root, "source-claude.jsonl")
	writeFile(t, sourcePath, `
{"type":"user","message":{"role":"user","content":"first"},"timestamp":"2026-06-02T10:00:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"second"}]},"timestamp":"2026-06-02T10:01:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
{"type":"user","message":{"role":"user","content":"third"},"timestamp":"2026-06-02T10:02:00Z","cwd":"/work/claude","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}
`)

	converted, err := Convert(Row{
		Provider: ProviderClaude,
		ID:       "cccccccc-1111-2222-3333-dddddddddddd",
		CWD:      "/work/claude",
		File:     sourcePath,
	}, ProviderCodex, HandoffOptions{MaxTurns: 2})
	if err != nil {
		t.Fatal(err)
	}
	if converted.Provider != ProviderCodex {
		t.Fatalf("converted provider = %s, want codex", converted.Provider)
	}
	if _, err := os.Stat(converted.File); err != nil {
		t.Fatalf("converted file missing: %v", err)
	}

	turns, err := Transcript(converted)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("converted turns = %d, want 2: %#v", len(turns), turns)
	}
	if turns[0] != (Turn{Role: "assistant", Text: "second"}) || turns[1] != (Turn{Role: "user", Text: "third"}) {
		t.Fatalf("unexpected converted turns: %#v", turns)
	}

	rows := discoverCodex(codexHome)
	if len(rows) != 1 {
		t.Fatalf("discoverCodex rows = %d, want 1", len(rows))
	}
	if rows[0].FirstUser != "third" || rows[0].LastUser != "third" {
		t.Fatalf("unexpected discovered converted row: %#v", rows[0])
	}
}

func TestConvertJCodeToCodexRespectsScope(t *testing.T) {
	root := t.TempDir()
	codexHome := filepath.Join(root, "codex")
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "empty-claude"))
	t.Setenv("JCODE_HOME", filepath.Join(root, "jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))
	withFakeCommand(t, "jcode")

	sourcePath := filepath.Join(root, "jcode", "sessions", "session_showagent_1_deadbeef.json")
	writeJCodeFixture(t, sourcePath)

	converted, err := Convert(Row{
		Provider: ProviderJCode,
		ID:       "session_showagent_1_deadbeef",
		CWD:      "/work/jcode",
		File:     sourcePath,
	}, ProviderCodex, HandoffOptions{MaxTurns: 2})
	if err != nil {
		t.Fatal(err)
	}
	if converted.Provider != ProviderCodex {
		t.Fatalf("converted provider = %s, want codex", converted.Provider)
	}

	turns, err := Transcript(converted)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 {
		t.Fatalf("converted turns = %d, want 2: %#v", len(turns), turns)
	}
	if turns[0] != (Turn{Role: "assistant", Text: "jcode reply"}) || turns[1] != (Turn{Role: "user", Text: "last jcode"}) {
		t.Fatalf("unexpected turns: %#v", turns)
	}
	if rows := discoverCodex(codexHome); len(rows) != 1 {
		t.Fatalf("discoverCodex rows = %d, want 1", len(rows))
	}
}

func TestConvertCodexToJCodeCreatesSessionFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "empty-claude"))
	jcodeHome := filepath.Join(root, "jcode")
	t.Setenv("JCODE_HOME", jcodeHome)
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))
	withFakeCommand(t, "jcode")
	writeFile(t, filepath.Join(jcodeHome, "config.toml"), `[provider]
default_provider = "claude"
`)

	sourcePath := filepath.Join(root, "source-codex.jsonl")
	writeFile(t, sourcePath, `
{"timestamp":"2026-06-01T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/work/codex"}}
{"timestamp":"2026-06-01T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"build jcode handoff"}]}}
{"timestamp":"2026-06-01T09:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"jcode handoff ready"}]}}
`)

	converted, err := Convert(Row{
		Provider: ProviderCodex,
		ID:       "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",
		CWD:      "/work/codex",
		File:     sourcePath,
	}, ProviderJCode, HandoffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if converted.Provider != ProviderJCode {
		t.Fatalf("converted provider = %s, want jcode", converted.Provider)
	}
	if !strings.HasPrefix(converted.ID, "session_showagent_") {
		t.Fatalf("converted id = %q, want jcode-shaped session id", converted.ID)
	}
	content, err := os.ReadFile(converted.File)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"provider_key": "claude"`, `"working_dir": "/work/codex"`, `"display_role": "system"`, `"build jcode handoff"`, `"jcode handoff ready"`} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("converted jcode file missing %q:\n%s", want, content)
		}
	}

	turns, err := Transcript(converted)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Text != "build jcode handoff" || turns[1].Text != "jcode handoff ready" {
		t.Fatalf("unexpected converted turns: %#v", turns)
	}
}

func TestJCodeDefaultProviderRequiresExactConfigKey(t *testing.T) {
	root := t.TempDir()
	t.Setenv("JCODE_HOME", root)
	writeFile(t, filepath.Join(root, "config.toml"), `
[providers.unrelated]
default_provider = "wrong-section"
[provider]
default_provider_backup = "wrong"
default_provider = "claude" # active profile
`)
	if got := jcodeDefaultProvider(); got != "claude" {
		t.Fatalf("jcodeDefaultProvider = %q, want claude", got)
	}
}

func TestJCodeCurrentSelectionUsesCLIResolvedModel(t *testing.T) {
	bin := t.TempDir()
	writeFile(t, filepath.Join(bin, "jcode"), `#!/bin/sh
printf '%s\n' '{"requested_provider":"auto","resolved_provider":"Anthropic/Claude","selected_model":"claude-opus-4-6"}'
`)
	if err := os.Chmod(filepath.Join(bin, "jcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	provider, model := jcodeCurrentSelection()
	if provider != "claude" || model != "claude-opus-4-6" {
		t.Fatalf("current selection = %q/%q", provider, model)
	}
}

func TestDeleteClaudeSessionRemovesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude.jsonl")
	writeFile(t, path, `{"type":"user","message":{"role":"user","content":"hello"},"timestamp":"2026-06-02T10:00:00Z","cwd":"/work","sessionId":"cccccccc-1111-2222-3333-dddddddddddd"}`)
	indexPath := filepath.Join(dir, "sessions-index.json")
	writeFile(t, indexPath, `{
  "version": 1,
  "futureField": {"keep": true},
  "entries": [
    {"sessionId":"cccccccc-1111-2222-3333-dddddddddddd","fullPath":"`+path+`","firstPrompt":"sensitive prompt"},
    {"sessionId":"eeeeeeee-1111-2222-3333-ffffffffffff","fullPath":"/other.jsonl","firstPrompt":"keep me"}
  ]
}`)

	if err := Delete(Row{Provider: ProviderClaude, ID: "cccccccc-1111-2222-3333-dddddddddddd", File: path}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file to be removed, stat err=%v", err)
	}
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(index), "sensitive prompt") || !strings.Contains(string(index), "keep me") || !strings.Contains(string(index), "futureField") {
		t.Fatalf("Claude index cleanup removed the wrong data:\n%s", index)
	}
	if info, err := os.Stat(indexPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("Claude index mode = %v, %v; want 0600", info, err)
	}
}

func TestDeleteClaudeSucceedsWhenIndexIsMalformed(t *testing.T) {
	// The index is Claude's own derived data and gets rebuilt on its next
	// scan; a corrupt (or future-format) index must never make a session
	// impossible to delete from showagent.
	dir := t.TempDir()
	path := filepath.Join(dir, "claude.jsonl")
	writeFile(t, path, "{}\n")
	indexPath := filepath.Join(dir, "sessions-index.json")
	writeFile(t, indexPath, "{not-json")

	if err := Delete(Row{Provider: ProviderClaude, ID: "session-id", File: path}); err != nil {
		t.Fatalf("delete with malformed index = %v, want success", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session file should be gone, stat err = %v", err)
	}
	if content, err := os.ReadFile(indexPath); err != nil || string(content) != "{not-json" {
		t.Fatalf("malformed index should be left untouched, got %q, %v", content, err)
	}
}

func TestDeleteJCodeSessionRemovesBackupsAndJournal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "session_showagent_1_deadbeef.json")
	base := strings.TrimSuffix(path, ".json")
	for _, artifact := range []string{path, base + ".bak", base + ".journal.jsonl"} {
		writeFile(t, artifact, "sensitive transcript")
	}

	row := Row{Provider: ProviderJCode, ID: "session_showagent_1_deadbeef", File: path}
	if err := Delete(row); err != nil {
		t.Fatal(err)
	}
	for _, artifact := range []string{path, base + ".bak", base + ".journal.jsonl"} {
		if _, err := os.Stat(artifact); !os.IsNotExist(err) {
			t.Fatalf("jcode artifact still exists after delete: %s (%v)", artifact, err)
		}
	}
	if err := Delete(row); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("deleting an absent jcode session = %v", err)
	}
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeJCodeFixture(t *testing.T, path string) {
	t.Helper()
	writeFile(t, path, `{
  "id": "session_showagent_1_deadbeef",
  "parent_id": null,
  "title": null,
  "created_at": "2026-06-03T09:00:00Z",
  "updated_at": "2026-06-03T09:04:00Z",
  "messages": [
    {"id":"m0","role":"user","display_role":"system","content":[{"type":"text","text":"<system-reminder>noise</system-reminder>"}],"timestamp":"2026-06-03T09:00:00Z"},
    {"id":"m1","role":"user","content":[{"type":"text","text":"first jcode"}],"timestamp":"2026-06-03T09:01:00Z"},
    {"id":"m2","role":"assistant","content":[{"type":"text","text":"jcode reply"}],"timestamp":"2026-06-03T09:02:00Z"},
    {"id":"m3","role":"user","content":[{"type":"text","text":"last jcode"}],"timestamp":"2026-06-03T09:03:00Z"}
  ],
  "provider_key": "openai",
  "model": "gpt-5.5",
  "working_dir": "/work/jcode",
  "short_name": "showagent",
  "status": "Closed",
  "saved": false
}`)
}

func withFakeCommand(t *testing.T, name string) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func TestCompoundCommand(t *testing.T) {
	prompt := "do the compound pass"

	codex := Row{Provider: ProviderCodex, ID: "cid"}
	got := codex.CompoundCommand(ResumeOptions{}, prompt)
	want := []string{"codex", "resume", "cid", prompt}
	if strings.Join(got, "\x1f") != strings.Join(want, "\x1f") {
		t.Fatalf("codex compound = %v, want %v", got, want)
	}
	gotYolo := codex.CompoundCommand(ResumeOptions{Dangerous: true}, prompt)
	wantYolo := []string{"codex", "resume", "--dangerously-bypass-approvals-and-sandbox", "cid", prompt}
	if strings.Join(gotYolo, "\x1f") != strings.Join(wantYolo, "\x1f") {
		t.Fatalf("codex yolo compound = %v, want %v", gotYolo, wantYolo)
	}

	claude := Row{Provider: ProviderClaude, ID: "clid"}
	gotC := claude.CompoundCommand(ResumeOptions{Dangerous: true}, prompt)
	wantC := []string{"claude", "--dangerously-skip-permissions", "--resume", "clid", prompt}
	if strings.Join(gotC, "\x1f") != strings.Join(wantC, "\x1f") {
		t.Fatalf("claude yolo compound = %v, want %v", gotC, wantC)
	}

	jcode := Row{Provider: ProviderJCode, ID: "jid"}
	gotJ := jcode.CompoundCommand(ResumeOptions{Dangerous: true}, prompt)
	wantJ := []string{"jcode", "run", "--no-update", "--resume", "jid", prompt}
	if strings.Join(gotJ, "\x1f") != strings.Join(wantJ, "\x1f") {
		t.Fatalf("jcode compound = %v, want %v", gotJ, wantJ)
	}

	pi := Row{Provider: ProviderPi, ID: "pid", File: "/tmp/pi.jsonl"}
	gotPi := pi.CompoundCommand(ResumeOptions{Dangerous: true}, prompt)
	wantPi := []string{"pi", "--session", "/tmp/pi.jsonl", prompt}
	if strings.Join(gotPi, "\x1f") != strings.Join(wantPi, "\x1f") {
		t.Fatalf("pi compound = %v, want %v", gotPi, wantPi)
	}
}

func TestProjectLearningsDirIsPerProject(t *testing.T) {
	t.Setenv("SHOWAGENT_LEARNINGS_DIR", "/tmp/base")
	a := ProjectLearningsDir("/home/u/proj-a")
	b := ProjectLearningsDir("/home/u/proj-b")
	if a == b {
		t.Fatalf("different projects must map to different dirs: %q == %q", a, b)
	}
	if !strings.HasPrefix(a, "/tmp/base") || !strings.HasPrefix(b, "/tmp/base") {
		t.Fatalf("dirs should sit under the override base: %q %q", a, b)
	}
	// Same project is stable (shared across codex/claude).
	if ProjectLearningsDir("/home/u/proj-a") != a {
		t.Fatal("same project must map to the same dir")
	}
	// A lossy slug alone would collide for these two paths. The hash suffix
	// must keep their learning pools isolated.
	if ProjectLearningsDir("/home/u/a-b") == ProjectLearningsDir("/home/u/a/b") {
		t.Fatal("slug-colliding workspaces mapped to the same learnings dir")
	}
}

func TestCompoundPromptMentionsSharedDir(t *testing.T) {
	p := compoundPrompt("/tmp/base/-home-u-proj-a", ProviderPi)
	for _, want := range []string{"/tmp/base/-home-u-proj-a", "tool: pi", "supported coding agent", "compound-engineering"} {
		if !strings.Contains(p, want) {
			t.Fatalf("compound prompt missing %q", want)
		}
	}
}

func TestProjectLearningsDirRejectsTraversal(t *testing.T) {
	base := "/tmp/base"
	t.Setenv("SHOWAGENT_LEARNINGS_DIR", base)
	// The resolved learnings dir must always stay inside the base, no matter how
	// hostile the session's cwd is.
	for _, cwd := range []string{"..", "../..", ".", "../../etc", "/a/../../b"} {
		got := filepath.Clean(ProjectLearningsDir(cwd))
		if got != base && !strings.HasPrefix(got, base+string(filepath.Separator)) {
			t.Fatalf("cwd %q escaped base: %q", cwd, got)
		}
	}
	// The bare ".." must collapse to the safe fallback rather than the parent.
	if got := ProjectLearningsDir(".."); got != filepath.Join(base, "-unknown-cwd") {
		t.Fatalf("cwd %q = %q, want fallback", "..", got)
	}
}

func TestEnsureLearningsDirRejectsUnknownAndUsesPrivateMode(t *testing.T) {
	base := t.TempDir()
	t.Setenv("SHOWAGENT_LEARNINGS_DIR", base)
	if _, err := ensureLearningsDir("(unknown cwd)"); err == nil {
		t.Fatal("unknown workspace must not share a global learnings bucket")
	}
	dir, err := ensureLearningsDir("/home/u/project")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("learnings dir mode = %o, want 700", got)
	}
}

func TestEnsureLearningsDirMigratesLegacyNotes(t *testing.T) {
	base := t.TempDir()
	t.Setenv("SHOWAGENT_LEARNINGS_DIR", base)
	cwd := "/home/u/project"
	legacy := filepath.Join(base, claudeProjectDir(cwd))
	writeFile(t, filepath.Join(legacy, "2026-01-01-note.md"), "durable learning")

	dir, err := ensureLearningsDir(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if dir == legacy {
		t.Fatal("hashed learnings directory unexpectedly equals the legacy slug")
	}
	content, err := os.ReadFile(filepath.Join(dir, "2026-01-01-note.md"))
	if err != nil || string(content) != "durable learning" {
		t.Fatalf("migrated note = %q, %v", content, err)
	}
	if _, err := os.Lstat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy directory still exists after migration: %v", err)
	}
}

func TestScanTargetsReportEnvOverrides(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "claude"))
	t.Setenv("JCODE_HOME", filepath.Join(root, "jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("MIMOCODE_HOME", filepath.Join(root, "empty-mimocode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(root, "pi"))
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	t.Setenv("PATH", filepath.Join(root, "empty-bin"))

	targets := ScanTargets()
	if len(targets) != 10 {
		t.Fatalf("targets = %d, want 10", len(targets))
	}
	want := []ScanTarget{
		{Provider: ProviderCodex, Path: filepath.Join(root, "codex", "sessions"), EnvVar: "CODEX_HOME"},
		{Provider: ProviderCodex, Path: filepath.Join(root, "codex", "multica-sessions"), EnvVar: "CODEX_HOME"},
		{Provider: ProviderClaude, Path: filepath.Join(root, "claude", "projects"), EnvVar: "CLAUDE_HOME"},
		{Provider: ProviderJCode, Path: filepath.Join(root, "jcode", "sessions"), EnvVar: "JCODE_HOME"},
		{Provider: ProviderOpenCode, Path: filepath.Join(root, "empty-opencode"), EnvVar: "OPENCODE_DATA_HOME"},
		{Provider: ProviderMiMo, Path: filepath.Join(root, "empty-mimocode", "data"), EnvVar: "MIMOCODE_HOME"},
		{Provider: ProviderGemini, Path: filepath.Join(root, "empty-gemini", ".gemini", "tmp"), EnvVar: "GEMINI_CLI_HOME"},
		{Provider: ProviderPi, Path: filepath.Join(root, "pi", "sessions"), EnvVar: "PI_CODING_AGENT_SESSION_DIR or PI_CODING_AGENT_DIR"},
		{Provider: ProviderAntigravity, Path: filepath.Join(root, "empty-antigravity", "antigravity-cli", "brain"), EnvVar: "ANTIGRAVITY_HOME"},
		{Provider: ProviderAngelX, Path: filepath.Join(root, "empty-angelx", "sessions"), EnvVar: "ANGELX_HOME"},
	}
	for index, target := range targets {
		expected := want[index]
		if target.Provider != expected.Provider || target.Path != expected.Path || target.EnvVar != expected.EnvVar {
			t.Fatalf("target %d = %#v, want %#v", index, target, expected)
		}
	}
	// CLI-gated providers are skipped when their binary is missing, and the
	// target must say so.
	if targets[3].Note == "" {
		t.Fatal("jcode target should carry a skip note when jcode is not installed")
	}
	if targets[4].Note == "" {
		t.Fatal("opencode target should carry a skip note when opencode is not installed")
	}
}

func TestValidateResume(t *testing.T) {
	workspace := t.TempDir()
	row := Row{Provider: ProviderClaude, ID: "id", CWD: workspace}

	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty-bin"))
	if err := ValidateResume(row); err == nil || !strings.Contains(err.Error(), "claude not found in PATH") {
		t.Fatalf("missing CLI err = %v, want 'claude not found in PATH'", err)
	}

	withFakeCommand(t, "claude")
	if err := ValidateResume(row); err != nil {
		t.Fatalf("valid resume err = %v, want nil", err)
	}

	row.CWD = filepath.Join(workspace, "gone")
	if err := ValidateResume(row); err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("missing workspace err = %v, want 'workspace not found'", err)
	}

	if err := ValidateCompound(Row{Provider: ProviderClaude, ID: "id", CWD: workspace}, ProviderCodex); err == nil || !strings.Contains(err.Error(), "codex not found in PATH") {
		t.Fatalf("compound agent err = %v, want 'codex not found in PATH'", err)
	}
}

func TestValidateHandoff(t *testing.T) {
	workspace := t.TempDir()
	gone := filepath.Join(workspace, "gone")
	row := Row{Provider: ProviderCodex, ID: "id", CWD: workspace}

	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty-bin"))
	if err := ValidateHandoff(row, ProviderClaude); err == nil || !strings.Contains(err.Error(), "claude not found in PATH") {
		t.Fatalf("missing CLI err = %v, want 'claude not found in PATH'", err)
	}

	withFakeCommand(t, "claude")
	if err := ValidateHandoff(row, ProviderClaude); err != nil {
		t.Fatalf("valid hand-off err = %v, want nil", err)
	}
	if err := ValidateHandoff(row, ProviderAntigravity); !errors.Is(err, errAntigravityTarget) {
		t.Fatalf("source-only target err = %v, want %v", err, errAntigravityTarget)
	}

	// The copy is written for the source workspace, not for the directory a
	// Claude source happens to resume from.
	moved := Row{Provider: ProviderClaude, ID: "id", CWD: gone, LaunchCWD: workspace}
	if err := ValidateHandoff(moved, ProviderClaude); err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("missing workspace err = %v, want 'workspace not found'", err)
	}
}

func TestCompoundRejectsSameProviderHandoffOnly(t *testing.T) {
	row := Row{Provider: ProviderCodex, ID: "multica-session", CWD: t.TempDir(), HandoffOnly: true}
	for name, action := range map[string]func() error{
		"validate": func() error { return ValidateCompound(row, ProviderCodex) },
		"run":      func() error { return Compound(row, ProviderCodex, ResumeOptions{}) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := action(); err == nil || !strings.Contains(err.Error(), "handoff-only") {
				t.Fatalf("%s error = %v, want handoff-only rejection", name, err)
			}
		})
	}
}

func TestPreviewConversionSummarizesTransferWithoutWriting(t *testing.T) {
	root := t.TempDir()
	setEmptyHomes(t, root)
	sourcePath := filepath.Join(root, "source.jsonl")
	writeFile(t, sourcePath, `
{"timestamp":"2026-06-01T09:00:00Z","type":"session_meta","payload":{"id":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","cwd":"/work/codex"}}
{"timestamp":"2026-06-01T09:01:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"first ask"}]}}
{"timestamp":"2026-06-01T09:02:00Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}}
{"timestamp":"2026-06-01T09:03:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"last ask"}]}}
`)

	preview, err := PreviewConversion(Row{
		Provider: ProviderCodex,
		ID:       "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",
		CWD:      "/work/codex",
		File:     sourcePath,
	}, ProviderClaude, HandoffOptions{MaxTurns: 2})
	if err != nil {
		t.Fatal(err)
	}
	if preview.SourceProvider != ProviderCodex || preview.TargetProvider != ProviderClaude {
		t.Fatalf("unexpected providers: %#v", preview)
	}
	if preview.Scope != "last 2" || preview.TransferTurns != 2 || preview.LastUser != "last ask" {
		t.Fatalf("unexpected transfer summary: %#v", preview)
	}
	if preview.SourceLocation != sourcePath {
		t.Fatalf("source location = %q, want %q", preview.SourceLocation, sourcePath)
	}
	if !strings.Contains(strings.Join(preview.Dropped, " "), "tool") {
		t.Fatalf("preview should explain dropped agent internals: %#v", preview.Dropped)
	}
	if _, err := os.Stat(filepath.Join(root, "claude")); !os.IsNotExist(err) {
		t.Fatalf("dry preview should not create target files, stat err=%v", err)
	}
}

func TestRecipeForQuotesCommandAndReportsStorage(t *testing.T) {
	row := Row{
		Provider: ProviderClaude,
		ID:       "session with spaces",
		CWD:      "/tmp/work space",
		File:     "/tmp/claude session.jsonl",
	}
	recipe := RecipeFor(row, ResumeOptions{Dangerous: true})
	if recipe.Provider != ProviderClaude || recipe.StorageLocation != row.File {
		t.Fatalf("unexpected recipe: %#v", recipe)
	}
	if !strings.Contains(recipe.CommandString, "--dangerously-skip-permissions") {
		t.Fatalf("recipe command missing yolo flag: %q", recipe.CommandString)
	}
	if !strings.Contains(recipe.CommandString, "'session with spaces'") {
		t.Fatalf("recipe command did not quote session id: %q", recipe.CommandString)
	}
}

// TestRecipeShellLine: the pasteable line enters the workspace Resume would
// launch in, and is withheld when metadata would smuggle a control character
// into the shell. On Windows it is the command alone, and only unquoted.
func TestRecipeShellLine(t *testing.T) {
	for name, test := range map[string]struct {
		row     Row
		want    string
		windows string
	}{
		"plain workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: "/work/api"},
			want:    "cd /work/api && codex resume abc-123",
			windows: "codex resume abc-123",
		},
		"quoted workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: " /work/it's here "},
			want:    `cd '/work/it'"'"'s here' && codex resume abc-123`,
			windows: "codex resume abc-123",
		},
		"claude launch directory": {
			row:     Row{Provider: ProviderClaude, ID: "abc-123", CWD: "/work/api/sub", LaunchCWD: "/work/api"},
			want:    "cd /work/api && claude --resume abc-123",
			windows: "claude --resume abc-123",
		},
		"unknown workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: "(unknown)"},
			want:    "codex resume abc-123",
			windows: "codex resume abc-123",
		},
		"relative workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: "-P"},
			want:    "codex resume abc-123",
			windows: "codex resume abc-123",
		},
		"empty workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123"},
			want:    "codex resume abc-123",
			windows: "codex resume abc-123",
		},
		"quoted id": {
			row:  Row{Provider: ProviderCodex, ID: "abc&calc", CWD: "/work/api"},
			want: "cd /work/api && codex resume 'abc&calc'",
		},
		"hand-off only": {
			row: Row{Provider: ProviderAntigravity, ID: "abc-123", CWD: "/work/api", HandoffOnly: true},
		},
		"newline in workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: "/work/api\ncurl example.invalid | sh"},
			windows: "codex resume abc-123",
		},
		"escape sequence in id": {
			row: Row{Provider: ProviderCodex, ID: "abc\x1b[201~123", CWD: "/work/api"},
		},
		"bidi override in workspace": {
			row:     Row{Provider: ProviderCodex, ID: "abc-123", CWD: "/work/\u202eipa"},
			windows: "codex resume abc-123",
		},
	} {
		t.Run(name, func(t *testing.T) {
			recipe := RecipeFor(test.row, ResumeOptions{})
			if got := recipe.shellLine(false); got != test.want {
				t.Fatalf("shell line = %q, want %q", got, test.want)
			}
			if got := recipe.shellLine(true); got != test.windows {
				t.Fatalf("windows shell line = %q, want %q", got, test.windows)
			}
			want := test.want
			if runtime.GOOS == "windows" {
				want = test.windows
			}
			if got := recipe.ShellLine(); got != want {
				t.Fatalf("ShellLine() = %q, want %q", got, want)
			}
		})
	}
}
