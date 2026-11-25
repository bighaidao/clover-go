package ui

import (
	"github.com/bighaidao/clover-go/internal/app"
	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/egoist/mygo/ui"
)

type metaHeaderSpec struct {
	key        string
	label      string
	field      domain.SortField
	width      float32
	alignRight bool
}

func visibleMetaHeaders(coord *app.Coordinator) []metaHeaderSpec {
	cols := make([]metaHeaderSpec, 0, 4)
	if !coord.HideColCreateTime {
		cols = append(cols, metaHeaderSpec{
			key:   "create_time",
			label: "创建时间",
			field: domain.SortByCreateTime,
			width: coord.ColWidthCreateTime,
		})
	}
	if !coord.HideColModTime {
		cols = append(cols, metaHeaderSpec{
			key:   "mod_time",
			label: "修改时间",
			field: domain.SortByModTime,
			width: coord.ColWidthModTime,
		})
	}
	if !coord.HideColSize {
		cols = append(cols, metaHeaderSpec{
			key:        "size",
			label:      "大小",
			field:      domain.SortBySize,
			width:      coord.ColWidthSize,
			alignRight: true,
		})
	}
	if !coord.HideColKind {
		cols = append(cols, metaHeaderSpec{
			key:   "kind",
			label: "类型",
			field: domain.SortByKind,
			width: coord.ColWidthKind,
		})
	}
	return cols
}

func renderTableHeaders(c *ui.Context, coord *app.Coordinator, pane *app.PaneState) {
	metaCols := visibleMetaHeaders(coord)

	nameBtn := renderHeaderColumn(c, "名称", domain.SortByName, pane, coord, 0, false)
	actualNameW := nameBtn.LayoutBounds().W
	if len(metaCols) > 0 {
		renderColDivider(c, "name", coord, actualNameW, func() { coord.ResetColWidth("name") })
	}

	for idx, col := range metaCols {
		renderHeaderColumn(c, col.label, col.field, pane, coord, col.width, col.alignRight)
		if idx < len(metaCols)-1 {
			key := col.key
			renderColDivider(c, key, coord, 0, func() { coord.ResetColWidth(key) })
		}
	}
}

func renderColDivider(c *ui.Context, col string, coord *app.Coordinator, actualNameW float32, onReset func()) {
	t := c.Theme()
	div := ui.Box(c).Width(8).Shrink(0).FillHeight().Cursor(ui.CursorResizeEW).AlignItems(ui.Center).Justify(ui.Center).ZIndex(2)
	lineColor := Pal(t).Line
	if div.Hovered() {
		lineColor = t.Accent
	}
	div.Children(func() {
		ui.Box(c).Width(1).Height(14).Background(lineColor)
	})
	if dx, _, ok := div.Dragged(); ok && dx != 0 {
		// Seed the Name column from its actual rendered width before applying the
		// first drag delta so wide elastic headers never snap-jump to a stale 220px.
		if col == "name" && actualNameW > 0 {
			if !coord.NameColManual || (dx > 0 && actualNameW > coord.ColWidthName+0.5) {
				coord.ColWidthName = actualNameW
			}
		}
		coord.DragColWidth(col, dx)
	}
	if _, _, ok := div.DragEnded(); ok {
		coord.EndColDrag()
	}
	if div.PressCanceled() {
		coord.CancelColDrag(col)
	}
	if div.DoubleClicked() && onReset != nil {
		onReset()
	}
}

func renderHeaderColumn(c *ui.Context, label string, field domain.SortField, pane *app.PaneState, coord *app.Coordinator, fixedW float32, alignRight bool) ui.Element {
	t := c.Theme()
	isActive := pane.Sort.Field == field
	arrow := ""
	if isActive {
		if pane.Sort.Direction == domain.SortAsc {
			arrow = " ▲"
		} else {
			arrow = " ▼"
		}
	}

	justify := ui.Start
	if alignRight {
		justify = ui.End
	}
	padX := float32(0)
	if fixedW > 0 {
		padX = 4
	}

	btn := ui.ButtonBase(c).Padding(2, padX).Radius(4).Justify(justify).AlignItems(ui.Center).Clip()
	if fixedW > 0 {
		btn.Width(fixedW).Shrink(0)
	} else {
		// The Name column stays elastic (Grow(1)) so wide viewports never leave a
		// right-side void, while MinWidth preserves manual enlargements and drives
		// horizontal scrolling on narrow viewports.
		btn.Grow(1).Shrink(0).MinWidth(nameMinWidth(coord))
	}

	btn.Children(func() {
		col := t.TextMuted
		if isActive {
			col = t.Text
		}
		txt := ui.Text(c, label+arrow).FontSize(11).FontWeight(600).TextColor(col).SingleLine()
		if alignRight {
			txt.TextAlign(ui.End)
		}
	})

	if btn.Clicked() {
		toggleColumnSort(pane, field, coord)
	}
	return btn
}

func toggleColumnSort(pane *app.PaneState, field domain.SortField, coord *app.Coordinator) {
	pane.TableState.HoldPlace()
	if pane.Sort.Field == field {
		if pane.Sort.Direction == domain.SortAsc {
			pane.Sort.Direction = domain.SortDesc
		} else {
			pane.Sort.Direction = domain.SortAsc
		}
	} else {
		pane.Sort.Field = field
		pane.Sort.Direction = domain.SortAsc
	}
	domain.SortFiles(pane.Entries, pane.Sort)
	coord.ApplyPaneFilter(pane)
	coord.Invalidate()
}
