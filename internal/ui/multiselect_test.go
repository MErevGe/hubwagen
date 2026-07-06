package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

func TestMultiSelectListMouseSelection(t *testing.T) {
	test.NewApp()

	var changes int
	list := newMultiSelectList(func() { changes++ })
	list.setItems([]string{"a", "b", "c", "d"})

	// Render the rows so their widgets are fully initialised.
	for _, row := range list.rows {
		_ = test.WidgetRenderer(row)
	}

	if len(list.rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(list.rows))
	}

	// A plain click on the second row selects only it.
	list.rows[1].MouseDown(&desktop.MouseEvent{})
	if got := list.selectedIndices(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("plain click: got %v", got)
	}

	// Ctrl+click on the last row extends the selection.
	list.rows[3].MouseDown(&desktop.MouseEvent{Modifier: fyne.KeyModifierControl})
	if list.selectionCount() != 2 {
		t.Fatalf("ctrl click should select 2 rows, got %d", list.selectionCount())
	}

	if changes < 2 {
		t.Fatalf("onChanged should fire per click, fired %d", changes)
	}

	// Reloading items clears the selection.
	list.setItems([]string{"x"})
	if list.selectionCount() != 0 {
		t.Fatalf("setItems should clear selection, got %d", list.selectionCount())
	}
}
