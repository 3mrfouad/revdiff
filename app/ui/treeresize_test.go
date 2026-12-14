package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"

	"github.com/umputun/revdiff/app/keymap"
)

func resizableModel(t *testing.T) Model {
	t.Helper()
	m := testModel([]string{"a.go", "b.go"}, nil)
	m.layout.width = 100
	m.layout.height = 30
	m.layout.treeWidth = m.treePaneWidth()
	return m
}

func TestModel_TreePaneWidth(t *testing.T) {
	m := resizableModel(t)

	t.Run("uses --tree-width until resized", func(t *testing.T) {
		m.cfg.treeWidthRatio = 3
		assert.Equal(t, 30, m.treePaneWidth())
	})

	t.Run("never squeezes the diff pane below its minimum", func(t *testing.T) {
		m.cfg.treeWidthRatio = 10
		assert.Equal(t, 100-minDiffPaneWidth-4, m.treePaneWidth())
	})

	t.Run("tiny window keeps the minimum tree width", func(t *testing.T) {
		small := m
		small.layout.width = 30
		assert.Equal(t, minTreeWidth, small.treePaneWidth())
	})
}

func TestModel_ResizeTree(t *testing.T) {
	m := resizableModel(t)
	start := m.layout.treeWidth

	m.resizeTree(treeResizeStep)
	assert.Equal(t, start+treeResizeStep, m.layout.treeWidth)
	assert.Equal(t, m.layout.width-m.layout.treeWidth-4, m.layout.viewport.Width, "diff pane gives up the space")

	m.resizeTree(-100)
	assert.Equal(t, minTreeWidth, m.layout.treeWidth, "clamped at the minimum")

	m.resizeTree(1000)
	assert.Equal(t, m.layout.width-minDiffPaneWidth-4, m.layout.treeWidth, "clamped so the diff pane keeps its minimum")

	t.Run("share survives a window resize", func(t *testing.T) {
		m := resizableModel(t)
		m.setTreeWidth(40) // 40% of 100 columns
		res, _ := m.handleResize(tea.WindowSizeMsg{Width: 150, Height: 30})
		assert.Equal(t, 60, res.(Model).layout.treeWidth)
	})

	t.Run("no-op while the tree is hidden", func(t *testing.T) {
		m := resizableModel(t)
		m.layout.treeHidden = true
		m.layout.treeWidth = 0
		m.resizeTree(treeResizeStep)
		assert.Equal(t, 0, m.layout.treeWidth)
	})
}

func TestModel_ResizeTreeKeys(t *testing.T) {
	m := resizableModel(t)
	start := m.layout.treeWidth

	res, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'>'}})
	m = res.(Model)
	assert.Equal(t, start+treeResizeStep, m.layout.treeWidth)

	res, _ = m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'<'}})
	assert.Equal(t, start, res.(Model).layout.treeWidth)
	assert.Equal(t, keymap.ActionWidenTree, m.keymap.Resolve(">"))
}

func TestModel_DragDivider(t *testing.T) {
	m := resizableModel(t)
	border := m.layout.treeWidth + 1 // tree pane's right border column

	t.Run("press elsewhere is not a drag", func(t *testing.T) {
		mm := m
		assert.False(t, mm.dragDivider(tea.MouseMsg{X: 5, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
		assert.False(t, mm.layout.dragging)
	})

	t.Run("press, move and release moves the divider", func(t *testing.T) {
		mm := m
		assert.True(t, mm.dragDivider(tea.MouseMsg{X: border, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
		assert.True(t, mm.layout.dragging)
		assert.True(t, mm.dragDivider(tea.MouseMsg{X: 50, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion}))
		assert.Equal(t, 49, mm.layout.treeWidth, "tree's right border follows the pointer")
		assert.True(t, mm.dragDivider(tea.MouseMsg{X: 50, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}))
		assert.False(t, mm.layout.dragging)
	})

	t.Run("a press while dragging ends the drag and is handled normally", func(t *testing.T) {
		mm := m
		mm.layout.dragging = true
		assert.False(t, mm.dragDivider(tea.MouseMsg{X: 5, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}))
		assert.False(t, mm.layout.dragging)
	})
}
