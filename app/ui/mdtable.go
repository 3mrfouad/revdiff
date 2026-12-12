package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/umputun/revdiff/app/diff"
	"github.com/umputun/revdiff/app/ui/style"
)

// mdTableDelimRe matches a markdown table delimiter row such as |---|:--:|.
var mdTableDelimRe = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)

// mdTableMinCell is the narrowest a column may shrink to before a table falls
// back to plain wrapping.
const mdTableMinCell = 4

// mdTables indexes the pipe tables of the loaded markdown file by line.
type mdTables struct {
	blocks []mdTable
	byLine []int // block index per file line, -1 outside tables
}

// mdTable is one pipe table: file lines [start, end) with the delimiter row at
// delim, each row's cell spans, and per column the widest cell (natural) and
// the longest word (minWord).
type mdTable struct {
	start, end, delim int
	cells             [][]cellSpan // indexed by line-start, nil for the delimiter row
	natural, minWord  []int
}

// cellSpan is a cell's trimmed text as visible columns [from, to) of its line.
type cellSpan struct{ from, to int }

// findMarkdownTables finds pipe tables: a pipe row followed by a delimiter row
// and further pipe rows, outside fenced code. removed lines never toggle the
// fence state, so a changed fence line in a diff does not flip it twice.
func findMarkdownTables(lines []diff.DiffLine, tabSpaces string) mdTables {
	t := mdTables{byLine: make([]int, len(lines))}
	for i := range t.byLine {
		t.byLine[i] = -1
	}
	isRow := func(i int) bool {
		return i >= 0 && i < len(lines) && lines[i].ChangeType != diff.ChangeDivider &&
			strings.HasPrefix(strings.TrimSpace(lines[i].Content), "|")
	}
	inFence := false
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i].Content)
		if lines[i].ChangeType != diff.ChangeRemove && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			inFence = !inFence
			continue
		}
		if inFence || !isRow(i) || !isRow(i+1) || !mdTableDelimRe.MatchString(lines[i+1].Content) {
			continue
		}
		start, end := i, i+2
		for isRow(start-1) && t.byLine[start-1] < 0 { // a changed header leaves its old version above
			start--
		}
		for isRow(end) {
			end++
		}
		tbl := mdTable{start: start, end: end, delim: i + 1, cells: make([][]cellSpan, end-start)}
		for j := start; j < end; j++ {
			t.byLine[j] = len(t.blocks)
			if j == tbl.delim {
				continue
			}
			raw := strings.ReplaceAll(lines[j].Content, "\t", tabSpaces)
			spans := splitCells(raw)
			tbl.cells[j-start] = spans
			for c, s := range spans {
				if c == len(tbl.natural) {
					tbl.natural, tbl.minWord = append(tbl.natural, 1), append(tbl.minWord, 1)
				}
				tbl.natural[c] = max(tbl.natural[c], s.to-s.from)
				for _, w := range strings.Fields(ansi.Cut(raw, s.from, s.to)) {
					tbl.minWord[c] = max(tbl.minWord[c], ansi.StringWidth(w))
				}
			}
		}
		t.blocks = append(t.blocks, tbl)
		i = end - 1
	}
	return t
}

// splitCells returns the trimmed cells of a pipe row as visible column spans,
// splitting on | outside backtick code spans and skipping escaped \|.
func splitCells(raw string) []cellSpan {
	var pipes []int
	inCode := false
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\\':
			i++
		case '`':
			inCode = !inCode
		case '|':
			if !inCode {
				pipes = append(pipes, i)
			}
		}
	}
	if len(pipes) == 0 {
		return nil
	}
	if strings.TrimSpace(raw[pipes[len(pipes)-1]+1:]) != "" { // no closing pipe
		pipes = append(pipes, len(raw))
	}
	spans := make([]cellSpan, 0, len(pipes)-1)
	for k := 0; k+1 < len(pipes); k++ {
		from, to := pipes[k]+1, pipes[k+1]
		for from < to && raw[from] == ' ' {
			from++
		}
		for to > from && raw[to-1] == ' ' {
			to--
		}
		spans = append(spans, cellSpan{from: ansi.StringWidth(raw[:from]), to: ansi.StringWidth(raw[:to])})
	}
	return spans
}

// layout fits the table into width columns, drawn as "│ a │ b │". columns
// keep their natural width when the table fits; otherwise every column keeps
// at least its longest word (if all such words fit) and the wide ones share
// the rest evenly. ok is false when columns cannot get mdTableMinCell each.
func (t mdTable) layout(width int) (widths []int, ok bool) {
	n := len(t.natural)
	avail := width - 3*n - 1
	if n == 0 || avail < n*mdTableMinCell {
		return nil, false
	}
	floor := make([]int, n)
	sumNat, sumFloor := 0, 0
	for i := range n {
		floor[i] = min(max(t.minWord[i], mdTableMinCell), t.natural[i])
		sumNat += t.natural[i]
		sumFloor += floor[i]
	}
	if sumNat <= avail {
		return t.natural, true
	}
	if sumFloor > avail { // long words must break anyway
		for i := range floor {
			floor[i] = min(mdTableMinCell, t.natural[i])
		}
	}
	widths = make([]int, n)
	fill := func(capW int) int { // widths grown from their floor up to capW, returns the sum
		sum := 0
		for i := range widths {
			widths[i] = max(floor[i], min(t.natural[i], capW))
			sum += widths[i]
		}
		return sum
	}
	capW := 0
	for fill(capW+1) <= avail {
		capW++
	}
	left := avail - fill(capW)
	for i := 0; left > 0 && i < n; i++ { // spread the remainder over columns still short of natural
		if t.natural[i] > widths[i] {
			widths[i]++
			left--
		}
	}
	return widths, true
}

// tableRows renders line idx of a markdown table as grid rows: cells padded to
// shared column widths and wrapped inside their column when the table is wider
// than width. cells are cut from the styled content so syntax and word-diff
// colors survive. ok is false outside tables or when the table cannot fit.
func (m Model) tableRows(idx int, content string, width int) ([]string, bool) {
	if idx < 0 || idx >= len(m.file.tables.byLine) || m.file.tables.byLine[idx] < 0 {
		return nil, false
	}
	t := m.file.tables.blocks[m.file.tables.byLine[idx]]
	widths, ok := t.layout(width)
	if !ok {
		return nil, false
	}
	if idx == t.delim {
		parts := make([]string, len(widths))
		for i, w := range widths {
			parts[i] = strings.Repeat("─", w+2)
		}
		return []string{m.tableRule("├" + strings.Join(parts, "┼") + "┤")}, true
	}

	spans := t.cells[idx-t.start]
	cols := make([][]string, len(widths))
	height := 1
	for c, w := range widths {
		text := ""
		if c < len(spans) && spans[c].to > spans[c].from {
			text = ansi.Cut(content, spans[c].from, spans[c].to)
		}
		if idx < t.delim && !m.cfg.noColors { // header row
			text = "\033[1m" + text + "\033[22m"
		}
		cols[c] = m.wrapContent(text, w)
		height = max(height, len(cols[c]))
	}

	bar := m.tableRule("│")
	rows := make([]string, height)
	for r := range rows {
		var b strings.Builder
		b.WriteString(bar)
		for c, w := range widths {
			cell := ""
			if r < len(cols[c]) {
				cell = cols[c][r]
			}
			b.WriteString(" " + cell + strings.Repeat(" ", max(0, w-ansi.StringWidth(cell))) + " " + bar)
		}
		rows[r] = b.String()
	}
	return rows, true
}

// tableRule draws table borders in the muted gutter color, resetting only the
// foreground so the line background carries through.
func (m Model) tableRule(s string) string {
	muted := m.resolver.Color(style.ColorKeyMutedFg)
	if m.cfg.noColors || muted == "" {
		return s
	}
	return string(muted) + s + "\033[39m"
}
