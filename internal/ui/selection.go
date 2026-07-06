package ui

import (
	"sort"

	"fyne.io/fyne/v2"
)

// selectionModel tracks which rows of a list are selected, applying the plain /
// Ctrl / Shift click semantics familiar from file managers:
//
//   - plain click selects only the clicked row and becomes the range anchor;
//   - Ctrl+click toggles the clicked row and moves the anchor to it;
//   - Shift+click selects the contiguous range from the anchor to the clicked
//     row, replacing the previous selection.
type selectionModel struct {
	selected map[int]bool
	anchor   int
}

func newSelectionModel() *selectionModel {
	return &selectionModel{selected: map[int]bool{}, anchor: -1}
}

func (m *selectionModel) reset() {
	m.selected = map[int]bool{}
	m.anchor = -1
}

func (m *selectionModel) isSelected(i int) bool { return m.selected[i] }

func (m *selectionModel) count() int { return len(m.selected) }

// indices returns the selected row indices in ascending order.
func (m *selectionModel) indices() []int {
	out := make([]int, 0, len(m.selected))
	for i := range m.selected {
		out = append(out, i)
	}

	sort.Ints(out)

	return out
}

func (m *selectionModel) click(i int, mod fyne.KeyModifier) {
	switch {
	case mod&fyne.KeyModifierShift != 0 && m.anchor >= 0:
		lo, hi := m.anchor, i
		if lo > hi {
			lo, hi = hi, lo
		}

		m.selected = map[int]bool{}
		for j := lo; j <= hi; j++ {
			m.selected[j] = true
		}

	case mod&fyne.KeyModifierControl != 0:
		if m.selected[i] {
			delete(m.selected, i)
		} else {
			m.selected[i] = true
		}

		m.anchor = i

	default:
		m.selected = map[int]bool{i: true}
		m.anchor = i
	}
}
