package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	list "charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"github.com/aytzey/showagent/internal/session"
)

func selectedFromModel(t *testing.T, value tea.Model) *Selection {
	t.Helper()
	switch m := value.(type) {
	case model:
		return m.selected
	case *model:
		return m.selected
	default:
		t.Fatalf("unexpected model type %T", value)
		return nil
	}
}

func asModel(t *testing.T, value tea.Model) model {
	t.Helper()
	m, ok := value.(model)
	if !ok {
		t.Fatalf("unexpected model type %T", value)
	}
	return m
}

func sizedModel(rows []session.Row) model {
	m := newModel(rows)
	m.width = 110
	m.height = 36
	m.resizeList()
	return m
}

// withFakeCommands puts executable stand-ins for the named provider CLIs on a
// temp PATH, so availability checks stay hermetic no matter what the host has
// installed.
func withFakeCommands(t *testing.T, names ...string) {
	t.Helper()
	bin := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

func TestPreviewModes(t *testing.T) {
	row := session.Row{
		Provider:  session.ProviderCodex,
		ID:        "id",
		LastAt:    time.Now(),
		CWD:       "/tmp",
		FirstUser: "first",
		LastUser:  "last",
	}

	if got := previewFor(row, firstMessage); got != "first" {
		t.Fatalf("first preview = %q", got)
	}
	if got := previewFor(row, lastMessage); got != "last" {
		t.Fatalf("last preview = %q", got)
	}
	if got := previewFor(row, bothMessages); got != "first | last" {
		t.Fatalf("both preview = %q", got)
	}
}

func TestTruncateCells(t *testing.T) {
	if got := truncateCells("abcdef", 4); got != "a..." {
		t.Fatalf("truncateCells = %q", got)
	}
	if got := truncateCells("abc", 4); got != "abc" {
		t.Fatalf("short truncateCells = %q", got)
	}
}

func TestRightCellsReturnsLongestSuffix(t *testing.T) {
	if got := rightCells("/a/b/c", 4); got != "/b/c" {
		t.Fatalf("rightCells = %q, want %q", got, "/b/c")
	}
	if got := rightCells("abc", 3); got != "abc" {
		t.Fatalf("exact-fit rightCells = %q, want %q", got, "abc")
	}
	if got := rightCells("abc", 0); got != "" {
		t.Fatalf("zero-width rightCells = %q, want empty", got)
	}
	// Wide runes count as two cells each.
	if got := rightCells("日本語", 4); got != "本語" {
		t.Fatalf("wide-rune rightCells = %q, want %q", got, "本語")
	}
	if got := rightCells("日本語", 3); got != "語" {
		t.Fatalf("odd-width wide-rune rightCells = %q, want %q", got, "語")
	}
}

func TestTruncateMiddleKeepsBasename(t *testing.T) {
	value := "/home/user/projects/some-extremely-long-workspace-name/repo"
	width := 24
	got := truncateMiddle(value, width)
	if strings.Count(got, "…") != 1 || strings.Contains(got, "...") {
		t.Fatalf("expected a single omission mark: %q", got)
	}
	if !strings.HasSuffix(got, "/repo") {
		t.Fatalf("truncateMiddle = %q, basename lost", got)
	}
	if w := lipgloss.Width(got); w > width {
		t.Fatalf("truncateMiddle = %q, width %d exceeds %d", got, w, width)
	}
}

func TestTruncateMiddleFavorsSuffix(t *testing.T) {
	// Sibling workspaces that differ only near the tail must stay
	// distinguishable after truncation.
	a := truncateMiddle("/home/user/code/monorepo/services/api-server", 30)
	b := truncateMiddle("/home/user/code/monorepo/services/web-client", 30)
	if a == b {
		t.Fatalf("sibling paths truncate identically: %q", a)
	}
	if !strings.HasSuffix(a, "api-server") || !strings.HasSuffix(b, "web-client") {
		t.Fatalf("basenames lost: %q / %q", a, b)
	}
}

func TestTruncateMiddleEdgeCases(t *testing.T) {
	if got := truncateMiddle("abc", 3); got != "abc" {
		t.Fatalf("exact-fit truncateMiddle = %q, want %q", got, "abc")
	}
	// Width smaller than the ellipsis falls back to a hard cut.
	if got := truncateMiddle("abcdef", 2); got != "ab" {
		t.Fatalf("tiny-width truncateMiddle = %q, want %q", got, "ab")
	}
	if got := truncateMiddle("abcdef", 0); got != "" {
		t.Fatalf("zero-width truncateMiddle = %q, want empty", got)
	}
	// Wide runes must not overflow the target width.
	wide := "/日本語/日本語/日本語/basename"
	got := truncateMiddle(wide, 20)
	if w := lipgloss.Width(got); w > 20 {
		t.Fatalf("wide-rune truncateMiddle = %q, width %d exceeds 20", got, w)
	}
	if !strings.HasSuffix(got, "basename") {
		t.Fatalf("wide-rune truncateMiddle = %q, basename lost", got)
	}
}

func TestComposeLineAlignsHeaderAndRows(t *testing.T) {
	width := 96
	header := composeLine(width, true, "  ", "AGENT", "UPDATED", "WORKSPACE", "USER MESSAGE")
	row := composeLine(width, true, "  ", "codex", "2h ago", "/home/aytug", "preview")

	if lipgloss.Width(header) != width {
		t.Fatalf("header width = %d, want %d", lipgloss.Width(header), width)
	}
	if lipgloss.Width(row) != width {
		t.Fatalf("row width = %d, want %d", lipgloss.Width(row), width)
	}
	if strings.Index(header, "WORKSPACE") != strings.Index(row, "/home/aytug") {
		t.Fatalf("workspace column mismatch:\n%q\n%q", header, row)
	}
	if strings.Index(header, "USER MESSAGE") != strings.Index(row, "preview") {
		t.Fatalf("preview column mismatch:\n%q\n%q", header, row)
	}
}

func TestRenderTableRowFitsWidth(t *testing.T) {
	th := newTheme(true)
	width := 118
	row := session.Row{
		Provider:  session.ProviderClaude,
		ID:        "id",
		LastAt:    time.Date(2026, 6, 22, 10, 24, 0, 0, time.Local),
		CWD:       "/projects/Machinity-Kanban",
		FirstUser: strings.Repeat("preview ", 30),
	}

	if got := lipgloss.Width(renderTableRow(th, width, item{row: row}, firstMessage, false, true)); got != width {
		t.Fatalf("renderTableRow width = %d, want %d", got, width)
	}
	if got := lipgloss.Width(renderTableRow(th, width, item{row: row}, firstMessage, true, true)); got != width {
		t.Fatalf("selected renderTableRow width = %d, want %d", got, width)
	}
}

func TestDetailViewFitsWidth(t *testing.T) {
	rows := []session.Row{{
		Provider:  session.ProviderCodex,
		ID:        "019eee0c-9361-7330-b0f4-b887cbe7fab6",
		LastAt:    time.Now(),
		CWD:       "/home/aytug",
		File:      "/home/aytug/.codex/sessions/session.jsonl",
		FirstUser: strings.Repeat("long message ", 30),
		LastUser:  strings.Repeat("last message ", 30),
	}}

	m := newModel(rows)
	m.width = 100
	m.height = 32
	m.resizeList()
	detail := m.detailView()
	if got := lipgloss.Width(detail); got > m.width {
		t.Fatalf("detail width = %d, want <= %d\n%s", got, m.width, detail)
	}
	// Long values must be truncated, never wrapped: a wrapped line would make
	// the panel taller than the height budget and push the help bar off-screen.
	if got := lipgloss.Height(detail); got != m.detailHeight() {
		t.Fatalf("detail height = %d, want exactly the %d-row budget\n%s", got, m.detailHeight(), detail)
	}
}

func TestEnterAndCtrlMSelectResume(t *testing.T) {
	withFakeCommands(t, "claude")
	row := session.Row{
		Provider: session.ProviderClaude,
		ID:       "resume-id",
		LastAt:   time.Now(),
		CWD:      t.TempDir(),
		File:     "/tmp/resume.jsonl",
	}

	tests := []tea.KeyPressMsg{
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}),
		tea.KeyPressMsg(tea.Key{Code: 'm', Mod: tea.ModCtrl}),
	}
	for _, msg := range tests {
		updated, _ := newModel([]session.Row{row}).Update(msg)
		selected := selectedFromModel(t, updated)
		if selected == nil {
			t.Fatalf("%q did not select a row", msg.String())
			return
		}
		if selected.Row.ID != "resume-id" {
			t.Fatalf("%q selected row %q, want resume-id", msg.String(), selected.Row.ID)
		}
	}
}

func TestSelectResumeWithEmptyList(t *testing.T) {
	m := sizedModel(nil)
	updated, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if selectedFromModel(t, updated) != nil {
		t.Fatal("enter selected a session from an empty list")
	}
	if cmd == nil {
		t.Fatal("expected a status-message command, got nil")
	}
}

func TestStatusMessageIsVisible(t *testing.T) {
	m := sizedModel([]session.Row{{Provider: session.ProviderCodex, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl", FirstUser: "hi"}})
	m.list.NewStatusMessage("preview failed: token too long")
	if view := m.browseView(); !strings.Contains(view, "preview failed: token too long") {
		t.Fatalf("status message not rendered:\n%s", view)
	}
}

func TestUpsertAndSortRowsSelectsNewSession(t *testing.T) {
	old := session.Row{
		Provider: session.ProviderCodex,
		ID:       "old",
		LastAt:   time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC),
		File:     "/tmp/old.jsonl",
	}
	newRow := session.Row{
		Provider: session.ProviderClaude,
		ID:       "new",
		LastAt:   time.Date(2026, 6, 22, 11, 0, 0, 0, time.UTC),
		File:     "/tmp/new.jsonl",
	}

	rows := upsertAndSortRows([]session.Row{old}, newRow)
	if len(rows) != 2 {
		t.Fatalf("rows len = %d, want 2", len(rows))
	}
	if rows[0].ID != "new" {
		t.Fatalf("new row was not sorted first: %#v", rows)
	}
	if index := indexOfRow(rows, newRow); index != 0 {
		t.Fatalf("indexOfRow = %d, want 0", index)
	}
}

func TestSessionMutationClearsFilterAndSelectsNewRow(t *testing.T) {
	old := session.Row{
		Provider:  session.ProviderClaude,
		ID:        "old",
		LastAt:    time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC),
		File:      "/tmp/old.jsonl",
		FirstUser: "old message",
	}
	newRow := session.Row{
		Provider:  session.ProviderCodex,
		ID:        "new",
		LastAt:    time.Date(2026, 6, 22, 11, 0, 0, 0, time.UTC),
		File:      "/tmp/new.jsonl",
		FirstUser: "new message",
	}

	m := sizedModel([]session.Row{old})
	m.list.SetFilterText("does-not-match")
	if !m.list.IsFiltered() {
		t.Fatal("expected filter to be applied before mutation")
	}

	updated, _ := m.Update(sessionMutationMsg{kind: mutationConvert, row: newRow})
	got := asModel(t, updated)
	if got.list.IsFiltered() || got.list.FilterValue() != "" {
		t.Fatalf("filter was not reset; state=%s value=%q", got.list.FilterState(), got.list.FilterValue())
	}
	selected, ok := got.list.SelectedItem().(item)
	if !ok {
		t.Fatal("expected selected item after mutation")
	}
	if selected.row.ID != "new" {
		t.Fatalf("selected row = %q, want new", selected.row.ID)
	}
}

// TestAntigravityIsNotAHandoffTarget: Antigravity sessions can be handed to
// other agents, but no session is offered a conversion into Antigravity.
func TestAntigravityIsNotAHandoffTarget(t *testing.T) {
	withFakeCommands(t, "agy", "claude")
	m := sizedModel(nil)
	claudeRow := session.Row{Provider: session.ProviderClaude, ID: "c"}
	agyRow := session.Row{Provider: session.ProviderAntigravity, ID: "a"}
	for _, candidate := range m.handoffCandidates(claudeRow) {
		if candidate == session.ProviderAntigravity {
			t.Fatal("antigravity offered as a conversion target")
		}
	}
	if got := m.handoffCandidates(agyRow); len(got) != 1 || got[0] != session.ProviderClaude {
		t.Fatalf("antigravity hand-off candidates = %v, want [claude]", got)
	}
	// The compound chooser follows the same rule for the captured row.
	m.compoundRow = &claudeRow
	if strings.Contains(m.compoundView(), "Antigravity") {
		t.Fatalf("compound chooser offers Antigravity for a Claude session:\n%s", m.compoundView())
	}
	m.compoundRow = &agyRow
	if !strings.Contains(m.compoundView(), "Antigravity") {
		t.Fatalf("compound chooser lost Antigravity for its own session:\n%s", m.compoundView())
	}
}

func TestBusyMutationBlocksSecondAction(t *testing.T) {
	row := session.Row{
		Provider:  session.ProviderClaude,
		ID:        "old",
		LastAt:    time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC),
		File:      "/tmp/old.jsonl",
		FirstUser: "old message",
	}
	newRow := session.Row{
		Provider:  session.ProviderCodex,
		ID:        "new",
		LastAt:    time.Date(2026, 6, 22, 11, 0, 0, 0, time.UTC),
		File:      "/tmp/new.jsonl",
		FirstUser: "new message",
	}
	// Hand-off candidates require the target CLI on PATH, so provide a fake
	// codex binary; discovery must not depend on what the host has installed.
	withFakeCommands(t, "codex")

	updated, cmd := newModel([]session.Row{row}).Update(tea.KeyPressMsg(tea.Key{Code: 'x'}))
	if cmd == nil {
		t.Fatal("expected preview command")
	}
	busy := asModel(t, updated)
	if busy.continuation == nil || !busy.continuation.loading {
		t.Fatal("expected continuation messages to load before preview")
	}

	stillBusy, _ := busy.Update(tea.KeyPressMsg(tea.Key{Code: 'n'}))
	if got := asModel(t, stillBusy); got.continuation != busy.continuation {
		t.Fatal("a second action replaced the loading continuation chooser")
	}

	notResumed, _ := asModel(t, stillBusy).Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if selectedFromModel(t, notResumed) != nil {
		t.Fatal("enter selected a session while mutation was busy")
	}

	previewed, _ := asModel(t, notResumed).Update(conversionPreviewMsg{
		row:     row,
		target:  session.ProviderCodex,
		options: session.HandoffOptions{},
		preview: session.ConversionPreview{
			SourceProvider: session.ProviderClaude,
			SourceID:       row.ID,
			TargetProvider: session.ProviderCodex,
			Scope:          "all",
			TransferTurns:  1,
			Dropped:        []string{"tool calls"},
		},
	})
	pm := asModel(t, previewed)
	if pm.busy != "" || pm.pendingConvert == nil {
		t.Fatalf("preview did not arm conversion confirmation: busy=%q pending=%#v", pm.busy, pm.pendingConvert)
	}

	converting, cmd := pm.Update(tea.KeyPressMsg(tea.Key{Code: 'x'}))
	if cmd == nil {
		t.Fatal("second x should start conversion")
	}
	cm := asModel(t, converting)
	if cm.busy != "conversion" {
		t.Fatalf("busy after confirm = %q, want conversion", cm.busy)
	}

	done, _ := cm.Update(sessionMutationMsg{kind: mutationConvert, row: newRow})
	got := asModel(t, done)
	if got.busy != "" {
		t.Fatalf("busy after mutation = %q, want empty", got.busy)
	}
	selected, ok := got.list.SelectedItem().(item)
	if !ok || selected.row.ID != "new" {
		t.Fatalf("selected row after mutation = %#v, want new", got.list.SelectedItem())
	}
}

func TestBranchAsksWhereToContinueBeforeWriting(t *testing.T) {
	row := session.Row{Provider: session.ProviderCodex, ID: "source", File: "/unused/source.jsonl", FirstUser: "original topic"}
	updated, _ := sizedModel([]session.Row{row}).Update(tea.KeyPressMsg(tea.Key{Code: 'n'}))
	got := asModel(t, updated)
	if view := ansi.Strip(got.View().Content); !strings.Contains(view, "choose where the copy picks up") {
		t.Fatalf("branch skipped the message chooser:\n%s", view)
	}
	if len(got.allRows) != 1 || got.selected != nil {
		t.Fatal("opening the chooser changed or resumed a session")
	}
}

func TestConversionPreviewRendersAndEscCancels(t *testing.T) {
	withFakeCommands(t, "claude")
	row := session.Row{
		Provider:  session.ProviderCodex,
		ID:        "source",
		LastAt:    time.Now(),
		CWD:       "/p/a",
		File:      "/tmp/source.jsonl",
		FirstUser: "hello",
	}
	m := sizedModel([]session.Row{row})
	previewed, _ := m.Update(conversionPreviewMsg{
		row:     row,
		target:  session.ProviderClaude,
		options: session.HandoffOptions{MaxTurns: 20},
		preview: session.ConversionPreview{
			SourceProvider: session.ProviderCodex,
			SourceID:       "source",
			TargetProvider: session.ProviderClaude,
			Scope:          "last 20",
			TransferTurns:  3,
			LastUser:       "fix the bug",
			Dropped:        []string{"tool calls", "runtime state"},
		},
	})
	got := asModel(t, previewed)
	if got.pendingConvert == nil {
		t.Fatal("preview message did not set pending conversion")
	}
	detail := got.detailView()
	for _, want := range []string{"codex", "claude", "last 20", "fix the bug", "x again"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("detail missing %q:\n%s", want, detail)
		}
	}

	cancelled, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if asModel(t, cancelled).pendingConvert != nil {
		t.Fatal("esc did not clear conversion preview")
	}
}

// TestDeleteArmClearsOnNavigation guards the two-press delete safety: arming a
// delete then moving the cursor must disarm it, so navigating away and back can
// never delete without a fresh confirmation.
func TestDeleteArmClearsOnNavigation(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a", LastAt: time.Date(2026, 6, 22, 11, 0, 0, 0, time.UTC), File: "/tmp/a.jsonl", FirstUser: "alpha"},
		{Provider: session.ProviderCodex, ID: "b", LastAt: time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC), File: "/tmp/b.jsonl", FirstUser: "bravo"},
	}
	m := sizedModel(rows)

	armed, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDelete}))
	am := asModel(t, armed)
	if am.deleteArmed == "" {
		t.Fatal("first delete press did not arm confirmation")
	}

	moved, _ := am.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	mm := asModel(t, moved)
	if mm.deleteArmed != "" {
		t.Fatalf("delete confirmation survived navigation: %q", mm.deleteArmed)
	}
}

// TestPreviewCycle checks the single 'p' key cycles first -> latest -> both ->
// first, keeps the shared render state the delegate reads in sync, and never
// moves the cursor.
func TestPreviewCycle(t *testing.T) {
	rows := make([]session.Row, 0, 5)
	for i := 0; i < 5; i++ {
		rows = append(rows, session.Row{
			Provider:  session.ProviderCodex,
			ID:        string(rune('a' + i)),
			LastAt:    time.Date(2026, 6, 22, 10, i, 0, 0, time.UTC),
			File:      "/tmp/" + string(rune('a'+i)) + ".jsonl",
			FirstUser: "first",
			LastUser:  "last",
		})
	}
	m := sizedModel(rows)
	startIndex := m.list.Index()

	for _, want := range []previewMode{lastMessage, bothMessages, firstMessage} {
		updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'p'}))
		m = asModel(t, updated)
		if m.mode != want {
			t.Fatalf("mode = %v, want %v", m.mode, want)
		}
		if m.render.mode != want {
			t.Fatalf("render.mode = %v, want %v (delegate would render the wrong column)", m.render.mode, want)
		}
	}
	if m.list.Index() != startIndex {
		t.Fatalf("preview key paged the list: index %d -> %d", startIndex, m.list.Index())
	}
}

func TestSessionsLoadedTransition(t *testing.T) {
	m := newLoadingModel()
	if !m.loading {
		t.Fatal("loading model should start in loading state")
	}
	rows := []session.Row{
		{Provider: session.ProviderClaude, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl", FirstUser: "hi"},
	}
	updated, _ := m.Update(sessionsLoadedMsg{rows: rows})
	got := asModel(t, updated)
	if got.loading {
		t.Fatal("model should leave loading state after sessionsLoadedMsg")
	}
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("sessions after load = %d, want 1", n)
	}
}

// TestProviderToggle drives the index-based filter keys: '1' toggles the first
// discovered provider (codex), '2' the second (claude), '3' the third (jcode),
// following session.ProviderOrder over the providers that actually have rows.
func TestProviderToggle(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "c1", LastAt: time.Now(), File: "/tmp/c1.jsonl"},
		{Provider: session.ProviderClaude, ID: "d1", LastAt: time.Now(), File: "/tmp/d1.jsonl"},
		{Provider: session.ProviderJCode, ID: "j1", LastAt: time.Now(), File: "/tmp/j1.json"},
	}
	m := sizedModel(rows)
	if got := sessionCount(m.list.VisibleItems()); got != 3 {
		t.Fatalf("initial sessions = %d, want 3", got)
	}

	off, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '1'}))
	got := asModel(t, off)
	if got.providers[session.ProviderCodex] {
		t.Fatal("codex should be disabled after toggle")
	}
	if n := sessionCount(got.list.VisibleItems()); n != 2 {
		t.Fatalf("filtered sessions = %d, want 2", n)
	}

	on, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: '1'}))
	got = asModel(t, on)
	if !got.providers[session.ProviderCodex] || sessionCount(got.list.VisibleItems()) != 3 {
		t.Fatalf("codex not re-enabled: enabled=%v sessions=%d", got.providers[session.ProviderCodex], sessionCount(got.list.VisibleItems()))
	}

	coff, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: '2'}))
	got = asModel(t, coff)
	if got.providers[session.ProviderClaude] {
		t.Fatal("claude should be disabled after '2' toggle")
	}

	joff, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: '3'}))
	got = asModel(t, joff)
	if got.providers[session.ProviderJCode] {
		t.Fatal("jcode should be disabled after '3' toggle")
	}
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("filtered sessions after claude+jcode toggles = %d, want 1", n)
	}

	// A digit with no discovered provider behind it must not blank the list.
	noop, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: '9'}))
	got = asModel(t, noop)
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("sessions after unbound digit = %d, want 1", n)
	}
}

func TestProviderToggleKeepsLastProvider(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "c1", LastAt: time.Now(), File: "/tmp/c1.jsonl"},
	}
	m := sizedModel(rows)

	updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '1'}))
	got := asModel(t, updated)
	if !got.providers[session.ProviderCodex] {
		t.Fatal("the only provider must stay enabled")
	}
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("sessions = %d, want 1", n)
	}
}

func TestYoloToggleChangesResumeHint(t *testing.T) {
	withFakeCommands(t, "codex")
	row := session.Row{Provider: session.ProviderCodex, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl", FirstUser: "msg"}
	m := sizedModel([]session.Row{row})
	if m.dangerous {
		t.Fatal("model should start with dangerous=false")
	}
	if strings.Contains(m.detailView(), "YOLO") {
		t.Fatalf("normal mode must not show YOLO:\n%s", m.detailView())
	}

	updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'y'}))
	got := asModel(t, updated)
	if !got.dangerous {
		t.Fatal("y did not enable dangerous mode")
	}
	if detail := got.detailView(); !strings.Contains(detail, "YOLO") || !strings.Contains(detail, "bypasses approvals") {
		t.Fatalf("yolo mode should be stated with its effect:\n%s", detail)
	}

	back, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: 'y'}))
	if asModel(t, back).dangerous {
		t.Fatal("y did not toggle dangerous back off")
	}
}

func TestScopeCycling(t *testing.T) {
	withFakeCommands(t, "codex")
	row := session.Row{Provider: session.ProviderClaude, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl", FirstUser: "msg"}
	m := sizedModel([]session.Row{row})
	if m.handoff.MaxTurns != 0 {
		t.Fatalf("initial scope MaxTurns = %d, want 0", m.handoff.MaxTurns)
	}

	for _, want := range []int{200, 100, 50, 20, 10, 0} {
		updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 't'}))
		m = asModel(t, updated)
		if m.handoff.MaxTurns != want {
			t.Fatalf("scope MaxTurns = %d, want %d", m.handoff.MaxTurns, want)
		}
	}
	if keys := ansi.Strip(m.keysPanel()); !strings.Contains(keys, "turns all") {
		t.Fatalf("keys box after wrap does not show the scope:\n%s", keys)
	}
}

func TestPiDangerousResumeHintDoesNotClaimUnsupportedBypass(t *testing.T) {
	withFakeCommands(t, "pi")
	row := session.Row{Provider: session.ProviderPi, ID: "pi-session", LastAt: time.Now(), File: "/tmp/pi.jsonl"}
	m := sizedModel([]session.Row{row})
	m.dangerous = true
	detail := m.detailView()
	if !strings.Contains(detail, "no extra pi flag") || strings.Contains(detail, "bypasses approvals") {
		t.Fatalf("Pi yolo detail claims an unsupported bypass:\n%s", detail)
	}
}

func TestHandoffTargetCycling(t *testing.T) {
	// Only providers whose CLI is on PATH qualify as hand-off targets.
	withFakeCommands(t, "claude", "jcode")
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "c1", LastAt: time.Now(), File: "/tmp/c1.jsonl", FirstUser: "codex"},
		{Provider: session.ProviderClaude, ID: "d1", LastAt: time.Now().Add(-time.Minute), File: "/tmp/d1.jsonl", FirstUser: "claude"},
		{Provider: session.ProviderJCode, ID: "j1", LastAt: time.Now().Add(-2 * time.Minute), File: "/tmp/j1.json", FirstUser: "jcode"},
	}
	m := sizedModel(rows)
	selected, ok := m.list.SelectedItem().(item)
	if !ok || selected.row.Provider != session.ProviderCodex {
		t.Fatalf("expected codex selected, got %#v", m.list.SelectedItem())
	}
	if got := m.handoffTargetFor(selected.row); got != session.ProviderClaude {
		t.Fatalf("default target = %q, want claude", got)
	}

	updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'o'}))
	got := asModel(t, updated)
	if got.handoffTarget != session.ProviderJCode {
		t.Fatalf("cycled target = %q, want jcode", got.handoffTarget)
	}
	if keys := ansi.Strip(got.keysPanel()); !strings.Contains(keys, "hand off → jcode") || !strings.Contains(keys, "target jcode") {
		t.Fatalf("keys box missing jcode target:\n%s", keys)
	}
}

// TestHelpToggle: "?" hides and restores the keys box where it fits, and
// opens the full overlay on terminals too small for the box.
func TestHelpToggle(t *testing.T) {
	row := session.Row{Provider: session.ProviderClaude, ID: "x", LastAt: time.Now(), CWD: "/tmp", File: "/tmp/x.jsonl", FirstUser: "msg"}
	m := sizedModel([]session.Row{row})
	if !strings.Contains(m.bottomView(), "Keys") {
		t.Fatalf("keys box should show by default:\n%s", m.bottomView())
	}
	hidden := asModel(t, first(m.Update(tea.KeyPressMsg(tea.Key{Code: '?'}))))
	if bar := hidden.bottomView(); strings.Contains(bar, "Keys") || !strings.Contains(bar, "show keys") {
		t.Fatalf("? did not swap the keys box for the bar:\n%s", bar)
	}
	shown := asModel(t, first(hidden.Update(tea.KeyPressMsg(tea.Key{Code: '?'}))))
	if !strings.Contains(shown.bottomView(), "Keys") {
		t.Fatal("? did not restore the keys box")
	}

	small := sizedModel([]session.Row{row})
	small.height = 18 // too short for the keys box
	small.resizeList()
	got := asModel(t, first(small.Update(tea.KeyPressMsg(tea.Key{Code: '?'}))))
	if !got.help.ShowAll {
		t.Fatal("? did not expand help on a small terminal")
	}
	full := got.helpView()
	for _, want := range []string{"resume", "branch", "quit"} {
		if !strings.Contains(full, want) {
			t.Fatalf("full help missing %q:\n%s", want, full)
		}
	}
	if asModel(t, first(got.Update(tea.KeyPressMsg(tea.Key{Code: '?'})))).help.ShowAll {
		t.Fatal("? did not collapse help again")
	}
}

func first(model tea.Model, _ tea.Cmd) tea.Model { return model }

func TestThemeRebuildOnBackgroundColor(t *testing.T) {
	m := sizedModel([]session.Row{{Provider: session.ProviderCodex, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl"}})
	if !m.isDark {
		t.Fatal("model should default to a dark theme")
	}
	before := m.render.theme

	updated, _ := m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	got := asModel(t, updated)
	if got.isDark {
		t.Fatal("white background should set isDark=false")
	}
	if got.render.theme == before {
		t.Fatal("theme was not rebuilt after background color change")
	}
}

func TestEscClearsAppliedFilter(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a", LastAt: time.Now(), File: "/tmp/a.jsonl", FirstUser: "alpha"},
		{Provider: session.ProviderClaude, ID: "b", LastAt: time.Now(), File: "/tmp/b.jsonl", FirstUser: "bravo"},
	}
	m := sizedModel(rows)
	m.list.SetFilterText("bravo")
	if !m.list.IsFiltered() {
		t.Fatal("expected an applied filter")
	}

	updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	got := asModel(t, updated)
	if got.selected != nil {
		t.Fatal("esc on an applied filter quit instead of clearing the filter")
	}
	if got.list.IsFiltered() {
		t.Fatal("esc did not clear the applied filter")
	}
	if sel, ok := got.list.SelectedItem().(item); !ok || sel.row.ID != "b" {
		t.Fatalf("esc lost the session picked from the results: %#v", got.list.SelectedItem())
	}
}

func TestSearchMatchesAllWordsInRecencyOrder(t *testing.T) {
	targets := []string{"codex\nfix the Redis TTL test", "claude\nrefactor checkout", "codex\nredis cache warmup", ""}
	ids := func(ranks []list.Rank) []int {
		var out []int
		for _, rank := range ranks {
			out = append(out, rank.Index)
		}
		return out
	}
	if got := ids(matchAllWords("redis", targets)); !reflect.DeepEqual(got, []int{0, 2}) {
		t.Fatalf("redis matched %v, want [0 2] in input order", got)
	}
	if got := ids(matchAllWords("TTL  REDIS", targets)); !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("multi-word search matched %v, want [0]", got)
	}
	// Fuzzy subsequence matching used to accept this ("r…e…d…i…s").
	if got := ids(matchAllWords("redis", []string{"refactor the checkout form into server components"})); len(got) != 0 {
		t.Fatalf("unrelated text matched: %v", got)
	}
}

// TestShortHelpFitsAndKeepsAllKeysHint: the bottom bar must never overflow
// (one wide line clips the whole screen) and must keep pointing at "?".
func TestShortHelpFitsAndKeepsAllKeysHint(t *testing.T) {
	withFakeCommands(t, "claude")
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a", LastAt: time.Now(), File: "/t/c1.jsonl", FirstUser: "hi"}}
	for _, width := range []int{30, 45, 60, 70, 80, 120} {
		m := sizedModel(rows)
		m.width = width
		m.resizeList()
		bar := m.helpView()
		if got := lipgloss.Width(bar); got > width || !strings.Contains(bar, " keys") {
			t.Fatalf("width %d help bar (%d cells) = %q", width, got, bar)
		}
	}
}

// TestKeysBoxShowsEveryKey: on an 80x24 terminal every key is listed in the
// keys box with live values, the session box holds no key hints or storage,
// and nothing overflows.
func TestKeysBoxShowsEveryKey(t *testing.T) {
	withFakeCommands(t, "codex", "claude")
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a", LastAt: time.Now(), File: "/t/c1.jsonl", FirstUser: "first ask", LastUser: "latest ask"}}
	m := sizedModel(rows)
	m.width, m.height = 80, 24
	m.resizeList()
	view := ansi.Strip(m.browseView())
	for _, want := range []string{"first ask", "latest ask", "enter resume", "c     copy cmd", "x hand off → claude", "o target claude", "t turns all",
		"n     branch", "d     delete", "i import", "/     search", "p     preview first", "1     agents", "space collapse",
		"y mode normal", "C compound", "r rescan", "q quit", "─ ? hide ─╮"} {
		if !strings.Contains(view, want) {
			t.Fatalf("80x24 view missing %q:\n%s", want, view)
		}
	}
	detail := ansi.Strip(m.detailView())
	for _, unwanted := range []string{"storage", "enter →", "x →"} {
		if strings.Contains(detail, unwanted) {
			t.Fatalf("session box still shows %q:\n%s", unwanted, detail)
		}
	}
	for index, line := range strings.Split(m.browseView(), "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("line %d is %d cells wide: %q", index, w, line)
		}
	}
	if got := lipgloss.Height(m.browseView()); got > 24 {
		t.Fatalf("view is %d rows, want <= 24", got)
	}
}

// stubClipboard swaps the system clipboard for a recorder whose writes return
// err.
func stubClipboard(t *testing.T, err error) *[]string {
	t.Helper()
	written := &[]string{}
	previous := writeClipboard
	writeClipboard = func(text string) error {
		*written = append(*written, text)
		return err
	}
	t.Cleanup(func() { writeClipboard = previous })
	return written
}

// TestCopyPutsTheResumeLineOnTheClipboard: c copies the line enter would run,
// in the current resume mode, and says what it copied.
func TestCopyPutsTheResumeLineOnTheClipboard(t *testing.T) {
	written := stubClipboard(t, nil)
	row := session.Row{Provider: session.ProviderClaude, ID: "c1", CWD: "/p/a/sub", LaunchCWD: "/p/a", LastAt: time.Now(), File: "/t/c1.jsonl", FirstUser: "hi"}
	m := sizedModel([]session.Row{row})
	m.dangerous = true
	want := session.RecipeFor(row, session.ResumeOptions{Dangerous: true}).ShellLine()
	if !strings.HasSuffix(want, "claude --dangerously-skip-permissions --resume c1") {
		t.Fatalf("resume line = %q", want)
	}

	updated, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'c'}))
	if cmd == nil {
		t.Fatal("c returned no clipboard command")
	}
	if len(*written) != 0 {
		t.Fatal("the clipboard was written on the UI goroutine")
	}
	done, _ := asModel(t, updated).Update(cmd())
	if len(*written) != 1 || (*written)[0] != want {
		t.Fatalf("clipboard = %q, want [%q]", *written, want)
	}
	got := asModel(t, done)
	if view := ansi.Strip(got.browseView()); !strings.Contains(view, "copied · "+want) {
		t.Fatalf("status does not confirm the copy:\n%s", view)
	}
	if got.selected != nil {
		t.Fatal("copying resumed the session")
	}
	if got.copyFallback != "" || strings.Contains(got.detailView(), "Resume command") || !strings.Contains(got.detailView(), " Session ") {
		t.Fatalf("native copy changed the session box:\n%s", got.detailView())
	}
}

// TestCopyFallsBackToTheTerminalClipboard: without a clipboard tool (a bare
// SSH session) the line goes to the terminal over OSC 52, and the status does
// not claim a copy the picker cannot confirm.
func TestCopyFallsBackToTheTerminalClipboard(t *testing.T) {
	stubClipboard(t, errors.New("no clipboard utilities available"))
	row := session.Row{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a", LastAt: time.Now(), File: "/t/c1.jsonl", FirstUser: "hi"}
	want := session.RecipeFor(row, session.ResumeOptions{}).ShellLine()

	updated, cmd := sizedModel([]session.Row{row}).Update(tea.KeyPressMsg(tea.Key{Code: 'c'}))
	done, fallback := asModel(t, updated).Update(cmd())
	if fallback == nil {
		t.Fatal("a failed clipboard write produced no fallback")
	}
	batch, ok := fallback().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatalf("fallback = %#v, want a batch", fallback())
	}
	// The first command is the OSC 52 request; the other expires the status.
	if osc := batch[0](); fmt.Sprintf("%T", osc) != fmt.Sprintf("%T", tea.SetClipboard("")()) || fmt.Sprint(osc) != want {
		t.Fatalf("fallback message = %T %q, want the terminal clipboard request for %q", osc, osc, want)
	}
	view := ansi.Strip(asModel(t, done).browseView())
	if !strings.Contains(view, "no clipboard tool · asked the terminal to copy · command below") || strings.Contains(view, "copied ·") {
		t.Fatalf("status overstates the fallback:\n%s", view)
	}

	// Pressing c again dismisses the old box and runs the copy normally.
	again, cmd := asModel(t, done).Update(tea.KeyPressMsg(tea.Key{Code: 'c'}))
	if asModel(t, again).copyFallback != "" || cmd == nil {
		t.Fatal("second c did not clear the old fallback and start another copy")
	}
	again, _ = asModel(t, again).Update(cmd())
	if asModel(t, again).copyFallback != want {
		t.Fatal("second c did not show the fallback again")
	}
}

func TestCopyFallbackShowsCompleteCommand(t *testing.T) {
	withFakeCommands(t, "codex", "claude")
	for _, pathLength := range []int{100, 139, 600} {
		t.Run(fmt.Sprint(pathLength), func(t *testing.T) {
			row := session.Row{Provider: session.ProviderCodex, ID: "c1", CWD: "/projects/" + strings.Repeat("a", pathLength), FirstUser: "resume this session"}
			command := session.RecipeFor(row, session.ResumeOptions{}).ShellLine()
			m := sizedModel([]session.Row{row})
			m.width, m.height = 80, 24
			m.resizeList()
			updated, _ := m.Update(clipboardCopyMsg{text: command, err: errors.New("no clipboard tool")})
			got := asModel(t, updated)
			view := ansi.Strip(got.browseView())
			if !strings.Contains(view, "no clipboard tool · asked the terminal to copy · command below") {
				t.Fatalf("short fallback status missing:\n%s", view)
			}
			var joined strings.Builder
			inCommand := false
			for _, line := range strings.Split(view, "\n") {
				if strings.Contains(line, "Resume command · select it to copy") {
					inCommand = true
					continue
				}
				if inCommand {
					if strings.HasPrefix(line, "╰") {
						break
					}
					joined.WriteString(strings.TrimSuffix(strings.TrimPrefix(line, "│ "), " │"))
				}
			}
			if !strings.Contains(joined.String(), command) {
				t.Fatalf("full command %q missing from joined box %q:\n%s", command, joined.String(), view)
			}
			for index, line := range strings.Split(view, "\n") {
				if width := lipgloss.Width(line); width > 80 {
					t.Fatalf("line %d is %d cells wide: %q", index, width, line)
				}
			}
			if height := lipgloss.Height(view); height > 24 {
				t.Fatalf("fallback view is %d rows, want <= 24:\n%s", height, view)
			}
			if pathLength == 100 {
				t.Logf("80x24 picker:\n%s", view)
			}
		})
	}
}

func TestCopyFallbackClearsOnKeyAndRescan(t *testing.T) {
	row := session.Row{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a", FirstUser: "hi"}
	for name, msg := range map[string]tea.Msg{
		"key":             tea.KeyPressMsg(tea.Key{Code: 'p'}),
		"rescan complete": sessionsLoadedMsg{rows: []session.Row{row}},
		"rescan provider": providerSessionsMsg{rows: session.ProviderSessions{Provider: row.Provider, Rows: []session.Row{row}}},
		"native copy":     clipboardCopyMsg{text: "codex resume c1"},
	} {
		t.Run(name, func(t *testing.T) {
			m := sizedModel([]session.Row{row})
			m.width, m.height = 80, 24
			m.resizeList()
			listHeight := m.list.Height()
			updated, _ := m.Update(clipboardCopyMsg{text: strings.Repeat("a", 600), err: errors.New("no clipboard tool")})
			m = asModel(t, updated)
			m.rescanning = true
			updated, _ = m.Update(msg)
			got := asModel(t, updated)
			if got.copyFallback != "" || strings.Contains(got.detailView(), "Resume command") || !strings.Contains(got.detailView(), " Session ") {
				t.Fatalf("fallback not dismissed:\n%s", got.detailView())
			}
			if name == "key" && got.mode != lastMessage {
				t.Fatal("dismissing the fallback swallowed the preview key")
			}
			if got.list.Height() != listHeight {
				t.Fatalf("list height after dismissal = %d, want %d", got.list.Height(), listHeight)
			}
		})
	}
}

func TestCopyFallbackSanitizesDisplayOnly(t *testing.T) {
	row := session.Row{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a"}
	command := "codex \x1b[31mresume\x1b[0m c1\x1b]52;c;YXR0YWNr\x07\u202e"
	updated, cmd := sizedModel([]session.Row{row}).Update(clipboardCopyMsg{text: command, err: errors.New("no clipboard tool")})
	got := asModel(t, updated)
	detail := got.detailView()
	if !strings.Contains(detail, "codex resume c1") || strings.ContainsAny(detail, "\x07\u202e") || strings.Contains(detail, "\x1b]52") || strings.Contains(detail, "\x1b[31m") {
		t.Fatalf("unsafe fallback display: %q", detail)
	}
	batch := cmd().(tea.BatchMsg)
	if got.copyFallback != command || fmt.Sprint(batch[0]()) != command {
		t.Fatal("display sanitization changed the copied text")
	}

	spaced := "cd '/p/my  project' && codex resume c1"
	updated, _ = sizedModel([]session.Row{row}).Update(clipboardCopyMsg{text: spaced, err: errors.New("no clipboard tool")})
	if detail := asModel(t, updated).detailView(); !strings.Contains(detail, spaced) {
		t.Fatalf("fallback display changed the spacing of the command: %q", detail)
	}
}

// TestCopyRefusesWhatCannotBeResumedOrPasted: a workspace header, a hand-off
// only session and a session whose id would inject into a shell copy nothing.
func TestCopyRefusesWhatCannotBeResumedOrPasted(t *testing.T) {
	at := time.Date(2026, 6, 22, 15, 0, 0, 0, time.UTC)
	for name, test := range map[string]struct {
		rows   []session.Row
		header bool
		status string
	}{
		"workspace header": {
			rows: []session.Row{
				{Provider: session.ProviderCodex, ID: "a1", CWD: "/p/alpha", LastAt: at, File: "/t/a1.jsonl", FirstUser: "x"},
				{Provider: session.ProviderClaude, ID: "b1", CWD: "/p/beta", LastAt: at.Add(-time.Hour), File: "/t/b1.jsonl", FirstUser: "y"},
			},
			header: true,
			status: "no session selected",
		},
		"hand-off only": {
			rows:   []session.Row{{Provider: session.ProviderAntigravity, ID: "g1", CWD: "/p/a", LastAt: at, File: "/t/g1.pb", HandoffOnly: true, FirstUser: "x"}},
			status: "nothing to copy: antigravity sessions are hand-off only · press x",
		},
		"control character": {
			rows:   []session.Row{{Provider: session.ProviderCodex, ID: "c1\x1b[201~", CWD: "/p/a", LastAt: at, File: "/t/c1.jsonl", FirstUser: "x"}},
			status: "nothing to copy: this session has no resume command that is safe to paste",
		},
	} {
		t.Run(name, func(t *testing.T) {
			written := stubClipboard(t, nil)
			m := sizedModel(test.rows)
			if test.header {
				m = asModel(t, first(m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))))
				if _, ok := m.list.SelectedItem().(headerItem); !ok {
					t.Fatalf("selection = %T, want a workspace header", m.list.SelectedItem())
				}
			}
			updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'c'}))
			if len(*written) != 0 {
				t.Fatalf("clipboard = %q, want nothing", *written)
			}
			if view := ansi.Strip(asModel(t, updated).browseView()); !strings.Contains(view, test.status) {
				t.Fatalf("status %q is missing:\n%s", test.status, view)
			}
		})
	}
}

func TestGroupedItemsOrdering(t *testing.T) {
	// alpha has the newest session overall; beta is older. Within alpha, the
	// newer row must come first.
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a-new", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 15, 0, 0, 0, time.UTC), File: "/t/a1.jsonl"},
		{Provider: session.ProviderClaude, ID: "b-new", CWD: "/p/beta", LastAt: time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC), File: "/t/b1.jsonl"},
		{Provider: session.ProviderCodex, ID: "a-old", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC), File: "/t/a2.jsonl"},
	}
	// rows must arrive globally newest-first (as Discover provides).
	items := groupedItems(rows, nil)

	wantHeaders := []string{"/p/alpha", "/p/beta"}
	gotHeaders := []string{}
	gotRows := []string{}
	for _, it := range items {
		switch v := it.(type) {
		case headerItem:
			gotHeaders = append(gotHeaders, v.path)
		case item:
			gotRows = append(gotRows, v.row.ID)
		}
	}
	if strings.Join(gotHeaders, ",") != strings.Join(wantHeaders, ",") {
		t.Fatalf("group order = %v, want %v", gotHeaders, wantHeaders)
	}
	// alpha group: a-new before a-old; then beta: b-new
	if strings.Join(gotRows, ",") != "a-new,a-old,b-new" {
		t.Fatalf("row order = %v, want [a-new a-old b-new]", gotRows)
	}
	// first item is a header
	if _, ok := items[0].(headerItem); !ok {
		t.Fatalf("first item should be a group header, got %T", items[0])
	}
}

func TestCategoryHeadersCanCollapseAndExpand(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a1", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 15, 0, 0, 0, time.UTC), File: "/t/a1.jsonl", FirstUser: "x"},
		{Provider: session.ProviderClaude, ID: "b1", CWD: "/p/beta", LastAt: time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC), File: "/t/b1.jsonl", FirstUser: "y"},
		{Provider: session.ProviderClaude, ID: "b2", CWD: "/p/beta", LastAt: time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC), File: "/t/b2.jsonl", FirstUser: "z"},
	}
	m := sizedModel(rows)
	if _, ok := m.list.SelectedItem().(item); !ok {
		t.Fatalf("initial selection landed on a header: %T", m.list.SelectedItem())
	}

	onHeader, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	got := asModel(t, onHeader)
	header, ok := got.list.SelectedItem().(headerItem)
	if !ok || header.path != "/p/beta" {
		t.Fatalf("down should land on beta header, got %#v", got.list.SelectedItem())
	}

	collapsed, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	got = asModel(t, collapsed)
	header, ok = got.list.SelectedItem().(headerItem)
	if !ok || !header.collapsed {
		t.Fatalf("enter should collapse selected header, got %#v", got.list.SelectedItem())
	}
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("visible sessions after collapse = %d, want 1", n)
	}

	expanded, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeySpace}))
	got = asModel(t, expanded)
	header, ok = got.list.SelectedItem().(headerItem)
	if !ok || header.collapsed {
		t.Fatalf("space should expand selected header, got %#v", got.list.SelectedItem())
	}
	if n := sessionCount(got.list.VisibleItems()); n != 3 {
		t.Fatalf("visible sessions after expand = %d, want 3", n)
	}
}

func TestCollapsedCategoriesAreSearchable(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a1", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 15, 0, 0, 0, time.UTC), File: "/t/a1.jsonl", FirstUser: "alpha"},
		{Provider: session.ProviderClaude, ID: "b1", CWD: "/p/beta", LastAt: time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC), File: "/t/b1.jsonl", FirstUser: "needle"},
	}
	m := sizedModel(rows)

	onHeader, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	collapsed, _ := asModel(t, onHeader).Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	got := asModel(t, collapsed)
	if n := sessionCount(got.list.VisibleItems()); n != 1 {
		t.Fatalf("visible sessions after collapse = %d, want 1", n)
	}

	searching, _ := got.Update(tea.KeyPressMsg(tea.Key{Code: '/'}))
	got = asModel(t, searching)
	if n := sessionCount(got.list.VisibleItems()); n != 2 {
		t.Fatalf("sessions available after starting search = %d, want 2", n)
	}
}

func TestCompoundChooserSelectsAgent(t *testing.T) {
	withFakeCommands(t, "claude")
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "x", CWD: t.TempDir(), LastAt: time.Now(), File: "/t/x.jsonl", FirstUser: "hi"}}
	m := sizedModel(rows)

	opened, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'C'}))
	om := asModel(t, opened)
	if !om.compoundChoosing {
		t.Fatal("C did not open the compound chooser")
	}
	if selectedFromModel(t, om) != nil {
		t.Fatal("opening the chooser should not select yet")
	}

	chosen, _ := om.Update(tea.KeyPressMsg(tea.Key{Code: '2'}))
	sel := selectedFromModel(t, chosen)
	if sel == nil || sel.Action != ActionCompound {
		t.Fatalf("choice did not yield a compound selection: %#v", sel)
	}
	if sel.Agent != session.ProviderClaude {
		t.Fatalf("agent = %q, want claude", sel.Agent)
	}
	if sel.Row.ID != "x" {
		t.Fatalf("row = %q, want x", sel.Row.ID)
	}
}

func TestCompoundChooserCancel(t *testing.T) {
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "x", CWD: "/p/a", LastAt: time.Now(), File: "/t/x.jsonl", FirstUser: "hi"}}
	m := sizedModel(rows)
	opened, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'C'}))
	cancelled, _ := asModel(t, opened).Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	cm := asModel(t, cancelled)
	if cm.compoundChoosing {
		t.Fatal("esc did not close the compound chooser")
	}
	if selectedFromModel(t, cancelled) != nil {
		t.Fatal("cancelling the chooser must not select anything")
	}
}

func TestWindowSizeUpdatesListSize(t *testing.T) {
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "x", LastAt: time.Now(), File: "/tmp/x.jsonl", FirstUser: "hi"}}
	m := newModel(rows)

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	got := asModel(t, updated)
	if got.width != 120 || got.height != 40 {
		t.Fatalf("model size = %dx%d, want 120x40", got.width, got.height)
	}
	if got.list.Width() != 120 {
		t.Fatalf("list width = %d, want 120", got.list.Width())
	}
	if got.list.Height() <= 0 {
		t.Fatalf("list height = %d, want > 0", got.list.Height())
	}
}

// TestDKeyArmsAndConfirmsDelete covers the 'd' alias: the first press arms the
// same two-press confirmation as delete/backspace, the second press deletes.
func TestDKeyArmsAndConfirmsDelete(t *testing.T) {
	file := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rows := []session.Row{{Provider: session.ProviderClaude, ID: "x", CWD: "/p/a", LastAt: time.Now(), File: file, FirstUser: "hi"}}
	m := sizedModel(rows)

	armed, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'd'}))
	am := asModel(t, armed)
	if am.deleteArmed == "" {
		t.Fatal("'d' did not arm the delete confirmation")
	}

	deleting, cmd := am.Update(tea.KeyPressMsg(tea.Key{Code: 'd'}))
	dm := asModel(t, deleting)
	if cmd == nil || dm.busy != "delete" {
		t.Fatalf("second 'd' did not start async delete: busy=%q cmd=%v", dm.busy, cmd)
	}
	if len(dm.allRows) != 1 {
		t.Fatalf("row changed before async delete completed: %d rows", len(dm.allRows))
	}
	if err := session.Delete(rows[0]); err != nil {
		t.Fatal(err)
	}
	deleted, _ := dm.Update(sessionDeleteMsg{row: rows[0]})
	done := asModel(t, deleted)
	if done.busy != "" || len(done.allRows) != 0 {
		t.Fatalf("delete completion left busy=%q rows=%d", done.busy, len(done.allRows))
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("session file still exists after delete: %v", err)
	}
}

// TestEscDoesNotQuit: esc clears overlays and search but must never quit the
// picker; only q and ctrl+c do.
func TestEscDoesNotQuit(t *testing.T) {
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "x", CWD: "/p/a", LastAt: time.Now(), File: "/t/x.jsonl", FirstUser: "hi"}}
	m := sizedModel(rows)
	m.width, m.height = 70, 20 // too small for the keys box, so "?" opens the overlay
	m.resizeList()

	updated, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if cmd != nil {
		t.Fatalf("esc on the main list produced a command: %#v", cmd())
	}
	if selectedFromModel(t, updated) != nil {
		t.Fatal("esc selected a session")
	}

	// esc collapses the '?' overlay instead of quitting.
	helped, _ := asModel(t, updated).Update(tea.KeyPressMsg(tea.Key{Code: '?'}))
	hm := asModel(t, helped)
	if !hm.help.ShowAll {
		t.Fatal("? did not expand help")
	}
	closed, cmd := hm.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	cm := asModel(t, closed)
	if cm.help.ShowAll {
		t.Fatal("esc did not collapse the help overlay")
	}
	if cmd != nil {
		t.Fatalf("esc on the help overlay produced a command: %#v", cmd())
	}

	// q still quits.
	_, quitCmd := cm.Update(tea.KeyPressMsg(tea.Key{Code: 'q'}))
	if quitCmd == nil {
		t.Fatal("q did not quit")
	}
	if _, ok := quitCmd().(tea.QuitMsg); !ok {
		t.Fatalf("q produced %#v, want tea.QuitMsg", quitCmd())
	}
}

// TestRescanPreservesCursorAndFilters: 'r' re-fires session discovery and the
// reload keeps both the cursor row and the provider filter.
func TestRescanPreservesCursorAndFilters(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a", CWD: "/p/a", LastAt: time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC), File: "/t/a.jsonl", FirstUser: "alpha"},
		{Provider: session.ProviderCodex, ID: "b", CWD: "/p/a", LastAt: time.Date(2026, 6, 22, 11, 0, 0, 0, time.UTC), File: "/t/b.jsonl", FirstUser: "bravo"},
		{Provider: session.ProviderClaude, ID: "c", CWD: "/p/b", LastAt: time.Date(2026, 6, 22, 10, 0, 0, 0, time.UTC), File: "/t/c.jsonl", FirstUser: "charlie"},
	}
	m := sizedModel(rows)

	// Hide claude, then move the cursor to the second codex row.
	filtered, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '2'}))
	m = asModel(t, filtered)
	moved, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	m = asModel(t, moved)
	selected, ok := m.list.SelectedItem().(item)
	if !ok || selected.row.ID != "b" {
		t.Fatalf("cursor setup failed: %#v", m.list.SelectedItem())
	}

	rescanning, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'r'}))
	if cmd == nil {
		t.Fatal("'r' did not produce a rescan command")
	}
	rm := asModel(t, rescanning)
	if !rm.rescanning {
		t.Fatal("'r' did not mark the model as rescanning")
	}
	if rm.busy != "rescan" {
		t.Fatalf("rescan busy = %q, want rescan", rm.busy)
	}
	blocked, _ := rm.Update(tea.KeyPressMsg(tea.Key{Code: 'd'}))
	if got := asModel(t, blocked); got.deleteArmed != "" || got.busy != "rescan" {
		t.Fatalf("mutation was not blocked during rescan: busy=%q armed=%q", got.busy, got.deleteArmed)
	}

	reloaded, _ := rm.Update(sessionsLoadedMsg{rows: rows})
	got := asModel(t, reloaded)
	if got.busy != "" || got.rescanning {
		t.Fatalf("rescan completion left busy=%q rescanning=%v", got.busy, got.rescanning)
	}
	if got.providers[session.ProviderClaude] {
		t.Fatal("rescan re-enabled a provider the user had hidden")
	}
	selected, ok = got.list.SelectedItem().(item)
	if !ok || selected.row.ID != "b" {
		t.Fatalf("rescan lost the cursor: %#v", got.list.SelectedItem())
	}
}

// TestResumeValidationKeepsTUIAlive: enter on a session whose CLI is missing
// must show a status line instead of quitting into a doomed exec.
func TestResumeValidationKeepsTUIAlive(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	rows := []session.Row{{Provider: session.ProviderCodex, ID: "x", CWD: t.TempDir(), LastAt: time.Now(), File: "/t/x.jsonl", FirstUser: "hi"}}
	m := sizedModel(rows)

	updated, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if selectedFromModel(t, updated) != nil {
		t.Fatal("enter selected a session although its CLI is missing")
	}
	if cmd == nil {
		t.Fatal("expected a status-message command explaining the failure")
	}
}

// TestCompoundChooserRejectsMissingAgent: picking an agent whose CLI is not on
// PATH keeps the chooser open and explains the problem.
func TestCompoundChooserRejectsMissingAgent(t *testing.T) {
	withFakeCommands(t, "claude")
	rows := []session.Row{{Provider: session.ProviderClaude, ID: "x", CWD: t.TempDir(), LastAt: time.Now(), File: "/t/x.jsonl", FirstUser: "hi"}}
	m := sizedModel(rows)

	opened, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'C'}))
	om := asModel(t, opened)
	chosen, _ := om.Update(tea.KeyPressMsg(tea.Key{Code: '1'})) // codex, not installed
	cm := asModel(t, chosen)
	if selectedFromModel(t, chosen) != nil {
		t.Fatal("missing agent still produced a selection")
	}
	if !cm.compoundChoosing {
		t.Fatal("chooser closed although the pick was rejected")
	}
	if !strings.Contains(cm.compoundNotice, "codex") {
		t.Fatalf("notice should name the missing CLI: %q", cm.compoundNotice)
	}
}

// TestHelpBarVisibleAt80x24 renders the full browse view at a small terminal
// size with long workspace paths and asserts the keys box keeps its rows.
func TestHelpBarVisibleAt80x24(t *testing.T) {
	long := "/home/user/projects/an-extremely-long-workspace-directory-name/nested/deeper/repo"
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "019eee0c-9361-7330-b0f4-b887cbe7fab6", CWD: long, LastAt: time.Now(), File: long + "/s.jsonl", FirstUser: strings.Repeat("long first message ", 20), LastUser: strings.Repeat("long last message ", 20)},
		{Provider: session.ProviderClaude, ID: "y", CWD: long + "-two", LastAt: time.Now(), File: "/t/y.jsonl", FirstUser: "hi"},
	}
	m := newModel(rows)
	m.width = 80
	m.height = 24
	m.resizeList()

	view := m.browseView()
	if got := lipgloss.Height(view); got > 24 {
		t.Fatalf("browse view height = %d, want <= 24", got)
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("line %d width = %d > 80 (would wrap and push the help bar off-screen): %q", i, w, line)
		}
	}
	bottom := strings.Join(lines[len(lines)-keysPanelHeight:], "\n")
	if !strings.Contains(bottom, "resume") || !strings.Contains(bottom, "quit") {
		t.Fatalf("keys box is not at the bottom:\n%s", bottom)
	}
}

func TestViewsNeverOverflowNarrowTerminal(t *testing.T) {
	row := session.Row{
		Provider:  session.ProviderCodex,
		ID:        "019eee0c-9361-7330-b0f4-b887cbe7fab6",
		CWD:       "/home/user/projects/a-very-long-workspace-name/repo",
		LastAt:    time.Now(),
		File:      "/home/user/.codex/sessions/a-very-long-file.jsonl",
		FirstUser: strings.Repeat("long message ", 20),
	}
	for _, width := range []int{16, 24, 32, 39} {
		m := newModel([]session.Row{row})
		m.width = width
		m.height = 24
		m.resizeList()
		for name, view := range map[string]string{
			"browse":   m.browseView(),
			"compound": func() string { m.compoundRow = &row; return m.compoundView() }(),
		} {
			for index, line := range strings.Split(view, "\n") {
				if got := lipgloss.Width(line); got > width {
					t.Fatalf("%s width %d line %d overflows: %d cells: %q", name, width, index, got, line)
				}
			}
		}
	}
}

// TestHelpShowsProviderStateAndTargets: the help content must surface provider
// filter on/off state plus the current transfer target and scope.
func TestHelpShowsProviderStateAndTargets(t *testing.T) {
	withFakeCommands(t, "claude")
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "c1", CWD: "/p/a", LastAt: time.Now(), File: "/t/c1.jsonl", FirstUser: "hi"},
		{Provider: session.ProviderClaude, ID: "d1", CWD: "/p/b", LastAt: time.Now().Add(-time.Minute), File: "/t/d1.jsonl", FirstUser: "hi"},
	}
	m := sizedModel(rows)
	m.help.ShowAll = true
	m.help.SetWidth(200)

	full := m.helpView()
	for _, want := range []string{"codex:on", "claude:on", "target:claude", "scope:all", "preview:first"} {
		if !strings.Contains(full, want) {
			t.Fatalf("full help missing %q:\n%s", want, full)
		}
	}

	toggled, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '2'}))
	tm := asModel(t, toggled)
	if !strings.Contains(tm.helpView(), "claude:off") {
		t.Fatalf("help does not reflect the disabled provider:\n%s", tm.helpView())
	}
}

// oneSessionPerProvider is the fullest header the picker can show: a session
// for every registered agent.
func oneSessionPerProvider() []session.Row {
	var rows []session.Row
	for index, provider := range session.ProviderOrder() {
		rows = append(rows, session.Row{
			Provider: provider,
			ID:       fmt.Sprintf("s%d", index),
			CWD:      "/p/a",
			LastAt:   time.Now().Add(-time.Duration(index) * time.Minute),
			File:     fmt.Sprintf("/t/s%d.jsonl", index),
		})
	}
	return rows
}

// TestHeaderKeepsProviderTogglesAsWidthShrinks: the header shows which digit
// toggles which agent in the roomiest form that fits, falls back to the bare
// digits before giving the chips up, and never wraps.
func TestHeaderKeepsProviderTogglesAsWidthShrinks(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	rows := oneSessionPerProvider()
	last := fmt.Sprintf("%d %s", len(rows), rows[len(rows)-1].Provider)
	header := func(width int) string {
		m := sizedModel(rows)
		m.width = width
		m.resizeList()
		got := m.headerView()
		if lipgloss.Height(got) != 1 || lipgloss.Width(got) > width {
			t.Fatalf("width %d header is %dx%d: %q", width, lipgloss.Width(got), lipgloss.Height(got), ansi.Strip(got))
		}
		return ansi.Strip(got)
	}

	if got := header(200); !strings.Contains(got, "1 codex") || !strings.Contains(got, last) || !strings.Contains(got, "hand it to another agent") {
		t.Fatalf("wide header should show every agent and the tagline: %q", got)
	}
	// The ninth chip adds nine columns in the tight layout (" 9 angelx").
	for _, width := range []int{140, 110, 109} {
		if got := header(width); !strings.Contains(got, "1 codex") || !strings.Contains(got, last) {
			t.Fatalf("width %d header should still name every agent: %q", width, got)
		}
	}
	digits := make([]string, len(rows))
	for index := range rows {
		digits[index] = fmt.Sprintf(" %d ", index+1)
	}
	if got := header(80); strings.Contains(got, "codex") || !strings.Contains(got, strings.Join(digits, "")) {
		t.Fatalf("80-column header should fall back to digit chips: %q", got)
	}
	want := fmt.Sprintf("%d sessions", len(rows))
	for width := 24; width <= 200; width++ {
		if got := header(width); !strings.Contains(got, want) {
			t.Fatalf("width %d header lost the session count: %q", width, got)
		}
	}
}

// TestHeaderStrikesThroughHiddenProviders: a provider toggled off keeps its
// chip, so the digit that brings it back stays visible.
func TestHeaderStrikesThroughHiddenProviders(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := sizedModel(oneSessionPerProvider())
	m.width = 140
	m.resizeList()
	shown := m.headerView()

	hidden := asModel(t, first(m.Update(tea.KeyPressMsg(tea.Key{Code: '2'})))).headerView()
	plain := ansi.Strip(hidden)
	if !strings.Contains(plain, "2 claude") || !strings.Contains(plain, fmt.Sprintf("%d of %d sessions", len(m.allRows)-1, len(m.allRows))) {
		t.Fatalf("header lost the hidden provider or the filtered count: %q", plain)
	}
	if hidden == shown || !strings.Contains(hidden, m.render.theme.muted.Strikethrough(true).Padding(0, 1).Render("2 claude")) {
		t.Fatalf("hidden provider chip is not struck through: %q", hidden)
	}
}

// TestProviderDigits: the keys box names the digits that toggle something,
// and widens to a range once the exact list would not fit the key column.
func TestProviderDigits(t *testing.T) {
	order := session.ProviderOrder()
	all := make([]int, len(order))
	for index := range order {
		all[index] = index + 1
	}
	whole := fmt.Sprintf("1-%d", len(order))
	for _, tc := range []struct {
		slots []int
		want  string
	}{
		{nil, whole},
		{all, whole},
		{[]int{1}, "1"},
		{[]int{1, 2}, "1-2"},
		{[]int{1, 6}, "1,6"},
		{[]int{1, 2, 6}, "1-2,6"},
		{[]int{2, 4, 6}, "2,4,6"},
		{[]int{1, 2, 3, 6}, "1-3,6"},
		{[]int{1, 2, 4, 6}, "1-6"},
	} {
		providers := make([]session.Provider, len(tc.slots))
		for index, slot := range tc.slots {
			providers[index] = order[slot-1]
		}
		if got := providerDigits(providers); got != tc.want {
			t.Errorf("providerDigits(slots %v) = %q, want %q", tc.slots, got, tc.want)
		}
	}
}

// TestEmptyViewListsScannedDirs: the empty state names the scanned directories
// and their env overrides, and points at 'r' to rescan.
func TestEmptyViewListsScannedDirs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(root, "codex"))
	t.Setenv("CLAUDE_HOME", filepath.Join(root, "claude"))
	t.Setenv("JCODE_HOME", filepath.Join(root, "jcode"))
	t.Setenv("OPENCODE_DATA_HOME", filepath.Join(root, "empty-opencode"))
	t.Setenv("MIMOCODE_HOME", filepath.Join(root, "empty-mimocode"))
	t.Setenv("GEMINI_CLI_HOME", filepath.Join(root, "empty-gemini"))
	t.Setenv("ANTIGRAVITY_HOME", filepath.Join(root, "empty-antigravity"))
	t.Setenv("ANGELX_HOME", filepath.Join(root, "empty-angelx"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(root, "empty-pi"))
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")

	m := sizedModel(nil)
	view := m.emptyView()
	for _, want := range []string{
		filepath.Join(root, "codex", "sessions"),
		filepath.Join(root, "claude", "projects"),
		"CODEX_HOME", "CLAUDE_HOME", "JCODE_HOME", "OPENCODE_DATA_HOME", "MIMOCODE_HOME", "GEMINI_CLI_HOME", "PI_CODING_AGENT_DIR", "PI_CODING_AGENT_SESSION_DIR", "ANTIGRAVITY_HOME",
		"press r to rescan",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("empty view missing %q:\n%s", want, view)
		}
	}
}

// TestDeleteKeepsScrollPosition: deleting a session deep in the list selects
// its neighbour instead of jumping back to the first session.
func TestDeleteKeepsScrollPosition(t *testing.T) {
	now := time.Now()
	rows := make([]session.Row, 0, 60)
	for i := range 60 {
		rows = append(rows, session.Row{
			Provider:  session.ProviderCodex,
			ID:        fmt.Sprintf("s%02d", i),
			CWD:       "/p/a",
			LastAt:    now.Add(-time.Duration(i) * time.Minute),
			File:      fmt.Sprintf("/t/s%02d.jsonl", i),
			FirstUser: "hi",
		})
	}
	m := sizedModel(rows)
	selectRowItem(&m.list, rows[45])
	page := m.list.Paginator.Page
	if page == 0 {
		t.Fatal("test setup: row 45 should not be on the first page")
	}

	updated, _ := m.Update(sessionDeleteMsg{row: rows[45]})
	done := asModel(t, updated)
	sel, ok := done.list.SelectedItem().(item)
	if !ok || sel.row.ID != "s46" {
		t.Fatalf("selection after delete = %#v, want s46", done.list.SelectedItem())
	}
	if done.list.Paginator.Page != page {
		t.Fatalf("page after delete = %d, want %d", done.list.Paginator.Page, page)
	}

	// Deleting the last row falls back to the one before it.
	selectRowItem(&done.list, rows[59])
	updated, _ = done.Update(sessionDeleteMsg{row: rows[59]})
	sel, ok = asModel(t, updated).list.SelectedItem().(item)
	if !ok || sel.row.ID != "s58" {
		t.Fatalf("selection after deleting last row = %#v, want s58", asModel(t, updated).list.SelectedItem())
	}
}

// TestSearchResultsAreNewestFirstAcrossWorkspaces: results must not inherit
// the grouped order, where a whole workspace precedes a newer match elsewhere.
func TestSearchResultsAreNewestFirstAcrossWorkspaces(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a-new", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 15, 0, 0, 0, time.UTC), File: "/t/a1.jsonl", FirstUser: "fix login"},
		{Provider: session.ProviderClaude, ID: "b-mid", CWD: "/p/beta", LastAt: time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC), File: "/t/b1.jsonl", FirstUser: "fix login"},
		{Provider: session.ProviderCodex, ID: "a-old", CWD: "/p/alpha", LastAt: time.Date(2026, 6, 22, 9, 0, 0, 0, time.UTC), File: "/t/a2.jsonl", FirstUser: "fix login"},
	}
	m := sizedModel(rows)
	searching, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '/'}))
	got := asModel(t, searching)
	got.list.SetFilterText("login")
	var ids []string
	for _, it := range got.list.VisibleItems() {
		ids = append(ids, it.(item).row.ID)
	}
	if !reflect.DeepEqual(ids, []string{"a-new", "b-mid", "a-old"}) {
		t.Fatalf("search order = %v, want newest first across workspaces", ids)
	}
}

func TestSearchAppliesCurrentResultsBeforeSessionActions(t *testing.T) {
	now := time.Now()
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "newest", CWD: "/p/alpha", LastAt: now, FirstUser: "fix login"},
		{Provider: session.ProviderClaude, ID: "matching", CWD: "/p/beta", LastAt: now.Add(-time.Hour), FirstUser: "review checkout"},
	}
	for _, tc := range []struct {
		name  string
		prior string
		query string
		want  string
	}{
		{name: "replace unfiltered results", query: "checkout", want: "matching"},
		{name: "replace empty results", prior: "missing", query: "checkout", want: "matching"},
		{name: "apply empty results", prior: "login", query: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := sizedModel(rows)
			update := func(msg tea.Msg) {
				updated, _ := m.Update(msg)
				m = asModel(t, updated)
			}
			update(tea.KeyPressMsg(tea.Key{Code: '/'}))
			if tc.prior != "" {
				update(tea.PasteMsg{Content: tc.prior})
				update(list.FilterMatchesMsg{})
				update(tea.KeyPressMsg(tea.Key{Code: 'u', Mod: tea.ModCtrl}))
			}
			update(tea.PasteMsg{Content: tc.query})
			// Accept and act before Bubble Tea delivers the asynchronous filter result.
			update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			if !m.list.IsFiltered() || m.list.FilterValue() != tc.query {
				t.Fatalf("search %q was lost on Enter: state=%s query=%q", tc.query, m.list.FilterState(), m.list.FilterValue())
			}
			checkSelection := func() {
				t.Helper()
				if tc.want == "" {
					if m.list.SelectedItem() != nil || len(m.list.VisibleItems()) != 0 {
						t.Fatalf("empty search still shows a session: %#v", m.list.SelectedItem())
					}
				} else if selected, ok := m.list.SelectedItem().(item); !ok || selected.row.ID != tc.want {
					t.Fatalf("selected %#v, want session %q", m.list.SelectedItem(), tc.want)
				}
			}
			checkSelection()
			update(tea.KeyPressMsg(tea.Key{Code: 'n'}))
			if tc.want == "" {
				if m.continuation != nil {
					t.Fatalf("empty search opened a branch for %q", m.continuation.row.ID)
				}
			} else if m.continuation == nil || m.continuation.row.ID != tc.want {
				t.Fatalf("branch chooser did not open for session %q", tc.want)
			}
			update(list.FilterMatchesMsg{})
			checkSelection()
		})
	}
}

func TestCancelledSearchRestoresGroups(t *testing.T) {
	rows := []session.Row{
		{Provider: session.ProviderCodex, ID: "a", CWD: "/p/alpha", LastAt: time.Now(), File: "/t/a.jsonl", FirstUser: "alpha"},
		{Provider: session.ProviderClaude, ID: "b", CWD: "/p/beta", LastAt: time.Now().Add(-time.Hour), File: "/t/b.jsonl", FirstUser: "bravo"},
	}
	m := sizedModel(rows)
	searching, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '/'}))
	cancelled, _ := asModel(t, searching).Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	got := asModel(t, cancelled)
	if headers := len(got.list.VisibleItems()) - sessionCount(got.list.VisibleItems()); headers != 2 {
		t.Fatalf("workspace headers after cancelling search = %d, want 2", headers)
	}
	if sel, ok := got.list.SelectedItem().(item); !ok || sel.row.ID != "a" {
		t.Fatalf("cancelling search lost the selected session: %#v", got.list.SelectedItem())
	}
}

// TestShortHandoffPreviewShowsDrops: the 4-row panel still offers the second
// x, so it must also say what the copy leaves behind, warnings or not.
func TestShortHandoffPreviewShowsDrops(t *testing.T) {
	row := session.Row{Provider: session.ProviderCodex, ID: "source", LastAt: time.Now(), File: "/tmp/source.jsonl", FirstUser: "hi"}
	m := sizedModel([]session.Row{row})
	m.width, m.height = 80, 18
	m.resizeList()
	m.pendingConvert = &pendingConversion{rowKey: rowKey(row), target: session.ProviderClaude, preview: session.ConversionPreview{
		SourceProvider: session.ProviderCodex,
		TargetProvider: session.ProviderClaude,
		Scope:          "all",
		Dropped:        []string{"tool calls", "runtime state"},
		Warnings:       []string{"source workspace is unknown"},
	}}
	detail := m.detailView()
	for _, want := range []string{"drops", "tool calls", "x again"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("short preview missing %q:\n%s", want, detail)
		}
	}
}
