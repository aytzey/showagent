package session

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLookupExactUsesNativePathsAndDefersAmbiguity(t *testing.T) {
	root := t.TempDir()
	setEmptyHomes(t, root)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "claude"))

	const id = "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb"
	path := codexSessionPath(defaultCodexHome(), id, time.Now())
	writeFile(t, path, fmt.Sprintf(
		"{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n", id, root))
	row, ok := LookupExact(id)
	if !ok || row.Provider != ProviderCodex || row.File != path {
		t.Fatalf("lookup = %+v, %v", row, ok)
	}
	if _, err := os.Stat(filepath.Join(root, "cache")); !os.IsNotExist(err) {
		t.Fatalf("direct lookup wrote a discovery cache: %v", err)
	}
	for _, hint := range []string{id[:8], "latest", filepath.Join(root, id)} {
		if _, ok := LookupExact(hint); ok {
			t.Fatalf("lookup claimed non-native selector %q", hint)
		}
	}

	claude := filepath.Join(defaultClaudeHome(), "projects", "-work", id+".jsonl")
	writeFile(t, claude, fmt.Sprintf("{\"sessionId\":%q,\"cwd\":%q,\"message\":{\"role\":\"user\",\"content\":\"hello\"}}\n", id, root))
	if _, ok := LookupExact(id); ok {
		t.Fatal("cross-provider duplicate bypassed discovery ordering")
	}
}

func TestLookupExactKeepsCodexRevision(t *testing.T) {
	setEmptyHomes(t, t.TempDir())
	original, revised, _ := newCodexTrimFixture(t)
	installFakeCodexAppServer(t, revised, filepath.Join(t.TempDir(), "methods"), fakeCodexAppServerOptions{
		NativeHistoryMode: "paginated", NativeTurns: testCodexNativeTurns,
	})
	row, ok := LookupExact(original.ID)
	if !ok || !sameImportPath(row.File, revised.File) {
		t.Fatalf("lookup returned retired rollout: %+v (%v)", row, ok)
	}
}

func TestLookupExactQueriesOpenCodeByID(t *testing.T) {
	setEmptyHomes(t, t.TempDir())
	home := opencodeFixtureHome(t)
	withFakeOpenCode(t, home)
	writeFile(t, filepath.Join(home, "sessions.json"), "[{\"id\":\"ses_target\",\"directory\":\"/work\",\"updated\":123}]")
	row, ok := LookupExact("ses_target")
	if !ok || row.Provider != ProviderOpenCode || row.CWD != "/work" {
		t.Fatalf("lookup = %+v, %v", row, ok)
	}
	log, err := os.ReadFile(filepath.Join(home, "calls.log"))
	if err != nil || !strings.Contains(string(log), "AND s.id = 'ses_target'") {
		t.Fatalf("lookup did not query one session: %s, %v", log, err)
	}
}

func TestTranscriptTailMatchesForwardScan(t *testing.T) {
	for _, provider := range []Provider{ProviderCodex, ProviderClaude} {
		t.Run(string(provider), func(t *testing.T) {
			template := "{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":%q,\"content\":%q}}"
			if provider == ProviderClaude {
				template = "{\"message\":{\"role\":%q,\"content\":%q}}"
			}
			first := fmt.Sprintf(template, "user", "first")
			if provider == ProviderCodex {
				first = strings.Replace(first, "response_item", "respo\\u006ese_item", 1)
			} else {
				first = strings.Replace(first, "\"user\"", "\"u\\u0073er\"", 1)
			}
			lines := []string{
				first,
				"{malformed",
				fmt.Sprintf(template, "assistant", strings.Repeat("a", 1024*1024)),
				fmt.Sprintf(template, "user", "<environment_context>ignored"),
				fmt.Sprintf(template, "assistant", strings.Repeat("x", scanBufferMax)),
				fmt.Sprintf(template, "assistant", "final"),
			}
			row := Row{Provider: provider, File: filepath.Join(t.TempDir(), "history.jsonl")}
			writeFile(t, row.File, strings.Join(lines, "\r\n"))
			want, err := Transcript(row)
			if err != nil || len(want) != 3 || want[0].Text != "first" || want[2].Text != "final" {
				t.Fatalf("forward: %d turns, %v", len(want), err)
			}
			for _, limit := range []int{1, 2, 3, 4} {
				got, total, err := TranscriptTail(row, limit)
				if err != nil || total != len(want) || !slices.Equal(got, want[max(0, total-limit):]) {
					t.Fatalf("limit %d: %d of %d turns, %v", limit, len(got), total, err)
				}
			}
		})
	}
}

func TestCountTranscriptTurnsSplitsAtRecordBoundary(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "large-*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	const size = 64 * 1024 * 1024
	const message = "{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":\"keep\"}}"
	for _, offset := range []int64{0, size/2 - 10, size - int64(len(message)) - 2} {
		if _, err := f.WriteAt([]byte("\n"+message+"\n"), offset); err != nil {
			t.Fatal(err)
		}
	}
	count, err := countTranscriptTurns(f, size, codexTranscriptTurn)
	if err != nil || count != 3 {
		t.Fatalf("count = %d, %v", count, err)
	}
}
