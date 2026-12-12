package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/umputun/revdiff/app/diff"
)

func mdLines(changeType diff.ChangeType, text string) []diff.DiffLine {
	var lines []diff.DiffLine
	for _, l := range strings.Split(text, "\n") {
		lines = append(lines, diff.DiffLine{Content: l, ChangeType: changeType})
	}
	return lines
}

func TestFindMarkdownTables(t *testing.T) {
	t.Run("table after prose", func(t *testing.T) {
		lines := mdLines(diff.ChangeContext, "intro\n| a | b |\n|---|:-:|\n| 1 | 22 |\nafter")
		got := findMarkdownTables(lines, "    ")
		require.Len(t, got.blocks, 1)
		assert.Equal(t, []int{-1, 0, 0, 0, -1}, got.byLine)
		tbl := got.blocks[0]
		assert.Equal(t, 1, tbl.start)
		assert.Equal(t, 4, tbl.end)
		assert.Equal(t, 2, tbl.delim)
		assert.Equal(t, []int{1, 2}, tbl.natural)
	})

	t.Run("pipe rows without delimiter are not a table", func(t *testing.T) {
		got := findMarkdownTables(mdLines(diff.ChangeContext, "| a | b |\n| c | d |"), "    ")
		assert.Empty(t, got.blocks)
	})

	t.Run("table inside a fence is ignored", func(t *testing.T) {
		got := findMarkdownTables(mdLines(diff.ChangeContext, "```\n| a | b |\n|---|---|\n```"), "    ")
		assert.Empty(t, got.blocks)
	})

	t.Run("changed header keeps its removed version in the table", func(t *testing.T) {
		lines := []diff.DiffLine{
			{Content: "| a | b |", ChangeType: diff.ChangeRemove},
			{Content: "| a | bb |", ChangeType: diff.ChangeAdd},
			{Content: "|---|---|", ChangeType: diff.ChangeContext},
			{Content: "| 1 | 2 |", ChangeType: diff.ChangeContext},
		}
		got := findMarkdownTables(lines, "    ")
		require.Len(t, got.blocks, 1)
		assert.Equal(t, 0, got.blocks[0].start)
		assert.Equal(t, []int{0, 0, 0, 0}, got.byLine)
	})

	t.Run("divider ends a table", func(t *testing.T) {
		lines := mdLines(diff.ChangeContext, "| a |\n|---|\n| 1 |")
		lines = append(lines, diff.DiffLine{ChangeType: diff.ChangeDivider, Content: "..."},
			diff.DiffLine{Content: "| 2 |", ChangeType: diff.ChangeContext})
		got := findMarkdownTables(lines, "    ")
		require.Len(t, got.blocks, 1)
		assert.Equal(t, 3, got.blocks[0].end)
		assert.Equal(t, -1, got.byLine[4])
	})
}

func TestSplitCells(t *testing.T) {
	tests := []struct {
		name, raw string
		want      []cellSpan
	}{
		{name: "simple", raw: "| ab | c |", want: []cellSpan{{2, 4}, {7, 8}}},
		{name: "no closing pipe", raw: "| ab | c", want: []cellSpan{{2, 4}, {7, 8}}},
		{name: "empty cell", raw: "| a |   |", want: []cellSpan{{2, 3}, {8, 8}}},
		{name: "escaped pipe stays in cell", raw: `| a\|b | c |`, want: []cellSpan{{2, 6}, {9, 10}}},
		{name: "pipe in code span stays in cell", raw: "| `a|b` | c |", want: []cellSpan{{2, 7}, {10, 11}}},
		{name: "wide characters count as two columns", raw: "| 日本 | c |", want: []cellSpan{{2, 6}, {9, 10}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, splitCells(tc.raw))
		})
	}
}

func TestMDTable_Layout(t *testing.T) {
	t.Run("fits at natural widths", func(t *testing.T) {
		tbl := mdTable{natural: []int{5, 10}, minWord: []int{5, 4}}
		w, ok := tbl.layout(40)
		require.True(t, ok)
		assert.Equal(t, []int{5, 10}, w)
	})

	t.Run("shrinks wide columns and keeps whole words", func(t *testing.T) {
		tbl := mdTable{natural: []int{11, 40, 30}, minWord: []int{7, 13, 11}}
		w, ok := tbl.layout(50)
		require.True(t, ok)
		assert.Equal(t, 50-3*3-1, w[0]+w[1]+w[2], "uses all available width")
		assert.Equal(t, 11, w[0], "narrow column keeps its natural width")
		assert.GreaterOrEqual(t, w[1], 13)
		assert.GreaterOrEqual(t, w[2], 11)
	})

	t.Run("falls back to breaking words when they cannot fit", func(t *testing.T) {
		tbl := mdTable{natural: []int{30, 30}, minWord: []int{30, 30}}
		w, ok := tbl.layout(30)
		require.True(t, ok)
		assert.Equal(t, 30-3*2-1, w[0]+w[1])
	})

	t.Run("too narrow for the table", func(t *testing.T) {
		tbl := mdTable{natural: []int{10, 10, 10}, minWord: []int{3, 3, 3}}
		_, ok := tbl.layout(15)
		assert.False(t, ok)
	})
}

func TestModel_TableRows(t *testing.T) {
	m := testModel(nil, nil)
	m.cfg.noColors = true
	m.file.name = "plan.md"
	m.file.lines = mdLines(diff.ChangeContext,
		"| Option | Pros | Cons |\n|---|---|---|\n| Sharded map | Simple, no new dependencies, easy to reason about | Holds a lock per shard during writes |")
	m.file.tables = findMarkdownTables(m.file.lines, m.cfg.tabSpaces)

	width := 50
	var rows [][]string
	for i, dl := range m.file.lines {
		r, ok := m.tableRows(i, dl.Content, width)
		require.True(t, ok, "line %d", i)
		rows = append(rows, r)
	}

	assert.Len(t, rows[0], 1, "header fits on one row")
	assert.Len(t, rows[1], 1, "delimiter row")
	assert.True(t, strings.HasPrefix(rows[1][0], "├"))
	assert.Greater(t, len(rows[2]), 1, "long cells wrap inside their column")

	rowWidth := ansi.StringWidth(rows[0][0])
	assert.LessOrEqual(t, rowWidth, width)
	for i, r := range rows {
		for _, vr := range r {
			assert.Equal(t, rowWidth, ansi.StringWidth(vr), "line %d: every grid row has the same width", i)
		}
	}
	assert.Contains(t, rows[2][0], "Sharded map")

	t.Run("not a table line", func(t *testing.T) {
		_, ok := m.tableRows(99, "x", width)
		assert.False(t, ok)
	})
}

func TestModel_WrappedLineCountMatchesTableRows(t *testing.T) {
	m := testModel(nil, nil)
	m.cfg.noColors = true
	m.layout.width = 60
	m.file.singleFile = true
	m.modes.wrap = true
	m.file.name = "plan.md"
	m.file.lines = mdLines(diff.ChangeContext,
		"| a | b |\n|---|---|\n| short | a much longer cell that has to wrap inside its column to fit the pane |")
	m.file.tables = findMarkdownTables(m.file.lines, m.cfg.tabSpaces)

	rows, ok := m.tableRows(2, m.file.lines[2].Content, m.wrapWidth())
	require.True(t, ok)
	assert.Equal(t, len(rows), m.wrappedLineCount(2), "row count and render agree")
	assert.Greater(t, m.wrappedLineCount(2), 1)
}

func TestModel_TablesOnlyForUnchangedFiles(t *testing.T) {
	table := "| a | b |\n|---|---|\n| 1 | 2 |"
	load := func(lines []diff.DiffLine) Model {
		m := testModel([]string{"plan.md"}, map[string][]diff.DiffLine{"plan.md": lines})
		result, _ := m.Update(fileLoadedMsg{file: "plan.md", lines: lines})
		return result.(Model)
	}

	unchanged := load(mdLines(diff.ChangeContext, table))
	assert.Len(t, unchanged.file.tables.blocks, 1, "a file with nothing to diff gets the grid")

	changed := mdLines(diff.ChangeContext, table)
	changed[2] = diff.DiffLine{Content: "| 1 | 3 |", ChangeType: diff.ChangeAdd}
	assert.Empty(t, load(changed).file.tables.blocks, "a file with changes keeps raw table rows")
}
