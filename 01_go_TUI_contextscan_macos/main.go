package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const startDir = "/Users/edwinr/Documents/Projects/Prgraming_01/01_testrepos"

const tableHeight = 12
const leftVisible = 14

var groupProgramming = []string{
	".go", ".py", ".js", ".ts", ".jsx", ".tsx",
	".java", ".c", ".h", ".cpp", ".hpp", ".rs",
	".rb", ".php", ".sh", ".bash", ".zsh",
	".yaml", ".yml", ".toml", ".json",
	".md", ".gitignore", ".env",
	".dockerfile", ".makefile", ".ini", ".cfg",
	".sql",
}

var groupData = []string{
	".csv", ".tsv", ".parquet", ".db", ".sqlite",
	".log", ".dat", ".bin", ".xlsx", ".xls",
	".txt", ".xml",
}

type rowKind int

const (
	rowExt rowKind = iota
	rowHeader
)

type rowMeta struct {
	kind  rowKind
	ext   string
	group string
}

type scanFinishedMsg struct {
	files map[string]string
	err   error
}
type blinkTickMsg struct{}
type delayDoneMsg struct{}

type focus int

const (
	focusLeft focus = iota
	focusRight
)

type model struct {
	cwd       string
	entries   []os.DirEntry
	cursor    int
	selected  map[string]bool
	focus     focus
	table     table.Model
	spinner   spinner.Model
	status    string
	help      string
	scanning  bool
	done      bool
	err       error
	outDir    string
	showAnim  bool
	blinkAlt  bool
	blinkDone bool

	lastExt    string
	leftOffset int
	allExts    []string
	rowsMeta   []rowMeta
	realTotal  int
}

func newModel() model {
	wd, _ := os.Getwd()
	outDir := filepath.Join(wd, "result")
	_ = os.MkdirAll(outDir, 0755)

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))

	m := model{
		cwd:      startDir,
		selected: map[string]bool{},
		outDir:   outDir,
		status:   "",
		help:     "1/2/3=grp  Tab=pane  Space=toggle  Home/End=top/bot  Enter=dir  s=scan  q=quit",
		spinner:  s,
	}
	m.refresh()
	return m
}

func (m *model) refresh() {
	m.refreshKeepExt(m.lastExt)
}

func (m *model) refreshKeepExt(wantExt string) {
	entries, err := os.ReadDir(m.cwd)
	if err != nil {
		m.status = "read error: " + err.Error()
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return entries[i].Name() < entries[j].Name()
	})
	m.entries = append([]os.DirEntry{upEntry{}}, entries...)
	if m.cursor >= len(m.entries) {
		m.cursor = 0
	}
	m.leftOffset = 0
	m.syncLeftWindow()
	m.rebuildTable(wantExt)
}

func (m *model) syncLeftWindow() {
	if len(m.entries) == 0 {
		m.leftOffset = 0
		return
	}
	if m.cursor < m.leftOffset {
		m.leftOffset = m.cursor
	}
	if m.cursor >= m.leftOffset+leftVisible {
		m.leftOffset = m.cursor - leftVisible + 1
	}
	maxOffset := len(m.entries) - leftVisible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.leftOffset < 0 {
		m.leftOffset = 0
	}
	if m.leftOffset > maxOffset {
		m.leftOffset = maxOffset
	}
}

// jumpLeftTop moves the left cursor to the first entry (..) and scrolls
// the window to the top.
func (m *model) jumpLeftTop() {
	m.cursor = 0
	m.leftOffset = 0
	m.syncLeftWindow()
}

// jumpLeftBottom moves the left cursor to the last entry and scrolls the
// window to the bottom.
func (m *model) jumpLeftBottom() {
	if len(m.entries) == 0 {
		return
	}
	m.cursor = len(m.entries) - 1
	m.syncLeftWindow()
}

func (m *model) collectExts() []string {
	extSet := map[string]bool{}
	_ = filepath.WalkDir(m.cwd, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			e := strings.ToLower(filepath.Ext(p))
			if e != "" && e != ".ds_store" {
				extSet[e] = true
			}
		}
		return nil
	})
	exts := make([]string, 0, len(extSet))
	for e := range extSet {
		exts = append(exts, e)
	}
	sort.Strings(exts)
	return exts
}

func groupExts(groupName string, all []string) []string {
	switch groupName {
	case "prog":
		set := map[string]bool{}
		for _, e := range groupProgramming {
			set[e] = true
		}
		out := []string{}
		for _, e := range all {
			if set[e] {
				out = append(out, e)
			}
		}
		return out
	case "data":
		set := map[string]bool{}
		for _, e := range groupData {
			set[e] = true
		}
		out := []string{}
		for _, e := range all {
			if set[e] {
				out = append(out, e)
			}
		}
		return out
	case "other":
		known := map[string]bool{}
		for _, e := range groupProgramming {
			known[e] = true
		}
		for _, e := range groupData {
			known[e] = true
		}
		out := []string{}
		for _, e := range all {
			if !known[e] {
				out = append(out, e)
			}
		}
		return out
	}
	return nil
}

func groupStatus(groupName string, all []string, selected map[string]bool) (int, int) {
	list := groupExts(groupName, all)
	checked := 0
	for _, e := range list {
		if selected[e] {
			checked++
		}
	}
	return len(list), checked
}

func (m *model) rebuildTable(wantExt string) {
	exts := m.collectExts()
	m.allExts = exts

	rows := make([]table.Row, 0, len(exts)+3)
	metas := make([]rowMeta, 0, len(exts)+3)

	type groupDef struct {
		key   string
		label string
	}
	groups := []groupDef{
		{"prog", "─── Programming ───"},
		{"data", "─── Data ───"},
		{"other", "─── Other ───"},
	}

	cursor := 0
	cursorSet := false
	realTotal := 0

	for _, g := range groups {
		list := groupExts(g.key, exts)
		if len(list) == 0 {
			continue
		}
		rows = append(rows, table.Row{"", g.label})
		metas = append(metas, rowMeta{kind: rowHeader, group: g.key})
		for _, e := range list {
			mark := "[ ]"
			if m.selected[e] {
				mark = "[x]"
			}
			rows = append(rows, table.Row{mark, e})
			metas = append(metas, rowMeta{kind: rowExt, ext: e, group: g.key})
			if !cursorSet && wantExt != "" && e == wantExt {
				cursor = len(rows) - 1
				cursorSet = true
			}
			realTotal++
		}
	}

	if !cursorSet {
		for i, meta := range metas {
			if meta.kind == rowExt {
				cursor = i
				break
			}
		}
	}

	cols := []table.Column{
		{Title: "Inc", Width: 4},
		{Title: "Ext", Width: 20},
	}
	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithFocused(m.focus == focusRight),
		table.WithHeight(tableHeight),
	)
	t.SetCursor(cursor)

	m.table = t
	m.rowsMeta = metas
	m.realTotal = realTotal
	if cursor >= 0 && cursor < len(metas) && metas[cursor].kind == rowExt {
		m.lastExt = metas[cursor].ext
	} else {
		m.lastExt = ""
	}
}

func (m *model) toggleRow() {
	cur := m.table.Cursor()
	if cur < 0 || cur >= len(m.rowsMeta) {
		return
	}
	meta := m.rowsMeta[cur]
	if meta.kind == rowHeader {
		m.toggleGroup(meta.group)
		return
	}
	ext := meta.ext
	m.selected[ext] = !m.selected[ext]
	mark := "[ ]"
	if m.selected[ext] {
		mark = "[x]"
	}
	rows := m.table.Rows()
	newRows := make([]table.Row, len(rows))
	copy(newRows, rows)
	newRows[cur] = table.Row{mark, ext}
	m.table.SetRows(newRows)
	m.lastExt = ext
}

func (m *model) toggleGroup(groupName string) {
	list := groupExts(groupName, m.allExts)
	if len(list) == 0 {
		m.status = "No extensions in group " + groupName
		return
	}
	total, checked := groupStatus(groupName, m.allExts, m.selected)
	target := checked < total

	for _, e := range list {
		m.selected[e] = target
	}

	rows := m.table.Rows()
	changed := false
	newRows := make([]table.Row, len(rows))
	copy(newRows, rows)
	for i, row := range newRows {
		if len(row) < 2 {
			continue
		}
		meta := m.rowsMeta[i]
		if meta.kind != rowExt {
			continue
		}
		want := "[ ]"
		if m.selected[meta.ext] {
			want = "[x]"
		}
		if row[0] != want {
			newRows[i] = table.Row{want, meta.ext}
			changed = true
		}
	}
	if changed {
		m.table.SetRows(newRows)
	}

	verb := "checked"
	if !target {
		verb = "unchecked"
	}
	m.status = fmt.Sprintf("%s %d %s extensions", verb, len(list), groupName)
}

// moveTableCursor moves the cursor by ±1 while skipping header rows.
// When moving up and landing on the first extension of a group, it does
// a two-step nudge so the viewport scrolls to show the header above.
func (m *model) moveTableCursor(delta int) {
	cur := m.table.Cursor()
	total := len(m.table.Rows())
	if total == 0 {
		return
	}
	next := cur + delta
	for next >= 0 && next < total {
		if m.rowsMeta[next].kind == rowExt {
			if delta < 0 && next-1 >= 0 && m.rowsMeta[next-1].kind == rowHeader {
				m.table.MoveUp(cur - (next - 1))
				m.table.MoveDown(1)
				m.lastExt = m.rowsMeta[next].ext
				return
			}
			if delta > 0 {
				m.table.MoveDown(next - cur)
			} else {
				m.table.MoveUp(cur - next)
			}
			m.lastExt = m.rowsMeta[next].ext
			return
		}
		next += delta
	}
}

// jumpTableTop moves the cursor to the first extension row (skipping the
// group header) and nudges the viewport so the "Programming" header is
// visible at the top.
func (m *model) jumpTableTop() {
	first := -1
	for i, meta := range m.rowsMeta {
		if meta.kind == rowExt {
			first = i
			break
		}
	}
	if first < 0 {
		return
	}
	cur := m.table.Cursor()
	if first-1 >= 0 && m.rowsMeta[first-1].kind == rowHeader {
		// Land on the header first so the viewport scrolls to show it,
		// then step back to the first extension.
		m.table.MoveUp(cur - (first - 1))
		m.table.MoveDown(1)
	} else {
		if first < cur {
			m.table.MoveUp(cur - first)
		} else if first > cur {
			m.table.MoveDown(first - cur)
		}
	}
	m.lastExt = m.rowsMeta[first].ext
}

// jumpTableBottom moves the cursor to the last extension row and scrolls
// the viewport to show it.
func (m *model) jumpTableBottom() {
	last := -1
	for i := len(m.rowsMeta) - 1; i >= 0; i-- {
		if m.rowsMeta[i].kind == rowExt {
			last = i
			break
		}
	}
	if last < 0 {
		return
	}
	cur := m.table.Cursor()
	if last > cur {
		m.table.MoveDown(last - cur)
	} else if last < cur {
		m.table.MoveUp(cur - last)
	}
	m.lastExt = m.rowsMeta[last].ext
}

type upEntry struct{}

func (upEntry) Name() string               { return ".." }
func (upEntry) IsDir() bool                { return true }
func (upEntry) Type() os.FileMode          { return os.ModeDir }
func (upEntry) Info() (os.FileInfo, error) { return nil, nil }

func (m model) Init() tea.Cmd { return m.spinner.Tick }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.KeyMsg:
		k := msg.String()
		if k == "q" || k == "ctrl+c" {
			return m, tea.Quit
		}
		if k == "tab" {
			if m.focus == focusLeft {
				m.focus = focusRight
				m.table.Focus()
			} else {
				m.focus = focusLeft
				m.table.Blur()
			}
			return m, nil
		}
		if m.scanning {
			return m, nil
		}

		switch k {
		case "1":
			m.toggleGroup("prog")
			return m, nil
		case "2":
			m.toggleGroup("data")
			return m, nil
		case "3":
			m.toggleGroup("other")
			return m, nil
		}

		if m.focus == focusLeft {
			switch k {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
					m.syncLeftWindow()
				}
			case "down", "j":
				if m.cursor < len(m.entries)-1 {
					m.cursor++
					m.syncLeftWindow()
				}
			case "home":
				m.jumpLeftTop()
			case "end":
				m.jumpLeftBottom()
			case "enter":
				e := m.entries[m.cursor]
				if e.IsDir() {
					prevExt := m.lastExt
					if e.Name() == ".." {
						m.cwd = filepath.Dir(m.cwd)
					} else {
						m.cwd = filepath.Join(m.cwd, e.Name())
					}
					m.cursor = 0
					m.refreshKeepExt(prevExt)
				}
			case "s":
				if len(m.selected) == 0 {
					m.status = "No extensions selected"
					return m, nil
				}
				m.scanning = true
				m.done = false
				m.showAnim = false
				m.status = "Scanning..."
				return m, scanCmd(m.cwd, m.selected, m.outDir)
			}
		} else {
			switch k {
			case "up", "k":
				m.moveTableCursor(-1)
			case "down", "j":
				m.moveTableCursor(1)
			case "home":
				m.jumpTableTop()
			case "end":
				m.jumpTableBottom()
			case " ":
				m.toggleRow()
			case "s":
				if len(m.selected) == 0 {
					m.status = "No extensions selected"
					return m, nil
				}
				m.scanning = true
				m.done = false
				m.showAnim = false
				m.status = "Scanning..."
				return m, scanCmd(m.cwd, m.selected, m.outDir)
			}
		}

	case scanFinishedMsg:
		m.done = true
		m.err = msg.err
		m.showAnim = false
		if msg.err != nil {
			m.status = "Scan failed"
		} else {
			m.status = fmt.Sprintf("Wrote %d files to result", len(msg.files))
		}
		return m, tea.Tick(3*time.Second, func(time.Time) tea.Msg {
			return delayDoneMsg{}
		})

	case delayDoneMsg:
		m.scanning = false
		m.showAnim = true
		m.blinkAlt = false
		m.blinkDone = false
		return m, tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg {
			return blinkTickMsg{}
		})

	case blinkTickMsg:
		if !m.showAnim {
			return m, nil
		}
		m.blinkAlt = !m.blinkAlt
		if m.blinkDone {
			return m, nil
		}
		return m, tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg {
			return blinkTickMsg{}
		})
	}
	return m, nil
}

func (m model) progressBar(height int) string {
	total := m.realTotal
	if total == 0 {
		lines := make([]string, height)
		for i := range lines {
			lines[i] = "│"
		}
		return strings.Join(lines, "\n")
	}
	cur := m.table.Cursor()
	seen := 0
	for i := 0; i < cur && i < len(m.rowsMeta); i++ {
		if m.rowsMeta[i].kind == rowExt {
			seen++
		}
	}
	if height < 1 {
		height = 1
	}
	pos := 0
	if total > 1 {
		pos = seen * (height - 1) / (total - 1)
	}
	lines := make([]string, height)
	for i := 0; i < height; i++ {
		if i == pos {
			lines[i] = "█"
		} else {
			lines[i] = "│"
		}
	}
	return strings.Join(lines, "\n")
}

func (m model) renderQuickPicks() string {
	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	headStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("248"))

	var b strings.Builder
	b.WriteString(headStyle.Render("QUICK PICKS"))
	b.WriteString("\n")
	b.WriteString(keyStyle.Render("[1]"))
	b.WriteString(" ")
	b.WriteString(nameStyle.Render("Programming"))
	b.WriteString("\n")
	b.WriteString(keyStyle.Render("[2]"))
	b.WriteString(" ")
	b.WriteString(nameStyle.Render("Data"))
	b.WriteString("\n")
	b.WriteString(keyStyle.Render("[3]"))
	b.WriteString(" ")
	b.WriteString(nameStyle.Render("Other"))
	b.WriteString("\n")
	return b.String()
}

func (m model) View() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).Render("Project Scanner")
	leftStyle := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Width(50).Height(16)
	rightStyle := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Width(34).Height(16)

	var left strings.Builder
	left.WriteString("CWD: " + m.cwd + "\n\n")

	start := m.leftOffset
	end := start + leftVisible
	if end > len(m.entries) {
		end = len(m.entries)
	}
	for i := start; i < end; i++ {
		e := m.entries[i]
		marker := "  "
		if i == m.cursor {
			marker = "> "
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		left.WriteString(marker + name + "\n")
	}
	if end < len(m.entries) {
		left.WriteString("...\n")
	}

	bar := m.progressBar(tableHeight)
	tableWithBar := lipgloss.JoinHorizontal(
		lipgloss.Top,
		m.table.View(),
		"  ",
		bar,
	)

	total := m.realTotal
	cur := m.table.Cursor()
	seen := 0
	for i := 0; i < cur && i < len(m.rowsMeta); i++ {
		if m.rowsMeta[i].kind == rowExt {
			seen++
		}
	}
	pos := "0/0"
	if total > 0 {
		pos = fmt.Sprintf("%d/%d", seen+1, total)
	}

	quickPicks := m.renderQuickPicks()
	divider := strings.Repeat("─", 32)

	right := "Extensions  " + pos + "\n" +
		divider + "\n" +
		quickPicks +
		divider + "\n" +
		tableWithBar

	l := leftStyle.Render(left.String())
	r := rightStyle.Render(right)
	if m.focus == focusLeft {
		l = lipgloss.NewStyle().Border(lipgloss.ThickBorder()).Width(50).Height(16).Render(left.String())
	} else {
		r = lipgloss.NewStyle().Border(lipgloss.ThickBorder()).Width(34).Height(16).Render(right)
	}

	var footer string
	switch {
	case m.scanning:
		footer = m.spinner.View() + " Scanning…"
	case m.showAnim && m.err != nil:
		icon := ":("
		if m.blinkAlt {
			icon = ":X"
		}
		footer = "Scan failed " + icon + " — " + m.err.Error()
	case m.showAnim:
		icon := ":d"
		if m.blinkAlt {
			icon = ":D"
		}
		footer = "Scanning complete " + icon + " — " + m.status
	default:
		footer = m.status
	}

	return title + "\n\n" +
		lipgloss.JoinHorizontal(lipgloss.Top, l, r) + "\n\n" +
		m.help + "\n" +
		footer + "\n"
}

func scanCmd(root string, selected map[string]bool, outDir string) tea.Cmd {
	return func() tea.Msg {
		files := map[string]string{}
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && (d.Name() == ".git" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if selected[ext] {
				if isLikelyBinary(p) {
					return nil
				}
				data, readErr := os.ReadFile(p)
				if readErr == nil {
					files[p] = string(data)
				}
			}
			return nil
		})
		if err != nil {
			return scanFinishedMsg{err: err}
		}
		if err := writeOutputs(root, files, outDir); err != nil {
			return scanFinishedMsg{err: err}
		}
		return scanFinishedMsg{files: files}
	}
}

func writeOutputs(root string, files map[string]string, outDir string) error {
	var buf strings.Builder
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(&buf, "=== %s ===\n%s\n\n", rel, files[p])
	}
	if err := os.WriteFile(filepath.Join(outDir, "consolidated.txt"), []byte(buf.String()), 0644); err != nil {
		return err
	}

	var tree strings.Builder
	tree.WriteString(filepath.Base(root) + "\n")
	seen := map[string]bool{}
	for _, p := range paths {
		rel, _ := filepath.Rel(root, p)
		parts := strings.Split(rel, string(filepath.Separator))
		acc := ""
		for i, part := range parts {
			if i == len(parts)-1 {
				break
			}
			acc = filepath.Join(acc, part)
			if !seen[acc] {
				seen[acc] = true
				tree.WriteString(strings.Repeat("│   ", i) + "├── " + part + "/\n")
			}
		}
		tree.WriteString(strings.Repeat("│   ", len(parts)-1) + "└── " + parts[len(parts)-1] + "\n")
	}
	return os.WriteFile(filepath.Join(outDir, "tree.txt"), []byte(tree.String()), 0644)
}

func isLikelyBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	for i := 0; i < n; i++ {
		if buf[i] == 0 {
			return true
		}
	}
	return false
}

func main() {
	m := newModel()
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "TUI error:", err)
		os.Exit(1)
	}
}
