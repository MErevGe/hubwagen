package ui

import (
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
)

func TestSelectionModelClicks(t *testing.T) {
	m := newSelectionModel()

	// Plain click selects only that row.
	m.click(2, 0)
	if got := m.indices(); !reflect.DeepEqual(got, []int{2}) {
		t.Fatalf("plain click: got %v", got)
	}

	// Ctrl+click adds another row.
	m.click(4, fyne.KeyModifierControl)
	if got := m.indices(); !reflect.DeepEqual(got, []int{2, 4}) {
		t.Fatalf("ctrl click add: got %v", got)
	}

	// Ctrl+click on a selected row toggles it off and moves the anchor there.
	m.click(2, fyne.KeyModifierControl)
	if got := m.indices(); !reflect.DeepEqual(got, []int{4}) {
		t.Fatalf("ctrl click toggle off: got %v", got)
	}

	// Shift+click selects the contiguous range from the anchor (now 2) to 1.
	m.click(1, fyne.KeyModifierShift)
	if got := m.indices(); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("shift range: got %v", got)
	}

	// A following plain click collapses back to a single row.
	m.click(7, 0)
	if got := m.indices(); !reflect.DeepEqual(got, []int{7}) {
		t.Fatalf("plain click after range: got %v", got)
	}

	// Shift+click from a plain-click anchor selects the full inclusive range.
	m.click(3, 0)
	m.click(6, fyne.KeyModifierShift)
	if got := m.indices(); !reflect.DeepEqual(got, []int{3, 4, 5, 6}) {
		t.Fatalf("shift range from plain anchor: got %v", got)
	}
}

func TestSelectionModelShiftWithoutAnchor(t *testing.T) {
	m := newSelectionModel()

	// Shift+click with no prior anchor behaves like a plain click.
	m.click(3, fyne.KeyModifierShift)
	if got := m.indices(); !reflect.DeepEqual(got, []int{3}) {
		t.Fatalf("shift without anchor: got %v", got)
	}
}

func TestSelectionModelReset(t *testing.T) {
	m := newSelectionModel()
	m.click(1, 0)
	m.click(2, fyne.KeyModifierControl)

	m.reset()

	if m.count() != 0 || len(m.indices()) != 0 {
		t.Fatalf("reset did not clear selection: %v", m.indices())
	}
}
