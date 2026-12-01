package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/aytzey/showagent/internal/session"
)

func layoutKey(t *testing.T, m model, code rune) model {
	t.Helper()
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: code}))
	return asModel(t, next)
}

func TestFoldersUseShortDistinctHeadings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := filepath.VolumeName(home) + string(filepath.Separator)
	base := filepath.Join(home, "very-long-shared-prefix", "projects")
	rows := []session.Row{
		{ID: "1", CWD: filepath.Join(base, "shop", "services", "api")},
		{ID: "2", CWD: filepath.Join(base, "studio", "services", "api")},
		{ID: "3", CWD: filepath.Join(base, "shop", "jobs")},
		{ID: "4", CWD: home}, {ID: "5", CWD: root}, {ID: "6"},
	}
	want := []string{"api (1)  shop/services", "api (1)  studio/services", "jobs (1)  shop", "~ (1)", filepath.ToSlash(root) + " (1)", "(unknown workspace) (1)"}
	items := groupedItems(rows, map[string]bool{rows[0].CWD: true})
	var index int
	for _, entry := range items {
		h, ok := entry.(headerItem)
		if !ok {
			continue
		}
		for _, width := range []int{32, 80} {
			for _, selected := range []bool{false, true} {
				got := strings.TrimRight(ansi.Strip(renderGroupHeader(monoTheme(), width, h, selected)), " ")
				glyph := "▾ "
				if index == 0 {
					glyph = "▸ "
				}
				if got != glyph+want[index] || h.path != rows[index].CWD {
					t.Fatalf("group %d: %q (%s)", index, got, h.path)
				}
			}
		}
		index++
	}
	if index != len(rows) {
		t.Fatalf("got %d groups for %d paths", index, len(rows))
	}
}

func TestFolderDetailsWrapTheRecordedPath(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	path := filepath.Join(base, "Documents", "client-projects", "platform", "backends", "shop", "services", "api")
	m := sizedModel([]session.Row{{ID: "one", Provider: session.ProviderCodex, CWD: path}})
	m.width, m.height = 48, 32
	m.resizeList()
	selectHeaderItem(&m.list, path)
	view := ansi.Strip(m.detailView())
	var seen string
	for _, line := range strings.Split(view, "\n") {
		value := strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "│"))
		value = strings.TrimSpace(strings.TrimPrefix(value, "path"))
		if strings.HasPrefix(value, "sessions") {
			break
		}
		if !strings.Contains(value, "─") {
			seen += value
		}
	}
	if seen != collapseHome(path) {
		t.Fatalf("wrapped path = %q\n%s", seen, view)
	}
}

func TestNarrowFolderHeadingKeepsLongNameSuffix(t *testing.T) {
	path := filepath.Join("projects", "payments", "取引-"+strings.Repeat("backend-", 5)+"worker")
	header := groupedItems([]session.Row{{CWD: path}}, nil)[0].(headerItem)
	got := ansi.Strip(renderGroupHeader(monoTheme(), 32, header, false))
	if lipgloss.Width(got) != 32 || !strings.Contains(got, "…") || !strings.Contains(got, "worker (1)  payments") {
		t.Fatal(got)
	}
}

func TestFolderTreeIncludesParentsAndDirectSessions(t *testing.T) {
	base := t.TempDir()
	paths := []string{"shop/apps/web", "shop", "shop/apps/api", "shop-old"}
	var rows []session.Row
	for _, p := range paths {
		rows = append(rows, session.Row{Provider: session.ProviderCodex, ID: p, CWD: filepath.Join(base, p)})
	}
	describe := func(items []list.Item) []string {
		var lines []string
		for _, entry := range items {
			switch e := entry.(type) {
			case headerItem:
				rel, err := filepath.Rel(base, e.path)
				if err != nil {
					t.Fatal(err)
				}
				lines = append(lines, fmt.Sprintf("%d %s %d", e.depth, filepath.ToSlash(rel), e.count))
			case item:
				lines = append(lines, fmt.Sprintf("%d @%s", e.depth, e.row.ID))
			}
		}
		return lines
	}
	want := []string{"0 . 4", "1 shop 3", "2 @shop", "2 shop/apps 2", "3 shop/apps/web 1", "4 @shop/apps/web", "3 shop/apps/api 1", "4 @shop/apps/api", "1 shop-old 1", "2 @shop-old"}
	if got := describe(treeItems(rows, nil)); !slices.Equal(got, want) {
		t.Fatalf("tree = %v", got)
	}
	folded := map[string]bool{filepath.Join(base, "shop", "apps"): true}
	if got := describe(treeItems(rows, folded)); !slices.Equal(got, append(slices.Clone(want[:4]), want[8:]...)) {
		t.Fatalf("folded tree = %v", got)
	}
}

func TestRepositoryGroupsUseNearestGitMarker(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "shop")
	nested := filepath.Join(repo, "vendor", "nested")
	meta := filepath.Join(base, "git-data")
	for _, d := range []string{filepath.Join(repo, ".git"), nested, meta} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []string{filepath.Join(repo, ".git", "HEAD"), filepath.Join(meta, "HEAD")} {
		if err := os.WriteFile(target, []byte("ref: refs/heads/main\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pointer, err := filepath.Rel(nested, meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, ".git"), []byte("gitdir: "+pointer+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(repo, "api"), repo, filepath.Join(nested, "src"), "unknown"}
	var rows []session.Row
	for i, path := range paths {
		rows = append(rows, session.Row{Provider: session.ProviderCodex, ID: fmt.Sprint(i), CWD: path})
	}
	m := sizedModel(rows)
	m = layoutKey(t, m, 'v')
	next, scan := m.cycleLayout()
	m = asModel(t, next)
	if !m.repoScanning || scan == nil {
		t.Fatal("expected asynchronous Git discovery")
	}
	next, _ = m.Update(scan())
	m = asModel(t, next)
	items := m.list.Items()
	if len(items) != 7 {
		t.Fatalf("expected three groups, got %#v", items)
	}
	h := items[0].(headerItem)
	if h.path != repo || !h.repo || h.count != 2 || items[1].(item).location != "./api" || items[2].(item).location != "./" ||
		items[3].(headerItem).path != nested || items[4].(item).location != "./src" || items[5].(headerItem).repo || items[6].(item).location != "—" {
		t.Fatalf("repo layout: %#v", items)
	}
	if m.scanRepos() != nil {
		t.Fatal("resolved paths scheduled again")
	}
	before := m.repoRoots[repo]
	next, _ = m.Update(repoRootsMsg{generation: -1, roots: map[string]string{repo: "stale"}})
	if asModel(t, next).repoRoots[repo] != before {
		t.Fatal("stale probe changed grouping")
	}
}

func TestLayoutSelectionSearchAndTreeNavigation(t *testing.T) {
	base := t.TempDir()
	rows := []session.Row{
		{Provider: session.ProviderCodex, CWD: base, ID: "one", FirstUser: "release"},
		{Provider: session.ProviderClaude, CWD: filepath.Join(base, "api", "jobs"), ID: "two", FirstUser: "retry invoices"},
	}
	m := sizedModel(rows)
	selectRowItem(&m.list, rows[1])
	m = layoutKey(t, m, 'v')
	if got := m.list.SelectedItem().(item).row.ID; got != "two" {
		t.Fatal(got)
	}
	m = layoutKey(t, m, tea.KeyLeft)
	m = layoutKey(t, m, tea.KeyLeft)
	if h := m.list.SelectedItem().(headerItem); h.path != rows[1].CWD || !h.collapsed {
		t.Fatal(h)
	}
	m = layoutKey(t, m, tea.KeyLeft)
	if h := m.list.SelectedItem().(headerItem); h.path != filepath.Dir(rows[1].CWD) {
		t.Fatal(h)
	}
	m = layoutKey(t, m, tea.KeyRight)
	m = layoutKey(t, m, '/')
	m.list.SetFilterText("invoices")
	m.refreshSessionList()
	m = layoutKey(t, m, tea.KeyEsc)
	if m.layout != treeLayout || m.list.SelectedItem().(item).row.ID != "two" {
		t.Fatal("search lost the selected session")
	}
	for _, want := range []workspaceLayout{repoLayout, folderLayout, treeLayout} {
		m = layoutKey(t, m, 'v')
		if m.layout != want || m.list.SelectedItem().(item).row.ID != "two" {
			t.Fatal("view switch lost session", want)
		}
		for _, width := range []int{25, 48, 100} {
			m.width, m.height = width, 20
			m.resizeList()
			view := ansi.Strip(m.browseView())
			if !strings.Contains(view, "["+layoutNames[want]+"]") {
				t.Fatal(view)
			}
			for _, line := range strings.Split(view, "\n") {
				if lipgloss.Width(line) > width {
					t.Fatalf("overflow: %q", line)
				}
			}
		}
	}
}
