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

// Visible rows in the extension table.
const tableHeight = 12

// Visible rows in the directory pane.
const leftVisible = 14

// ---------- messages ----------
type scanFinishedMsg struct {
	files map[string]string
	err   error
}
type blinkTickMsg struct{}
type delayDoneMsg struct{}

// ---------- model ----------
type focus int

const (
	focusLeft focus = iota
	focusRight
)

type model struct {
	cwd       string
	entries   []os.DirEntry
	cursor    int
	selected  map[string]bool // extension -> checked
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

	// Extension currently under the table cursor. Preserved across
	// rebuilds so the viewport doesn't jump back to the top.
	lastExt string

	// Index of the first visible entry in the left (directory) pane.
	// Managed manually so scrolling back up keeps the cursor inside the
	// window instead of re-centering it at the bottom edge.
	leftOffset int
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
		help:     "Enter=folder  Tab=switch pane  Space=toggle ext  s=scan  q=quit",
		spinner:  s,
	}
	m.refresh()
	return m
}

// refresh reloads entries and rebuilds the extension table, keeping the
// cursor on the last focused extension (if it still exists).
func (m *model) refresh() {
	m.refreshKeepExt(m.lastExt)
}

// refreshKeepExt reloads entries and rebuilds the extension table, placing
// the cursor on wantExt if it exists in the new list.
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
	// Entering a folder (or refreshing) starts the left window at the
	// top, then syncs so the cursor is visible.
	m.leftOffset = 0
	m.syncLeftWindow()
	m.rebuildTable(wantExt)
}

// syncLeftWindow adjusts m.leftOffset so that m.cursor stays inside
// [leftOffset, leftOffset+leftVisible). The window only scrolls when the
// cursor actually crosses a boundary; moving within the window leaves the
// offset alone.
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

// rebuildTable rebuilds the extension table from the filesystem under m.cwd,
// marking extensions in m.selected as checked. The cursor is placed on the
// row whose extension matches wantExt.
//
// This is only called when the *set* of extensions changes (folder change,
// scan completion). Toggling a checkbox uses toggleRow instead so the list
// is never rebuilt and the viewport never moves.
func (m *model) rebuildTable(wantExt string) {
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

	rows := make([]table.Row, 0, len(exts))
	cursor := 0
	for i, e := range exts {
		mark := "[ ]"
		if m.selected[e] {
			mark = "[x]"
		}
		rows = append(rows, table.Row{mark, e})
		if wantExt != "" && e == wantExt {
			cursor = i
		}
	}
	cols := []table.Column{
		{Title: "Inc", Width: 4},
		{Title: "Ext", Width: 12},
	}
	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithFocused(m.focus == focusRight),
		table.WithHeight(tableHeight),
	)
	t.SetCursor(cursor)
	m.table = t
	if len(exts) > 0 {
		m.lastExt = exts[cursor]
	} else {
		m.lastExt = ""
	}
}

// toggleRow flips the checkbox mark on the row at the table's current
// cursor position, in place, without rebuilding the table. Because the
// table is not rebuilt and the cursor does not change, the viewport
// offset is untouched and the list does not move.
func (m *model) toggleRow() {
	rows := m.table.Rows()
	if len(rows) == 0 {
		return
	}
	cur := m.table.Cursor()
	if cur < 0 || cur >= len(rows) {
		return
	}
	row := rows[cur]
	if len(row) < 2 {
		return
	}
	ext := row[1]
	m.selected[ext] = !m.selected[ext]
	mark := "[ ]"
	if m.selected[ext] {
		mark = "[x]"
	}
	newRows := make([]table.Row, len(rows))
	copy(newRows, rows)
	newRows[cur] = table.Row{mark, ext}
	m.table.SetRows(newRows)
	m.lastExt = ext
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
				m.table.MoveUp(1)
				m.syncLastExt()
			case "down", "j":
				m.table.MoveDown(1)
				m.syncLastExt()
			case " ":
				// Toggle in place: no rebuild, no viewport scroll.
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

// syncLastExt updates m.lastExt to match whatever the table cursor is
// currently on, so the next rebuild keeps the same extension focused.
func (m *model) syncLastExt() {
	row := m.table.SelectedRow()
	if len(row) == 2 {
		m.lastExt = row[1]
	}
}

// progressBar renders a small vertical progress indicator for the
// extension table, showing where the cursor sits within the full list.
func (m model) progressBar(height int) string {
	total := len(m.table.Rows())
	cur := m.table.Cursor()
	if total == 0 {
		lines := make([]string, height)
		for i := range lines {
			lines[i] = "│"
		}
		return strings.Join(lines, "\n")
	}
	if height < 1 {
		height = 1
	}
	pos := 0
	if total > 1 {
		pos = cur * (height - 1) / (total - 1)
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

func (m model) View() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205")).Render("Project Scanner")
	leftStyle := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Width(50).Height(16)
	rightStyle := lipgloss.NewStyle().Border(lipgloss.NormalBorder()).Width(34).Height(16)

	var left strings.Builder
	left.WriteString("CWD: " + m.cwd + "\n\n")

	// Render the visible window of entries using m.leftOffset. The window
	// only scrolls when the cursor crosses a boundary (see syncLeftWindow),
	// so moving up/down inside the window doesn't shift the list.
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

	total := len(m.table.Rows())
	cur := m.table.Cursor()
	pos := "0/0"
	if total > 0 {
		pos = fmt.Sprintf("%d/%d", cur+1, total)
	}
	right := "Extensions  " + pos + "\n\n" + tableWithBar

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

// ---------- scan command ----------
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
