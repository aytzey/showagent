package session

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ProviderAngelX Provider = "angelx"
const angelXSchema = "angel-project-session/v1"

type angelXProvider struct{}

func (angelXProvider) Name() Provider { return ProviderAngelX }

func (angelXProvider) DisplayName() string { return "AngelX" }

func (angelXProvider) CommandName() string { return "angelX" }

func (angelXProvider) Home() string {
	if home := os.Getenv("ANGELX_HOME"); home != "" {
		return expandHome(home)
	}
	return filepath.Join(homeDir(), ".angelX")
}

func (p angelXProvider) sessions() string { return filepath.Join(p.Home(), "sessions") }

func (p angelXProvider) ScanTargets() []ScanTarget {
	return []ScanTarget{{Provider: ProviderAngelX, Path: p.sessions(), EnvVar: "ANGELX_HOME"}}
}

func (p angelXProvider) Discover() []Row {
	root := p.sessions()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && nativeLookupID.MatchString(id) && e.Type().IsRegular() {
			paths = append(paths, filepath.Join(root, e.Name()))
		}
	}
	return parseRowsCached(discoveryCacheKey(string(p.Name()), root), paths, parseAngelX)
}

func (p angelXProvider) ResumeArgs(row Row, options ResumeOptions) []string {
	args := []string{p.CommandName()}
	if options.Dangerous {
		args = append(args, "--yolo")
	}
	return append(args, "--workspace", row.CWD, "--resume", row.ID)
}

// AngelX rejects --prompt combined with --resume.
func (angelXProvider) CompoundArgs(Row, ResumeOptions, string) []string { return nil }

func (p angelXProvider) Delete(row Row) error {
	if !nativeLookupID.MatchString(row.ID) || row.File != filepath.Join(p.sessions(), row.ID+".json") {
		return fmt.Errorf("unexpected AngelX session path %q", row.File)
	}
	if _, _, err := readAngelX(row.File); err != nil {
		return err
	}
	return os.Remove(row.File)
}

type angelXSession struct {
	Schema     string          `json:"schema"`
	Workspace  string          `json:"workspace"`
	ProjectKey string          `json:"project_key"`
	History    []angelXMessage `json:"history"`
}

type angelXMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Empty in new sessions. Never replay tool state, attachments or book memory.
	Attachments []json.RawMessage `json:"attachments"`
	ToolCalls   []json.RawMessage `json:"tool_calls"`
	ToolCallID  *string           `json:"tool_call_id"`
}

func readAngelX(path string) (angelXSession, time.Time, error) {
	var s angelXSession
	info, err := os.Lstat(path)
	if err != nil {
		return s, time.Time{}, err
	}
	if !info.Mode().IsRegular() {
		return s, time.Time{}, fmt.Errorf("not an AngelX session file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return s, time.Time{}, err
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, time.Time{}, err
	}
	if s.Schema != angelXSchema || !filepath.IsAbs(s.Workspace) || s.History == nil {
		return s, time.Time{}, fmt.Errorf("invalid or unsupported AngelX session: %s", path)
	}
	return s, info.ModTime(), nil
}

func (s angelXSession) turns() []Turn {
	var turns []Turn
	for _, m := range s.History {
		if m.Role != "User" && m.Role != "Assistant" {
			continue
		}
		role, text := strings.ToLower(m.Role), cleanTranscriptText(m.Content)
		if keepTranscriptTurn(role, text) {
			turns = append(turns, Turn{Role: role, Text: text})
		}
	}
	return turns
}

func parseAngelX(path string) (Row, bool) {
	s, mtime, err := readAngelX(path)
	if err != nil {
		return Row{}, false
	}
	turns := s.turns()
	if len(turns) == 0 {
		return Row{}, false
	}
	first, last := userPreviewFromTurns(turns)
	return Row{Provider: ProviderAngelX, ID: strings.TrimSuffix(filepath.Base(path), ".json"), File: path, CWD: s.Workspace, LaunchCWD: s.Workspace, LastAt: mtime, FirstUser: first, LastUser: last}, true
}

func (angelXProvider) Transcript(row Row) ([]Turn, error) {
	s, _, err := readAngelX(row.File)
	if err != nil {
		return nil, err
	}
	return s.turns(), nil
}

func (p angelXProvider) WriteConverted(source Row, turns []Turn) (Row, error) {
	cwd := source.CWD
	if !filepath.IsAbs(cwd) {
		return Row{}, fmt.Errorf("AngelX needs an absolute workspace path")
	}
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	s := angelXSession{Schema: angelXSchema, Workspace: cwd, ProjectKey: angelXProjectKey(cwd)}
	for _, t := range turns {
		role := "User"
		if t.Role == "assistant" {
			role = "Assistant"
		} else if t.Role != "user" {
			return Row{}, fmt.Errorf("unsupported AngelX role %q", t.Role)
		}
		s.History = append(s.History, angelXMessage{Role: role, Content: t.Text, Attachments: []json.RawMessage{}, ToolCalls: []json.RawMessage{}})
	}
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return Row{}, err
	}
	now := time.Now()
	id := fmt.Sprintf("%d-%d-%d", now.UnixMilli(), os.Getpid(), binary.LittleEndian.Uint32(suffix[:]))
	path := filepath.Join(p.sessions(), id+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Row{}, err
	}
	if err := writeFileAtomic(path, func(f *os.File) error { return json.NewEncoder(f).Encode(s) }); err != nil {
		return Row{}, err
	}
	first, last := userPreviewFromTurns(turns)
	return Row{Provider: ProviderAngelX, ID: id, File: path, CWD: cwd, LaunchCWD: cwd, LastAt: now, FirstUser: first, LastUser: last}, nil
}

// AngelX 0.2.10 binds a session to its canonical workspace. The v1 key
// uses an ASCII slug and Rust DefaultHasher on the UTF-8 path as a str.
func angelXProjectKey(cwd string) string {
	slug := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, cwd)
	slug = strings.Trim(slug, "-")
	return fmt.Sprintf("%s-%016x", slug[:min(60, len(slug))], angelXWorkspaceHash(cwd))
}

// Rust's Hash for str appends 0xff before zero-key SipHash-1-3.
func angelXWorkspaceHash(cwd string) uint64 {
	v0, v1 := uint64(0x736f6d6570736575), uint64(0x646f72616e646f6d)
	v2, v3 := uint64(0x6c7967656e657261), uint64(0x7465646279746573)
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13) ^ v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16) ^ v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21) ^ v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17) ^ v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	data := []byte(cwd + "\xff")
	last := uint64(len(data)) << 56
	for len(data) >= 8 {
		m := binary.LittleEndian.Uint64(data)
		v3 ^= m
		round()
		v0 ^= m
		data = data[8:]
	}
	for i, b := range data {
		last |= uint64(b) << (8 * i)
	}
	v3 ^= last
	round()
	v0 ^= last
	v2 ^= 0xff
	for range 3 {
		round()
	}
	return v0 ^ v1 ^ v2 ^ v3
}
