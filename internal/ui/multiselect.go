package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// multiSelectList is a scrollable list of text rows that supports multiple
// selection with plain / Ctrl / Shift clicks. It is deliberately simple: plugin
// counts are small, so every row is a real widget rather than a virtualized
// cell.
type multiSelectList struct {
	model     *selectionModel
	onChanged func()

	items  []string
	rows   []*selectRow
	box    *fyne.Container
	scroll *container.Scroll
}

func newMultiSelectList(onChanged func()) *multiSelectList {
	list := &multiSelectList{model: newSelectionModel(), onChanged: onChanged}
	list.box = container.NewVBox()
	list.scroll = container.NewVScroll(list.box)

	return list
}

// object returns the scrollable canvas object to place in a layout.
func (l *multiSelectList) object() fyne.CanvasObject { return l.scroll }

// setItems replaces the rows and clears the selection.
func (l *multiSelectList) setItems(items []string) {
	l.items = items
	l.model.reset()

	l.box.RemoveAll()
	l.rows = make([]*selectRow, 0, len(items))

	for i, text := range items {
		row := newSelectRow(text, i, l.onTap)
		l.rows = append(l.rows, row)
		l.box.Add(row)
	}

	l.box.Refresh()
}

func (l *multiSelectList) onTap(index int, mod fyne.KeyModifier) {
	l.model.click(index, mod)
	l.applySelection()

	if l.onChanged != nil {
		l.onChanged()
	}
}

func (l *multiSelectList) applySelection() {
	for i, row := range l.rows {
		row.setSelected(l.model.isSelected(i))
	}
}

func (l *multiSelectList) selectedIndices() []int { return l.model.indices() }

func (l *multiSelectList) selectionCount() int { return l.model.count() }

// selectRow is one clickable row: a coloured background behind a label. It
// reports the pressed keyboard modifiers so the list can implement range and
// toggle selection.
type selectRow struct {
	widget.BaseWidget

	label *widget.Label
	bg    *canvas.Rectangle
	index int
	onTap func(int, fyne.KeyModifier)
}

func newSelectRow(text string, index int, onTap func(int, fyne.KeyModifier)) *selectRow {
	row := &selectRow{
		label: widget.NewLabel(text),
		bg:    canvas.NewRectangle(color.Transparent),
		index: index,
		onTap: onTap,
	}
	row.ExtendBaseWidget(row)

	return row
}

func (r *selectRow) setSelected(selected bool) {
	if selected {
		r.bg.FillColor = theme.Color(theme.ColorNameSelection)
	} else {
		r.bg.FillColor = color.Transparent
	}

	r.bg.Refresh()
}

func (r *selectRow) MouseDown(e *desktop.MouseEvent) {
	if r.onTap != nil {
		r.onTap(r.index, e.Modifier)
	}
}

func (r *selectRow) MouseUp(*desktop.MouseEvent) {}

func (r *selectRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(r.bg, r.label))
}
