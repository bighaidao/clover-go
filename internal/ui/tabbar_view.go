package ui

import (
	"path/filepath"

	"github.com/bighaidao/clover-go/internal/app"
	"github.com/egoist/mygo/ui"
)

// TabBarView renders the Safari-style floating capsule multi-tab bar (36px total height)
// with window dragging, smart duplicate-name disambiguation, and context menus.
func TabBarView(c *ui.Context, coord *app.Coordinator, onTabSelect func(int), onTabClose func(int), onNewTab func()) {
	t := c.Theme()
	pal := Pal(t)
	tm := coord.Tabs

	titleCounts := make(map[string]int, len(tm.Tabs))
	for _, tab := range tm.Tabs {
		titleCounts[tab.Title]++
	}
	canClose := len(tm.Tabs) > 1

	ui.Column(c).Height(36).Children(func() {
		ui.Row(c).Grow(1).Padding(3, 8).Background(pal.TabWell).AlignItems(ui.Center).DragWindow().Children(func() {
			// 1. Tab Items (with horizontal scroll and shrink protection)
			ui.ScrollHorizontal(c).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(2).Scrollbars(false).Children(func() {
				var prevHidden bool
				for i, tab := range tm.Tabs {
					idx := i
					tabState := tab
					isActive := idx == tm.ActiveIndex

					var pendingDiv ui.Element
					if i > 0 {
						pendingDiv = ui.Box(c).Width(1).Height(14).Shrink(0)
					}

					showDisambig := titleCounts[tabState.Title] > 1
					currHidden := renderTab(c, coord, tabState, idx, isActive, canClose, showDisambig, func() {
						if onTabSelect != nil {
							onTabSelect(idx)
						}
					}, func() {
						if onTabClose != nil {
							onTabClose(idx)
						}
					})

					if i > 0 && !prevHidden && !currHidden {
						pendingDiv.Background(pal.Line)
					}
					prevHidden = currHidden
				}
			})

			// 6px spacing before New Tab button (+)
			ui.Box(c).Width(6).Height(1).Shrink(0)

			// 2. New Tab Button (+, 26x26 circular capsule)
			btnNew := ui.ButtonBase(c).Label("新建标签 (⌘T)").Size(26, 26).Radius(13).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
			if btnNew.Hovered() {
				btnNew.Background(pal.Hover)
			}
			btnNew.Children(func() {
				RenderSymbol(c, "plus", IcPlus, 12, t.TextMuted)
			})
			if btnNew.Clicked() && onNewTab != nil {
				onNewTab()
			}

			// 3. Fill remaining space as window drag area
			ui.Box(c).Grow(1).Height(28).DragWindow()
		})

		// Crisp 1px bottom divider separating tab well from toolbar
		ui.Box(c).Height(1).Background(pal.Line)
	})
}

func renderTab(c *ui.Context, coord *app.Coordinator, tab *app.TabState, idx int, isActive, canClose, showDisambig bool, onSelect, onClose func()) bool {
	t := c.Theme()
	pal := Pal(t)

	btn := ui.ButtonBase(c).Height(28).Radius(7).AlignItems(ui.Center).Shrink(0)
	if tab.IsPinned {
		btn.Tooltip(tab.Title + "\n" + tab.ActivePane().Path)
	} else {
		btn.Tooltip(tab.ActivePane().Path)
	}
	isOver := BindFileDropTarget(c, btn, tab.ActivePane().Path, coord)

	isHovered := btn.Hovered()
	bg := ui.Transparent
	txtCol := t.TextMuted
	if isOver {
		btn.Border(1.5, t.Accent)
		bg = pal.Hover
		txtCol = t.Accent
	} else if isActive {
		bg = pal.TabActiveBg
		txtCol = t.Text
		btn.Border(1, pal.TabActiveBorder).Shadow(0, 1, 3, 0, pal.TabActiveShadow)
	} else if isHovered {
		bg = pal.Hover
		txtCol = t.Text
	}
	btn.Background(bg)

	bindTabContextMenu(btn, coord, idx, tab, onClose)

	if tab.IsPinned {
		renderPinnedTab(c, btn, isActive, onSelect)
		return isActive || isHovered || isOver
	}

	renderNormalTab(c, btn, tab, isActive, isHovered, canClose, showDisambig, txtCol, onSelect, onClose)
	return isActive || isHovered || isOver
}

func bindTabContextMenu(btn ui.Element, coord *app.Coordinator, idx int, tab *app.TabState, onClose func()) {
	btn.ContextMenu(func(m *ui.Menu) {
		pinLabel := "固定标签"
		if tab.IsPinned {
			pinLabel = "取消固定标签"
		}
		if m.Item(pinLabel).Chosen() {
			coord.Tabs.TogglePin(idx)
		}
		if m.Item("复制标签页").Chosen() {
			coord.Tabs.DuplicateTab(idx)
			coord.LoadCurrentTab(nil)
		}
		if len(coord.Tabs.Tabs) > 1 && coord.OnDetach != nil {
			if m.Item("在独立窗口中打开").Chosen() {
				coord.OnDetach(idx)
			}
		}
		m.Separator()
		if len(coord.Tabs.Tabs) > 1 {
			if m.Item("关闭其他标签页").Chosen() {
				coord.Tabs.CloseOtherTabs(idx)
				coord.LoadCurrentTab(nil)
			}
		}
		if idx < len(coord.Tabs.Tabs)-1 {
			if m.Item("关闭右侧标签页").Chosen() {
				coord.Tabs.CloseTabsToTheRight(idx)
				coord.LoadCurrentTab(nil)
			}
		}
		if !tab.IsPinned {
			if m.Item("关闭标签页 (⌘W)").Chosen() && onClose != nil {
				onClose()
			}
		}
	})
}

func renderPinnedTab(c *ui.Context, btn ui.Element, isActive bool, onSelect func()) {
	t := c.Theme()
	folderCol := t.TextMuted
	if isActive {
		folderCol = t.Accent
	}
	btn.Padding(0, 10).Children(func() {
		RenderFilledSymbol(c, "folder", IcFolder, 13, folderCol).Shrink(0)
	})
	if btn.Clicked() && onSelect != nil {
		onSelect()
	}
}

func renderNormalTab(c *ui.Context, btn ui.Element, tab *app.TabState, isActive, isHovered, canClose, showDisambig bool, txtCol ui.Color, onSelect, onClose func()) {
	t := c.Theme()
	folderCol := t.TextMuted
	if isActive {
		folderCol = t.Accent
	}
	fw := 400
	if isActive {
		fw = 500
	}

	var parentDisambig string
	if showDisambig {
		parent := filepath.Base(filepath.Dir(tab.ActivePane().Path))
		if parent != "" && parent != "." && parent != "/" && parent != tab.Title {
			parentDisambig = " · " + parent
		}
	}

	btn.Padding(0, 10).Gap(6).Children(func() {
		RenderFilledSymbol(c, "folder", IcFolder, 13, folderCol).Shrink(0)

		ui.Row(c).AlignItems(ui.Center).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tab.Title).FontSize(12).FontWeight(fw).TextColor(txtCol).MaxWidth(150).SingleLine().Shrink(1).MinWidth(0)
			if parentDisambig != "" {
				ui.Text(c, parentDisambig).FontSize(11).TextColor(t.TextMuted.Alpha(0.75)).MaxWidth(90).SingleLine().Shrink(1).MinWidth(0)
			}
		})

		// Close Tab Button (x): shown on active tab (muted) or hovered inactive tab when >1 tabs exist
		if canClose && (isActive || isHovered) {
			btnClose := ui.ButtonBase(c).Label("关闭标签").Size(16, 16).Radius(8).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
			closeCol := t.TextMuted.Alpha(0.75)
			if btnClose.Hovered() {
				btnClose.Background(t.Text.Alpha(0.10))
				closeCol = t.Text
			}
			btnClose.Children(func() {
				RenderSymbol(c, "xmark", IcClose, 9, closeCol).Shrink(0)
			})
			if btnClose.Clicked() && onClose != nil {
				onClose()
			}
		}
	})

	if btn.Clicked() && onSelect != nil {
		onSelect()
	}
}
