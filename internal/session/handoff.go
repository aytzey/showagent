package session

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Turn struct {
	Role string
	Text string
}

type HandoffOptions struct {
	MaxTurns int
	// ThroughUser and BeforeUser are one-based user message numbers that end
	// the copy early: through keeps the message as the last turn, before stops
	// at the turn in front of it. At most one is set; zero keeps the
	// conversation's end.
	ThroughUser int
	BeforeUser  int
}

func (o HandoffOptions) Label() string {
	var label string
	switch {
	case o.ThroughUser > 0:
		label = fmt.Sprintf("through user #%d", o.ThroughUser)
	case o.BeforeUser > 0:
		label = fmt.Sprintf("before user #%d", o.BeforeUser)
	case o.MaxTurns > 0:
		return fmt.Sprintf("last %d", o.MaxTurns)
	default:
		return "all"
	}
	if o.MaxTurns > 0 {
		label += fmt.Sprintf(" · last %d", o.MaxTurns)
	}
	return label
}

func (o HandoffOptions) apply(turns []Turn) ([]Turn, error) {
	if o.ThroughUser < 0 || o.BeforeUser < 0 {
		return nil, fmt.Errorf("user message number must be positive")
	}
	if o.ThroughUser > 0 && o.BeforeUser > 0 {
		return nil, fmt.Errorf("a copy ends either on a user message or before one, not both")
	}
	if number := max(o.ThroughUser, o.BeforeUser); number > 0 {
		users, end := 0, -1
		for index, turn := range turns {
			if turn.Role != "user" {
				continue
			}
			if users++; users == number {
				end = index
				break
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("user message #%d is not in this session", number)
		}
		if o.ThroughUser > 0 {
			end++
		}
		if end == 0 {
			return nil, fmt.Errorf("nothing comes before user message #%d, so there is nothing to copy", number)
		}
		turns = turns[:end]
	}
	if o.MaxTurns <= 0 || len(turns) <= o.MaxTurns {
		return turns, nil
	}
	return turns[len(turns)-o.MaxTurns:], nil
}

type UserMessage struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
	// Turns is the message's position in the conversation: how many user and
	// assistant turns a copy ending on it keeps.
	Turns    int `json:"-"`
	textHash [sha256.Size]byte
}

func newUserMessage(number, turns int, text string) UserMessage {
	return UserMessage{Number: number, Text: RedactTranscriptText(text), Turns: turns, textHash: sha256.Sum256([]byte(text))}
}

// SameBoundary checks that a trim preview still refers to the message shown
// in a chooser, including differences hidden by display redaction.
func (m UserMessage) SameBoundary(other UserMessage) bool {
	return m.Number == other.Number && m.Turns == other.Turns && m.textHash == other.textHash
}

// RecentUserMessageLimit is how many user messages a listing returns unless
// the caller asks for every one.
const RecentUserMessageLimit = 30

// UserMessages returns redacted user messages, newest first. Their numbers are
// absolute, so appending messages cannot shift a chosen continuation point.
// olderThan keeps only the messages numbered below it and limit caps how many
// are returned; zero disables either. total counts every transferable turn.
func UserMessages(row Row, olderThan, limit int) (messages []UserMessage, total int, err error) {
	turns, err := Transcript(row)
	if err != nil {
		return nil, 0, err
	}
	users := 0
	for _, turn := range turns {
		if turn.Role == "user" {
			users++
		}
	}
	messages = []UserMessage{}
	for index := len(turns) - 1; index >= 0 && (limit <= 0 || len(messages) < limit); index-- {
		if turns[index].Role != "user" {
			continue
		}
		if olderThan <= 0 || users < olderThan {
			messages = append(messages, newUserMessage(users, index+1, turns[index].Text))
		}
		users--
	}
	return messages, len(turns), nil
}

// RecentUserMessages returns the newest RecentUserMessageLimit user messages.
func RecentUserMessages(row Row) ([]UserMessage, error) {
	messages, _, err := UserMessages(row, 0, RecentUserMessageLimit)
	return messages, err
}

func Convert(row Row, target Provider, options HandoffOptions) (Row, error) {
	if err := conversionTargetError(target); err != nil {
		return Row{}, err
	}
	turns, err := Transcript(row)
	if err != nil {
		return Row{}, err
	}
	turns, err = options.apply(turns)
	if err != nil {
		return Row{}, err
	}
	if len(turns) == 0 {
		return Row{}, fmt.Errorf("source session has no transferable user or assistant turns")
	}

	impl, ok := providerFor(target)
	if !ok {
		return Row{}, fmt.Errorf("unsupported target provider %q", target)
	}
	return impl.WriteConverted(row, turns)
}

func Transcript(row Row) ([]Turn, error) {
	impl, ok := providerFor(row.Provider)
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q", row.Provider)
	}
	return impl.Transcript(row)
}

func codexTranscript(path string) ([]Turn, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return readCodexTranscript(file)
}

func readCodexTranscript(reader io.Reader) ([]Turn, error) {
	var turns []Turn
	err := scanLines(reader, func(line []byte) {
		var record codexLine
		if err := json.Unmarshal(line, &record); err != nil || record.Type != "response_item" {
			return
		}
		role, text := codexMessage(record.Payload)
		if keepTranscriptTurn(role, text) {
			turns = append(turns, Turn{Role: role, Text: text})
		}
	})
	if err != nil {
		return nil, err
	}
	return turns, nil
}

func claudeTranscript(path string) ([]Turn, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	var turns []Turn
	err = scanLines(file, func(line []byte) {
		var record claudeRecord
		if err := json.Unmarshal(line, &record); err != nil || record.Message == nil {
			return
		}
		role := record.Message.Role
		text := cleanTranscriptText(textFromContent(record.Message.Content))
		if keepTranscriptTurn(role, text) {
			turns = append(turns, Turn{Role: role, Text: text})
		}
	})
	if err != nil {
		return nil, err
	}
	return turns, nil
}

func keepTranscriptTurn(role, text string) bool {
	if role != "user" && role != "assistant" {
		return false
	}
	if role == "user" && !usefulUserText(text) {
		return false
	}
	return strings.TrimSpace(text) != ""
}

// writeFileAtomic writes path by streaming into a temp file in the
// destination directory, fsyncing, and renaming into place. Converted
// sessions land inside another tool's session store, so a crash mid-write
// must never leave a partial file that the other tool could try to load.
func writeFileAtomic(path string, write func(*os.File) error) error {
	return writeFileAtomicWith(path, write, os.Rename)
}

// publish moves the synced replacement into place and may first check that
// the original still matches the snapshot being replaced.
func writeFileAtomicWith(path string, write func(*os.File) error, publish func(string, string) error) error {
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp session file: %w", err)
	}
	defer func() {
		_ = temp.Close()
		_ = os.Remove(temp.Name())
	}()

	if err := write(temp); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := temp.Chmod(0o600); err != nil {
		return fmt.Errorf("chmod %s: %w", temp.Name(), err)
	}
	if err := temp.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", temp.Name(), err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", temp.Name(), err)
	}
	if err := publish(temp.Name(), path); err != nil {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	if runtime.GOOS != "windows" {
		if directory, err := os.Open(filepath.Dir(path)); err == nil {
			_ = directory.Sync()
			_ = directory.Close()
		}
	}
	return nil
}

func writeCodexConverted(source Row, turns []Turn) (Row, error) {
	sessionID, err := newUUID()
	if err != nil {
		return Row{}, err
	}

	now := time.Now()
	path := codexSessionPath(defaultCodexHome(), sessionID, now)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Row{}, err
	}

	start := now.UTC()
	if err := writeFileAtomic(path, func(file *os.File) error {
		encoder := json.NewEncoder(file)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(map[string]any{
			"timestamp": start.Format(time.RFC3339Nano),
			"type":      "session_meta",
			"payload": map[string]any{
				"id":             sessionID,
				"timestamp":      start.Format(time.RFC3339Nano),
				"cwd":            source.CWD,
				"originator":     "showagent",
				"cli_version":    "showagent",
				"source":         "cli",
				"thread_source":  "user",
				"model_provider": "openai",
			},
		}); err != nil {
			return err
		}

		for index, turn := range turns {
			timestamp := start.Add(time.Duration(index+1) * time.Millisecond).Format(time.RFC3339Nano)
			contentType := "output_text"
			if turn.Role == "user" {
				contentType = "input_text"
			}
			if err := encoder.Encode(map[string]any{
				"timestamp": timestamp,
				"type":      "response_item",
				"payload": map[string]any{
					"type": "message",
					"role": turn.Role,
					"content": []map[string]string{{
						"type": contentType,
						"text": turn.Text,
					}},
				},
			}); err != nil {
				return err
			}
			// Codex stores model context as response_item messages, but its
			// thread history and session preview read user_message/agent_message
			// events. Keep both views of the same transferable text. Legacy
			// message events support implicit turns without inventing task state.
			// Verified against openai/codex rust-v0.153.3:
			// app-server-protocol/src/protocol/thread_history.rs and rollout/src/list.rs.
			eventType := "agent_message"
			if turn.Role == "user" {
				eventType = "user_message"
			}
			if err := encoder.Encode(map[string]any{
				"timestamp": timestamp,
				"type":      "event_msg",
				"payload": map[string]string{
					"type":    eventType,
					"message": turn.Text,
				},
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Row{}, err
	}

	firstUser, lastUser := userPreviewFromTurns(turns)
	return Row{
		Provider:  ProviderCodex,
		ID:        sessionID,
		LastAt:    start.Add(time.Duration(len(turns)) * time.Millisecond),
		CWD:       source.CWD,
		LaunchCWD: source.CWD,
		File:      path,
		FirstUser: firstUser,
		LastUser:  lastUser,
	}, nil
}

func writeClaudeConverted(claudeHome string, source Row, turns []Turn) (Row, error) {
	sessionID, err := newUUID()
	if err != nil {
		return Row{}, err
	}

	now := time.Now().UTC()
	path := claudeSessionPath(claudeHome, source.CWD, sessionID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Row{}, err
	}

	if err := writeFileAtomic(path, func(file *os.File) error {
		encoder := json.NewEncoder(file)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(map[string]any{
			"type":           "permission-mode",
			"permissionMode": "default",
			"sessionId":      sessionID,
		}); err != nil {
			return err
		}

		var parent any
		for index, turn := range turns {
			messageID, err := newUUID()
			if err != nil {
				return err
			}
			record := map[string]any{
				"parentUuid":  parent,
				"isSidechain": false,
				"type":        turn.Role,
				"uuid":        messageID,
				"timestamp":   now.Add(time.Duration(index+1) * time.Millisecond).Format(time.RFC3339Nano),
				"userType":    "external",
				"entrypoint":  "cli",
				"cwd":         source.CWD,
				"sessionId":   sessionID,
				"version":     "showagent",
			}
			if turn.Role == "user" {
				record["message"] = map[string]any{
					"role":    "user",
					"content": turn.Text,
				}
				record["permissionMode"] = "default"
			} else {
				record["requestId"] = syntheticClaudeAPIID("req", messageID)
				record["message"] = map[string]any{
					"id":            syntheticClaudeAPIID("msg", messageID),
					"type":          "message",
					"role":          "assistant",
					"model":         "<synthetic>",
					"content":       []map[string]string{{"type": "text", "text": turn.Text}},
					"stop_reason":   "end_turn",
					"stop_sequence": nil,
					"usage":         map[string]any{},
				}
			}
			if err := encoder.Encode(record); err != nil {
				return err
			}
			parent = messageID
		}
		return nil
	}); err != nil {
		return Row{}, err
	}

	firstUser, lastUser := userPreviewFromTurns(turns)
	return Row{
		Provider:  ProviderClaude,
		ID:        sessionID,
		LastAt:    now.Add(time.Duration(len(turns)) * time.Millisecond),
		CWD:       source.CWD,
		LaunchCWD: source.CWD,
		File:      path,
		FirstUser: firstUser,
		LastUser:  lastUser,
	}, nil
}

func syntheticClaudeAPIID(prefix string, uuid string) string {
	return prefix + "_" + strings.ReplaceAll(uuid, "-", "")
}

func codexSessionPath(codexHome string, sessionID string, now time.Time) string {
	local := now.Local()
	return filepath.Join(
		codexHome,
		"sessions",
		local.Format("2006"),
		local.Format("01"),
		local.Format("02"),
		fmt.Sprintf("rollout-%s-%s.jsonl", local.Format("2006-01-02T15-04-05"), sessionID),
	)
}

func claudeSessionPath(claudeHome string, cwd string, sessionID string) string {
	return filepath.Join(claudeHome, "projects", claudeProjectDir(cwd), sessionID+".jsonl")
}

func claudeProjectDir(cwd string) string {
	clean := filepath.Clean(strings.TrimSpace(cwd))
	if clean == "" || clean == "." || strings.HasPrefix(clean, "(") {
		return "-unknown-cwd"
	}
	// Claude Code names project directories by replacing every character that
	// is not [a-zA-Z0-9] with "-" (spaces, dots, parentheses and non-ASCII
	// letters all become dashes). Writing anywhere else produces sessions the
	// claude CLI cannot resume, so mirror its rule exactly.
	var b strings.Builder
	b.Grow(len(clean))
	for _, r := range clean {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	value := b.String()
	// A slug of only dashes carries no identity, and the alphanumeric filter
	// already makes path escapes (.., separators) impossible.
	if strings.Trim(value, "-") == "" {
		return "-unknown-cwd"
	}
	return value
}

func userPreviewFromTurns(turns []Turn) (string, string) {
	firstUser := ""
	lastUser := ""
	for _, turn := range turns {
		if turn.Role != "user" {
			continue
		}
		preview := cleanPreviewText(turn.Text)
		if preview == "" {
			continue
		}
		if firstUser == "" {
			firstUser = preview
		}
		lastUser = preview
	}
	return firstUser, lastUser
}

func newUUID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:]), nil
}
