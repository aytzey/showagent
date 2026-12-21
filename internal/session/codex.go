package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// codexProvider adapts the Codex CLI's rollout-*.jsonl session stores to the
// provider registry.
type codexProvider struct{}

func (codexProvider) Name() Provider      { return ProviderCodex }
func (codexProvider) DisplayName() string { return "Codex" }
func (codexProvider) CommandName() string { return "codex" }
func (codexProvider) Home() string        { return defaultCodexHome() }

func (p codexProvider) ScanTargets() []ScanTarget {
	return codexScanTargets(p.Home())
}

func (p codexProvider) Discover() []Row {
	return discoverCodex(p.Home())
}

func (p codexProvider) DiscoverContext(ctx context.Context, emit func([]Row)) []Row {
	return discoverCodexContext(ctx, p.Home(), emit)
}

func (codexProvider) ResumeArgs(row Row, options ResumeOptions) []string {
	command := []string{"codex", "resume"}
	// ponytail: file size conservatively predicts oversized daemon history replies;
	// inspect reply size if smaller rollouts also hit the transport limit.
	if info, err := os.Stat(row.File); err == nil && info.Size() >= 64<<20 && codexNoDaemon() {
		command = append(command, "--no-daemon")
	}
	if options.Dangerous {
		command = append(command, "--dangerously-bypass-approvals-and-sandbox")
	}
	return append(command, row.ID)
}

// codexNoDaemon reports whether the installed codex accepts --no-daemon
// (added in 0.156); older CLIs reject the unknown flag and would not resume.
// shortcut: cached per process, so a long-running `showagent mcp` keeps the
// first answer until restarted; re-probe if codex upgrades mid-session matter.
var codexNoDaemon = sync.OnceValue(probeCodexNoDaemon)

func probeCodexNoDaemon() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "codex", "resume", "--help").Output()
	return err == nil && strings.Contains(string(output), "--no-daemon")
}

func (p codexProvider) CompoundArgs(row Row, options ResumeOptions, prompt string) []string {
	return append(p.ResumeArgs(row, options), prompt)
}

// Delete shells out to the codex CLI so codex can keep its own bookkeeping
// (history metadata) consistent instead of us unlinking the rollout file.
func (codexProvider) Delete(row Row) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	command := exec.CommandContext(ctx, "codex", "delete", "--force", row.ID)
	if info, err := os.Stat(row.CWD); err == nil && info.IsDir() {
		command.Dir = row.CWD
	}
	if output, err := command.CombinedOutput(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("codex delete timed out after 30s: %w", ctx.Err())
		}
		return fmt.Errorf("codex delete failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (codexProvider) Transcript(row Row) ([]Turn, error) {
	if !row.HandoffOnly && codexIsRevisionPath(row.File) {
		return codexRevisionTranscript(row)
	}
	return codexTranscript(row.File)
}

func (codexProvider) WriteConverted(source Row, turns []Turn) (Row, error) {
	return writeCodexConverted(source, turns)
}

type codexLine struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type codexSessionMeta struct {
	ID             string          `json:"id"`
	CWD            string          `json:"cwd"`
	Source         json.RawMessage `json:"source"`
	ThreadSource   string          `json:"thread_source"`
	ParentThreadID string          `json:"parent_thread_id"`
}

type codexTurnContext struct {
	CWD string `json:"cwd"`
}

type codexMessagePayload struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content any    `json:"content"`
}

func discoverCodex(codexHome string) []Row {
	return discoverCodexContext(context.Background(), codexHome, nil)
}

func discoverCodexContext(ctx context.Context, codexHome string, emit func([]Row)) []Row {
	// Multica keeps daemon-managed Codex conversations in per-agent/issue
	// stores beside the user's ordinary sessions so native Codex does not index
	// thousands of task threads. Showagent is the explicit cross-agent history
	// browser, so include both roots here and make those local task contexts
	// available for branch/convert/transcript handoff as well.
	var rows []Row
	multicaRoot := filepath.Join(codexHome, "multica-sessions")
	for _, target := range codexScanTargets(codexHome) {
		if ctx.Err() != nil {
			break
		}
		var discovered []Row
		if target.Path == multicaRoot {
			discovered = parseRowsCached(discoveryCacheKey("codex", target.Path), jsonlPaths(target.Path), parseCodex)
			for index := range discovered {
				discovered[index].HandoffOnly = true
			}
		} else {
			discovered = discoverCodexRevisions(ctx, target.Path, emit)
		}
		rows = append(rows, discovered...)
	}
	return rows
}

func codexScanTargets(codexHome string) []ScanTarget {
	return []ScanTarget{
		{Provider: ProviderCodex, Path: filepath.Join(codexHome, "sessions"), EnvVar: "CODEX_HOME"},
		{Provider: ProviderCodex, Path: filepath.Join(codexHome, "multica-sessions"), EnvVar: "CODEX_HOME"},
	}
}

func parseCodex(path string) (Row, bool) {
	id, cwd, firstUser := scanCodexStart(path)
	if id == "" {
		return Row{}, false
	}

	tail := scanCodexTail(path)
	if tail.cwd != "" {
		cwd = tail.cwd
	}
	lastAt, ok := tail.lastAt, tail.hasTimestamp
	if !ok {
		lastAt, ok = fallbackMTime(path)
	}
	if !ok {
		return Row{}, false
	}

	if cwd == "" {
		cwd = "(unknown cwd)"
	}

	return Row{
		Provider:  ProviderCodex,
		ID:        id,
		LastAt:    lastAt,
		CWD:       cwd,
		LaunchCWD: cwd,
		File:      path,
		FirstUser: firstUser,
		LastUser:  tail.lastUser,
	}, true
}

// Skip tool output and other unrelated records before decoding large payloads.
// Escaped discriminators still go through the normal JSON checks.
func codexPreviewCandidate(line []byte, metadata string) bool {
	return bytes.Contains(line, []byte(metadata)) || bytes.Contains(line, []byte(`"user"`)) ||
		bytes.Contains(line, []byte(`\u00`))
}

func scanCodexStart(path string) (string, string, string) {
	id := sessionIDFromPath(path)
	cwd := ""
	firstUser := ""

	file, err := os.Open(path)
	if err != nil {
		return "", "", ""
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), scanBufferMax)
	metaSeen := false
	for scanner.Scan() {
		line := scanner.Bytes()
		if !codexPreviewCandidate(line, `"session_meta"`) {
			continue
		}

		var record codexLine
		if err := json.Unmarshal(line, &record); err != nil {
			continue
		}

		switch record.Type {
		case "session_meta":
			var meta codexSessionMeta
			if json.Unmarshal(record.Payload, &meta) == nil {
				if codexMetaIsSubagent(meta) {
					return "", "", ""
				}
				metaSeen = true
				if meta.ID != "" {
					id = meta.ID
				}
				if meta.CWD != "" {
					cwd = meta.CWD
				}
			}
		case "response_item":
			if firstUser == "" {
				if role, text := codexMessage(record.Payload); role == "user" && usefulUserText(text) {
					firstUser = cleanPreviewText(text)
				}
			}
		}
		if metaSeen && firstUser != "" {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		// Deliberate skip: a file we cannot scan to the end (read error, or
		// a single line beyond scanBufferMax) is dropped from discovery
		// instead of being shown half-parsed. Transcript readers skip such
		// lines instead (see scanLines).
		return "", "", ""
	}

	return id, cwd, firstUser
}

func codexMetaIsSubagent(meta codexSessionMeta) bool {
	if meta.ParentThreadID != "" || meta.ThreadSource == "subagent" {
		return true
	}
	var source struct {
		Subagent *json.RawMessage `json:"subagent"`
	}
	return json.Unmarshal(meta.Source, &source) == nil && source.Subagent != nil
}

type codexTail struct {
	cwd          string
	lastUser     string
	lastAt       time.Time
	hasTimestamp bool
}

// scanCodexTail collects all tail-owned metadata in one reverse pass. Modern
// Codex files place turn_context and timestamped response records near the
// end, so even a 100 MiB rollout normally costs one 64 KiB block instead of
// three full-file scans.
func scanCodexTail(path string) codexTail {
	var tail codexTail
	_ = reverseLineBytes(path, func(line []byte) bool {
		line = bytes.TrimSpace(line)
		if !tail.hasTimestamp {
			tail.lastAt, tail.hasTimestamp = timestampFromLine(string(line))
		}
		if !codexPreviewCandidate(line, `"turn_context"`) {
			return true
		}

		var record codexLine
		if err := json.Unmarshal(line, &record); err != nil {
			return true
		}
		switch record.Type {
		case "turn_context":
			if tail.cwd == "" {
				var turnContext codexTurnContext
				if json.Unmarshal(record.Payload, &turnContext) == nil {
					tail.cwd = strings.TrimSpace(turnContext.CWD)
				}
			}
		case "response_item":
			if tail.lastUser == "" {
				role, text := codexMessage(record.Payload)
				if role == "user" && usefulUserText(text) {
					tail.lastUser = cleanPreviewText(text)
				}
			}
		}
		return !tail.hasTimestamp || tail.cwd == "" || tail.lastUser == ""
	})
	return tail
}

func codexMessage(raw json.RawMessage) (string, string) {
	var payload codexMessagePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", ""
	}
	if payload.Type != "message" {
		return "", ""
	}
	return payload.Role, cleanTranscriptText(textFromContent(payload.Content))
}
