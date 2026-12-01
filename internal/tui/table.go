package tui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/aytzey/showagent/internal/session"
)

const (
	gutterWidth        = 2
	tableProviderWidth = 8
	tableDateWidth     = 16
	// tableAgeWidth fits every relativeTime value ("just now", "59m ago").
	tableAgeWidth = 8
)

// PrintTable renders the plain, unstyled table used when output is piped or
// 'showagent list' runs. width is the terminal width; values <= 0 fall back
// to 120. Session ids and agent names are always printed in full so the
// output stays usable with 'showagent resume <id>' and 'convert --to <agent>'.
func PrintTable(w io.Writer, width int, rows []session.Row) {
	if width <= 0 {
		width = 120
	}
	idWidth, agentWidth := len("ID"), tableProviderWidth
	for _, row := range rows {
		idWidth = max(idWidth, lipgloss.Width(session.SafeDisplayText(row.ID)))
		agentWidth = max(agentWidth, lipgloss.Width(string(row.Provider)))
	}
	_, _ = fmt.Fprintln(w, plainLine(width, idWidth, agentWidth, "ID", "AGENT", "UPDATED", "WORKSPACE", "USER MESSAGE"))
	for _, row := range rows {
		_, _ = fmt.Fprintln(w, plainLine(
			width,
			idWidth,
			agentWidth,
			session.SafeDisplayText(row.ID),
			string(row.Provider),
			localTime(row.LastAt),
			session.SafeDisplayText(row.CWD),
			session.SafeDisplayText(previewFor(row, firstMessage)),
		))
	}
}

// plainLine lays out one plain-table row. The id and agent columns are never
// truncated; the workspace and message columns absorb whatever width remains.
func plainLine(width, idWidth, agentWidth int, id, provider, date, cwd, preview string) string {
	rest := width - gutterWidth - idWidth - agentWidth - tableDateWidth - 4
	cw := clamp(rest/2, 10, 46)
	vw := max(1, rest-cw-1)
	line := "  " + fmt.Sprintf(
		"%-*s %-*s %-*s %-*s %s",
		idWidth, id,
		agentWidth, provider,
		tableDateWidth, truncateCells(date, tableDateWidth),
		cw, truncateMiddle(cwd, cw),
		truncateCells(preview, vw),
	)
	return strings.TrimRight(line, " ")
}

func (m model) layoutBar() string {
	th := m.render.theme
	choices := make([]string, 0, len(layoutNames))
	for i, name := range layoutNames {
		if workspaceLayout(i) == m.layout {
			choices = append(choices, th.workspace.Render("["+name+"]"))
		} else {
			choices = append(choices, th.muted.Render(name))
		}
	}
	key := th.keyCap.Render("v") + " "
	bar := key + th.muted.Render("view") + "   " + strings.Join(choices, "   ")
	if lipgloss.Width(bar) > m.width {
		return key + "[" + layoutNames[m.layout] + "]"
	}
	hint := ""
	if m.layout == treeLayout {
		hint = "← parent/fold   → open"
	} else if m.layout == repoLayout && m.repoScanning {
		hint = "finding Git roots…"
	}
	if hint != "" && lipgloss.Width(bar)+lipgloss.Width(hint)+4 <= m.width {
		bar += "    " + th.hint.Render(hint)
	}
	return bar
}

func treeGutter(width int) int { return min(12, max(3, width/9)) }

func fitGuide(guide string, width int) string {
	runes := []rune(guide)
	if len(runes) <= width {
		return guide
	}
	return "…" + string(runes[len(runes)-width+1:])
}

func columnHeader(th *theme, width int, mode previewMode, flat bool, layout workspaceLayout) string {
	inset, location := "", "WORKSPACE"
	if !flat && layout == treeLayout {
		inset = strings.Repeat(" ", treeGutter(width))
	}
	if !flat && layout == repoLayout {
		location = "IN REPO"
	}
	line := composeLine(width-len(inset), flat || layout == repoLayout, "  ", "AGENT", "UPDATED", location, strings.ToUpper(modeLong(mode)))
	return th.header.Render(inset + line)
}

func renderGroupHeader(th *theme, width int, h headerItem, selected bool) string {
	if width <= 0 {
		width = 80
	}
	count := fmt.Sprintf(" (%d)", h.count)
	icon := "▾"
	if h.collapsed {
		icon = "▸"
	}
	if h.folder.name != "" {
		available := max(1, width-2-lipgloss.Width(count))
		nameWidth := available
		if h.folder.parent != "" && available >= 14 {
			nameWidth -= min(available*2/5, 2+lipgloss.Width(h.folder.parent))
		}
		name := icon + " " + truncateMiddle(h.folder.name, nameWidth)
		meta := count
		if room := width - lipgloss.Width(name+meta) - 2; room >= 4 && h.folder.parent != "" {
			meta += "  " + ansi.Truncate(h.folder.parent, room, "…")
		}
		if selected {
			return th.selected.Width(width).Render(truncateCells(name+meta, width))
		}
		return padCells(truncateCells(th.groupHeader.Render(name)+th.muted.Render(meta), width), width)
	}
	label := collapseHome(session.SafeDisplayText(h.path))
	if h.label != "" {
		label = session.SafeDisplayText(h.label)
	}
	if label == "" {
		label = "(unknown workspace)"
	}
	if h.repo {
		label = "git · " + label
	}
	label = fitGuide(h.guide, treeGutter(width)) + icon + " " + label
	text := truncateMiddle(label, max(1, width-lipgloss.Width(count))) + count
	if selected {
		return th.selected.Width(width).Render(truncateCells(text, width))
	}
	return th.groupHeader.Width(width).Render(truncateCells(text, width))
}

func baseName(path string) string {
	return filepath.Base(filepath.Clean(path))
}

func collapseHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if path == home {
			return "~"
		}
		if strings.HasPrefix(path, home+string(filepath.Separator)) {
			return "~" + path[len(home):]
		}
	}
	return path
}

// renderTableRow draws one session. withWorkspace is false in the grouped view,
// where the group header already names the workspace and the message gets the
// space instead.
func renderTableRow(th *theme, width int, it item, mode previewMode, selected, withWorkspace bool) string {
	row := it.row
	guide := ""
	if it.depth > 0 {
		inset := treeGutter(width)
		guide = padCells(fitGuide(it.guide, inset), inset)
		width -= inset
	}
	pw, dw, cw, vw := tableWidths(width, withWorkspace)
	date := relativeTime(row.LastAt)
	workspace := collapseHome(session.SafeDisplayText(row.CWD))
	if it.location != "" {
		workspace = session.SafeDisplayText(it.location)
		if subfolder, ok := strings.CutPrefix(workspace, "./"); ok && subfolder != "" {
			workspace = "↳ " + truncateMiddle(subfolder, max(1, cw-2))
		}
	}
	preview := emptyFallback(session.SafeDisplayText(previewFor(row, mode)))

	if selected {
		line := composeLine(width, withWorkspace, "❯ ", providerPlainLabel(th, string(row.Provider), pw), date, workspace, preview)
		return th.workspaceDim.Render(guide) + th.selected.Width(width).Render(line)
	}

	cells := []string{
		providerBadge(th, string(row.Provider), pw),
		th.date.Width(dw).Render(truncateCells(date, dw)),
	}
	if cw > 0 {
		cells = append(cells, renderWorkspaceCell(th, workspace, cw))
	}
	cells = append(cells, th.message.Width(vw).Render(truncateCells(preview, vw)))
	return th.workspaceDim.Render(guide) + padCells("  "+strings.Join(cells, " "), width)
}

func providerBadge(th *theme, provider string, width int) string {
	label := providerPlainLabel(th, provider, width)
	return th.badgeFor(session.Provider(provider)).Width(width).Render(label)
}

// providerPlainLabel is the badge text laid out in width: centered on a filled
// badge, left-aligned where badges are plain text. A name too long for the
// padded form drops the padding and then its trailing letters, so a badge
// reads "OPENCODE" or "ANTIGRAV" rather than ending in an ellipsis.
func providerPlainLabel(th *theme, provider string, width int) string {
	name := strings.ToUpper(provider)
	if th.plainBadges {
		return padCells(ansi.Truncate(name, width, ""), width)
	}
	if lipgloss.Width(name)+2 <= width {
		name = " " + name + " "
	}
	return centerCell(ansi.Truncate(name, width, ""), width)
}

func renderWorkspaceCell(th *theme, cwd string, width int) string {
	value := truncateMiddle(cwd, width)
	base := filepath.Base(filepath.Clean(cwd))
	index := strings.LastIndex(value, base)
	if index <= 0 {
		return th.workspaceDim.Width(width).Render(value)
	}
	rendered := th.workspaceDim.Render(value[:index]) + th.workspace.Render(value[index:])
	return padCells(rendered, width)
}

func composeLine(width int, withWorkspace bool, gutter, provider, date, cwd, preview string) string {
	pw, dw, cw, vw := tableWidths(width, withWorkspace)
	cells := []string{padCells(truncateCells(provider, pw), pw), padCells(truncateCells(date, dw), dw)}
	if cw > 0 {
		cells = append(cells, padCells(truncateMiddle(cwd, cw), cw))
	}
	cells = append(cells, truncateCells(preview, vw))
	return padCells(truncateCells(gutter+strings.Join(cells, " "), width), width)
}

// tableWidths splits a picker row into columns; cwd is 0 without the
// workspace column. Cells are separated by single spaces.
func tableWidths(width int, withWorkspace bool) (provider, date, cwd, preview int) {
	inner := width - gutterWidth
	gaps := 2
	if withWorkspace {
		gaps = 3
	}
	provider, date = tableProviderWidth, tableAgeWidth
	if inner < provider+date+gaps+10 {
		provider = min(provider, max(3, inner/5))
		date = min(date, max(5, inner/4))
	}
	rest := max(2, inner-provider-date-gaps)
	if withWorkspace {
		cwd = min(clamp(inner/3, 10, 46), rest/2)
	}
	return provider, date, cwd, max(1, rest-cwd)
}

func previewFor(row session.Row, mode previewMode) string {
	first := emptyFallback(row.FirstUser)
	last := bestLast(row)
	switch mode {
	case lastMessage:
		return emptyFallback(last)
	case bothMessages:
		if row.FirstUser != "" && row.LastUser != "" && row.FirstUser != row.LastUser {
			return row.FirstUser + " | " + row.LastUser
		}
	}
	return first
}

func bestLast(row session.Row) string {
	if row.LastUser != "" {
		return row.LastUser
	}
	return row.FirstUser
}

func modeShort(mode previewMode) string {
	switch mode {
	case lastMessage:
		return "latest"
	case bothMessages:
		return "first+latest"
	default:
		return "first"
	}
}

func relativeTime(value time.Time) string {
	if value.IsZero() {
		return "unknown"
	}
	d := time.Since(value)
	switch {
	case d < -time.Minute:
		return value.Local().Format("Jan 02")
	case d < time.Minute:
		// A session written a moment ago can carry a stamp slightly ahead of
		// the clock: each copied turn is stamped one millisecond later.
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return value.Local().Format("Jan 02")
	}
}

func localTime(value time.Time) string {
	if value.IsZero() {
		return "unknown"
	}
	return value.Local().Format("2006-01-02 15:04")
}

func emptyFallback(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(none)"
	}
	return value
}

func centerCell(value string, width int) string {
	value = truncateCells(value, width)
	valueWidth := lipgloss.Width(value)
	if valueWidth >= width {
		return value
	}
	left := (width - valueWidth) / 2
	right := width - valueWidth - left
	return strings.Repeat(" ", left) + value + strings.Repeat(" ", right)
}

func padCells(value string, width int) string {
	if width <= 0 {
		return ""
	}
	cellWidth := lipgloss.Width(value)
	if cellWidth >= width {
		return value
	}
	return value + strings.Repeat(" ", width-cellWidth)
}

func truncateCells(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	if width <= 3 {
		return ansi.Truncate(value, width, "")
	}
	return ansi.Truncate(value, width, "...")
}

func truncateMiddle(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	if width <= 3 {
		return truncateCells(value, width)
	}
	clean := filepath.Clean(value)
	// Bias the budget toward the suffix: the basename side is what tells
	// sibling workspaces apart.
	right := min(2*width/3, lipgloss.Width(clean))
	suffix := rightCells(clean, right)
	prefixWidth := width - lipgloss.Width(suffix) - 1
	return ansi.Truncate(clean, prefixWidth, "") + "…" + suffix
}

func rightCells(value string, width int) string {
	for cells := lipgloss.Width(value); cells > width && value != ""; {
		cluster, n := ansi.FirstGraphemeCluster(value, ansi.GraphemeWidth)
		value = value[len(cluster):]
		cells -= n
	}
	return value
}

func clamp(value, low, high int) int {
	return min(max(value, low), high)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
