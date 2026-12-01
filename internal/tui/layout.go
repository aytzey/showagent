package tui

import (
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/aytzey/showagent/internal/session"
)

type workspaceLayout int

const (
	folderLayout workspaceLayout = iota
	treeLayout
	repoLayout
	layoutCount
)

var layoutNames = [...]string{"Folders", "Tree", "Repos"}

type folderHeading struct {
	name   string
	parent string
}

// Use the nearest parent unless several folders share that ending.
func folderHeadings(paths []string) map[string]folderHeading {
	headings := make(map[string]folderHeading, len(paths))
	endings := make(map[string]int)
	for _, cwd := range paths {
		path := session.SafeDisplayText(cwd)
		if path == "" {
			path = "(unknown workspace)"
		} else {
			path = filepath.ToSlash(collapseHome(filepath.Clean(path)))
		}
		headings[cwd] = folderHeading{name: path}
		for tail := path; tail != ""; {
			endings[tail]++
			_, tail, _ = strings.Cut(tail, "/")
		}
	}
	for cwd, heading := range headings {
		path := heading.name
		leaf := strings.LastIndexByte(path, '/')
		if leaf < 0 || leaf == len(path)-1 {
			continue
		}
		start := leaf
		for start > 0 {
			slash := strings.LastIndexByte(path[:start], '/')
			if slash < 0 || endings[path[slash+1:]] == 1 {
				start = slash + 1
				break
			}
			start = slash
		}
		parent := path[start:leaf]
		if leaf == 0 {
			parent = "/"
		}
		headings[cwd] = folderHeading{name: path[leaf+1:], parent: parent}
	}
	return headings
}

// Paths with no local filesystem meaning (including unknown workspaces)
// are standalone groups. Never resolve a relative historical cwd against ours.
func parentFolder(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	parent := filepath.Dir(path)
	if path == parent {
		return ""
	}
	return parent
}

func folderPath(cwd string) string {
	if filepath.IsAbs(cwd) {
		return filepath.Clean(cwd)
	}
	return cwd
}

type folderNode struct {
	path     string
	children []*folderNode
	rows     []session.Row
	count    int
}

func treeItems(rows []session.Row, folded map[string]bool) []list.Item {
	nodes := make(map[string]*folderNode)
	var roots []*folderNode
	var nodeFor func(string) *folderNode
	nodeFor = func(path string) *folderNode {
		if node := nodes[path]; node != nil {
			return node
		}
		node := &folderNode{path: path}
		nodes[path] = node
		if parent := parentFolder(path); parent != "" {
			p := nodeFor(parent)
			p.children = append(p.children, node)
		} else {
			roots = append(roots, node)
		}
		return node
	}
	for _, row := range rows {
		path := folderPath(row.CWD)
		node := nodeFor(path)
		node.rows = append(node.rows, row)
		node.count++
		for p := parentFolder(path); p != ""; p = parentFolder(p) {
			nodes[p].count++
		}
	}
	var items []list.Item
	var visit func(*folderNode, string, int, string, bool)
	visit = func(n *folderNode, parent string, depth int, stem string, last bool) {
		// Start at the first useful root. Below it, every folder is navigable.
		for depth == 0 && len(n.rows) == 0 && len(n.children) == 1 {
			n = n.children[0]
		}
		label := collapseHome(n.path)
		guide := ""
		if parent != "" {
			label, _ = filepath.Rel(parent, n.path)
			guide = stem + treeElbow(last)
			if last {
				stem += "  "
			} else {
				stem += "│ "
			}
		}
		items = append(items, headerItem{path: n.path, label: label, depth: depth, guide: guide, count: n.count, collapsed: folded[n.path]})
		if folded[n.path] {
			return
		}
		for i, row := range n.rows {
			items = append(items, item{row: row, depth: depth + 1, guide: stem + treeElbow(i+1 == len(n.rows) && len(n.children) == 0)})
		}
		for i, child := range n.children {
			visit(child, n.path, depth+1, stem, i+1 == len(n.children))
		}
	}
	for _, root := range roots {
		visit(root, "", 0, "", true)
	}
	return items
}

func treeElbow(last bool) string {
	if last {
		return "└─"
	}
	return "├─"
}

// A worktree or submodule uses a gitfile in place of a .git directory.
func isGitRoot(path string) bool {
	marker := filepath.Join(path, ".git")
	info, err := os.Stat(marker)
	if err != nil {
		return false
	}
	if !info.IsDir() {
		if !info.Mode().IsRegular() || info.Size() > 8192 {
			return false
		}
		data, err := os.ReadFile(marker)
		target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
		if err != nil || !ok || target == "" {
			return false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(path, target)
		}
		marker = target
	}
	head, err := os.Stat(filepath.Join(marker, "HEAD"))
	return err == nil && head.Mode().IsRegular()
}

func nearestRepo(path string, memo map[string]string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	if root, ok := memo[path]; ok {
		return root
	}
	root := path
	if !isGitRoot(path) {
		root = nearestRepo(parentFolder(path), memo)
	}
	memo[path] = root
	return root
}

type repoRootsMsg struct {
	generation int
	roots      map[string]string
}

// Probe distinct directories off the UI thread, only when Repos is in use.
func (m *model) scanRepos() tea.Cmd {
	if m.layout != repoLayout || m.repoScanning {
		return nil
	}
	missing := make(map[string]string)
	for _, row := range m.allRows {
		if _, ok := m.repoRoots[row.CWD]; !ok {
			missing[row.CWD] = ""
		}
	}
	if len(missing) == 0 {
		return nil
	}
	m.repoScanning = true
	generation := m.repoGeneration
	return func() tea.Msg {
		memo := make(map[string]string)
		for path := range missing {
			missing[path] = nearestRepo(folderPath(path), memo)
		}
		return repoRootsMsg{generation, missing}
	}
}

func (m *model) revealWorkspace(cwd string) {
	folded := m.folded[m.layout]
	switch m.layout {
	case treeLayout:
		path := folderPath(cwd)
		delete(folded, path)
		for p := parentFolder(path); p != ""; p = parentFolder(p) {
			delete(folded, p)
		}
	case repoLayout:
		if root := m.repoRoots[cwd]; root != "" {
			delete(folded, root)
		} else {
			delete(folded, cwd)
		}
	default:
		delete(folded, cwd)
	}
}

func (m model) cycleLayout() (tea.Model, tea.Cmd) {
	selected := m.list.SelectedItem()
	var anchor session.Row
	switch it := selected.(type) {
	case item:
		anchor = it.row
	case headerItem:
		for _, row := range m.allRows {
			if m.providers[row.Provider] && m.folderContains(it.path, row.CWD) {
				anchor = row
				break
			}
		}
	}
	m.list.ResetFilter()
	m.layout = (m.layout + 1) % layoutCount
	m.deleteArmed, m.pendingConvert = "", nil
	if anchor.ID != "" {
		m.revealWorkspace(anchor.CWD)
	}
	cmd := m.rebuildList()
	selectRowItem(&m.list, anchor)
	if h, ok := selected.(headerItem); ok {
		path := h.path
		if m.layout == repoLayout && m.repoRoots[anchor.CWD] != "" {
			path = m.repoRoots[anchor.CWD]
		}
		selectHeaderItem(&m.list, path)
	}
	cmd = tea.Batch(cmd, m.scanRepos())
	return m, cmd
}

func (m model) folderContains(path, cwd string) bool {
	switch m.layout {
	case repoLayout:
		if root := m.repoRoots[cwd]; root != "" {
			return root == path
		}
	case treeLayout:
		for p := folderPath(cwd); p != ""; p = parentFolder(p) {
			if p == path {
				return true
			}
		}
	}
	return cwd == path
}

func (m model) treeArrow(right bool) (tea.Model, tea.Cmd) {
	selected := m.list.SelectedItem()
	index := m.list.Index()
	visible := m.list.VisibleItems()
	depth := 0
	switch it := selected.(type) {
	case headerItem:
		if it.collapsed == right {
			return m.toggleGroup(it.path)
		}
		if right && index+1 < len(visible) {
			m.list.Select(index + 1)
			return m, nil
		}
		depth = it.depth
	case item:
		if right {
			return m, nil
		}
		depth = it.depth
	default:
		return m, nil
	}
	for i := index - 1; i >= 0; i-- {
		if h, ok := visible[i].(headerItem); ok && h.depth < depth {
			m.list.Select(i)
			m.reconcileDeleteArm()
			m.reconcilePendingConversion()
			break
		}
	}
	return m, nil
}
