package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type claudeOwner struct {
	Type, SessionID, Via, AccountUUID, OrganizationUUID string
}

// Claude Code 2.1.341 claims an ownerless transcript on interactive resume.
// Only migrate on a confirmed mismatch in the CLI's active project store.
func prepareClaudeResume(row Row) error {
	var owner claudeOwner
	err := reverseLines(row.File, func(line string) bool {
		if !strings.Contains(line, "session-owner") {
			return true
		}
		var record claudeOwner
		if json.Unmarshal([]byte(line), &record) != nil || record.Type != "session-owner" {
			return true
		}
		if record.SessionID == row.ID {
			owner = record
		}
		return false
	})
	if err != nil || owner.Via != "login" || owner.AccountUUID == "" || owner.OrganizationUUID == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "claude", "auth", "status", "--json")
	cmd.Dir = row.resumeCWD()
	configureCommandCancellation(cmd)
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	var auth struct {
		LoggedIn                             bool
		AuthMethod, OrgID, ProjectsDirectory string
	}
	if err != nil || json.Unmarshal(output, &auth) != nil || !auth.LoggedIn ||
		auth.AuthMethod != "claude.ai" || auth.OrgID == "" || auth.OrgID == owner.OrganizationUUID ||
		!samePath(auth.ProjectsDirectory, filepath.Dir(filepath.Dir(row.File))) ||
		!claudeMoveApproved(owner, auth.OrgID) {
		return nil
	}
	backup, err := moveClaudeSession(row, owner)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(os.Stderr, "showagent: resuming with the current Claude organization. Original saved to %s\n", SafeDisplayText(backup))
	return nil
}

// Honor only the exact source-to-destination move approved in Claude Code.
func claudeMoveApproved(owner claudeOwner, orgID string) bool {
	home := defaultClaudeHome()
	path := filepath.Join(home, ".claude.json")
	if samePath(home, filepath.Join(homeDir(), ".claude")) && os.Getenv("CLAUDE_CONFIG_DIR") == "" {
		path = filepath.Join(homeDir(), ".claude.json")
	}
	data, err := os.ReadFile(path)
	var config struct {
		OAuthAccount         struct{ AccountUUID, OrganizationUUID string }
		ApprovedAccountMoves map[string]bool
	}
	if err != nil || json.Unmarshal(data, &config) != nil {
		return false
	}
	current := config.OAuthAccount
	if current.AccountUUID == "" || current.OrganizationUUID != orgID {
		return false
	}
	move := fmt.Sprintf("login:%s:%s>login:%s:%s", owner.AccountUUID, owner.OrganizationUUID, current.AccountUUID, orgID)
	return config.ApprovedAccountMoves[move]
}

func checkClaudeSessionClosed(id string) error {
	paths, err := filepath.Glob(filepath.Join(defaultClaudeHome(), "sessions", "*.json"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		var active struct {
			SessionID string
			PID       int
		}
		if err != nil || json.Unmarshal(data, &active) != nil || active.SessionID != id || active.PID <= 0 {
			continue
		}
		process, err := os.FindProcess(active.PID)
		if err == nil {
			err = process.Signal(syscall.Signal(0))
			_ = process.Release()
			if !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
				return errors.New("close the running Claude session before switching organizations")
			}
		}
	}
	return nil
}

func moveClaudeSession(row Row, owner claudeOwner) (string, error) {
	adapter, err := sessionTrimAdapter(row)
	if err != nil {
		return "", err
	}
	path, err := trimPath(row, adapter)
	if err != nil {
		return "", err
	}
	file, err := openTrimWriter(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	before, err := trimStamp(path, file)
	if err != nil {
		return "", err
	}
	if err := checkClaudeSessionClosed(row.ID); err != nil {
		return "", err
	}
	backup, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".showagent-*.bak")
	if err != nil {
		return "", err
	}
	err = writeFileAtomicWith(path, func(dst *os.File) error {
		if err := copyClaudeHistory(io.TeeReader(file, backup), dst, row.ID, owner); err != nil {
			return err
		}
		if err := backup.Sync(); err != nil {
			return err
		}
		return backup.Close()
	}, func(from, to string) error {
		if err := checkClaudeSessionClosed(row.ID); err != nil {
			return err
		}
		if current, err := trimStamp(path, file); err != nil || current != before {
			return errors.New("the Claude session changed during organization switch")
		}
		return replaceTrimFile(from, to)
	})
	if err != nil {
		_ = backup.Close()
		_ = os.Remove(backup.Name())
		return "", err
	}
	return backup.Name(), nil
}

func copyClaudeHistory(src io.Reader, dst io.Writer, id string, owner claudeOwner) error {
	reader := bufio.NewReader(src)
	foundOwner := false
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if len(line) == 0 {
			break
		}
		var record claudeOwner
		if len(bytes.TrimSpace(line)) > 0 {
			if json.Unmarshal(line, &record) != nil || record.Type == "" {
				return errors.New("malformed Claude session record")
			}
			if record.SessionID != "" && record.SessionID != id {
				return errors.New("the Claude history contains another session")
			}
		}
		switch record.Type {
		case "session-owner":
			if record != owner {
				return errors.New("the Claude history has conflicting owners")
			}
			foundOwner = true
			continue
		case "api-request", "api-request-blob", "api-request-shape", "api-request-route":
			// These replay records can contain copies of signed thinking.
			continue
		case "assistant":
			line, err = withoutClaudeThinking(line)
			if err != nil {
				return err
			}
		}
		if _, err := dst.Write(line); err != nil {
			return err
		}
	}
	if !foundOwner {
		return errors.New("the Claude session owner changed during resume")
	}
	return nil
}

func withoutClaudeThinking(line []byte) ([]byte, error) {
	var record map[string]any
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.UseNumber()
	if err := decoder.Decode(&record); err != nil {
		return nil, err
	}
	message, ok := record["message"].(map[string]any)
	if !ok {
		return nil, errors.New("invalid Claude assistant message")
	}
	delete(record, "requestRef")
	delete(record, "apiBlockIndex")
	delete(record, "thinkingDisplay")
	delete(record, "thinkingDurationMs")
	if blocks, ok := message["content"].([]any); ok {
		// Keep the UUID even for thinking-only fragments. Compaction and
		// parent links refer to those records throughout the conversation.
		kept := blocks[:0]
		for _, block := range blocks {
			object, _ := block.(map[string]any)
			if object["type"] != "thinking" && object["type"] != "redacted_thinking" {
				kept = append(kept, block)
			}
		}
		message["content"] = kept
	}
	data, err := json.Marshal(record)
	return append(data, '\n'), err
}
