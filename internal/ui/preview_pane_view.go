package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/bighaidao/clover-go/internal/app"
	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/bighaidao/clover-go/internal/macos"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

var (
	cachedHomeDirOnce sync.Once
	cachedHomeDir     string
)

func userHomeDir() string {
	cachedHomeDirOnce.Do(func() {
		cachedHomeDir, _ = os.UserHomeDir()
	})
	return cachedHomeDir
}

// PreviewPaneView renders the right-side inspector panel (⇧⌘P / ⌘I).
func PreviewPaneView(c *ui.Context, coord *app.Coordinator, activeTab *app.TabState) {
	t := c.Theme()
	pal := Pal(t)
	// The inspector mirrors the ACTIVE pane's selection (dual-pane aware).
	pane := activeTab.ActivePane()
	pWidth := clampedPreviewWidth(coord.PreviewWidth)

	ui.Column(c).Width(pWidth).Shrink(0).FillHeight().Clip().Background(pal.Sidebar).Children(func() {
		renderPreviewResizer(c, coord)
		renderPreviewTopBar(c, coord)
		ui.Box(c).Height(1).FillWidth().Background(pal.Line).Shrink(0)

		preview := coord.CurrentPreview
		if preview == nil || pane.SelectedIdx < 0 {
			ui.Scroll(c).Grow(1).FillWidth().MinWidth(0).Padding(12, 10).Gap(10).Children(func() {
				renderFolderOverview(c, coord, pane)
			})
			return
		}

		if preview.IsMarkdown {
			ui.Column(c).Grow(1).FillWidth().MinWidth(0).Padding(10, 10).Gap(10).Children(func() {
				renderMarkdownPane(c, coord, pane, preview, pWidth)
			})
			return
		}

		ui.Scroll(c).Grow(1).FillWidth().MinWidth(0).Padding(10, 10).Gap(10).Children(func() {
			renderHeaderPreview(c, coord, preview, pWidth)
			ui.Box(c).Height(1).FillWidth().Background(pal.Line)

			renderMetadataSection(c, preview)
			ui.Box(c).Height(1).FillWidth().Background(pal.Line)

			renderColorTagsPicker(c, coord, pane, preview)
			ui.Box(c).Height(1).FillWidth().Background(pal.Line)

			renderQuickActions(c, coord, preview)

			if !preview.IsBinary && preview.Snippet != "" {
				ui.Box(c).Height(1).FillWidth().Background(pal.Line)
				renderSnippetPreview(c, coord, pane, preview)
			}
		})
	})
}

func renderPreviewTopBar(c *ui.Context, coord *app.Coordinator) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinWidth(0).Height(28).Padding(0, 10).Justify(ui.SpaceBetween).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, "简介").FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine().Shrink(0)
		btnHide := ui.ButtonBase(c).
			Label("隐藏预览栏 (⇧⌘P / ⌘I)").
			Tooltip("隐藏预览栏 (⇧⌘P / ⌘I)").
			Padding(3).Radius(4).AlignItems(ui.Center).Shrink(0)
		if btnHide.Pressed() {
			btnHide.Background(t.Text.Alpha(0.15))
		} else if btnHide.Hovered() {
			btnHide.Background(t.Text.Alpha(0.08))
		}
		btnHide.Children(func() {
			ui.Icon(c, IcClose).Size(12, 12).TextColor(t.TextMuted)
		})
		if btnHide.Clicked() {
			coord.TogglePreview()
		}
	})
}

func clampedPreviewWidth(w float32) float32 {
	if w < 220 || w > 480 {
		return 260
	}
	return w
}

func renderPreviewResizer(c *ui.Context, coord *app.Coordinator) {
	resizer := ui.Box(c).Absolute().Left(0).Top(0).Width(6).FillHeight().Cursor(ui.CursorResizeEW).ZIndex(10)
	if dx, _, ok := resizer.Dragged(); ok && dx != 0 {
		coord.UpdatePreviewWidthInMemory(dx)
	}
	if _, _, ok := resizer.DragEnded(); ok {
		coord.EndPreviewDrag()
	}
	if resizer.PressCanceled() {
		coord.CancelPreviewDrag()
	}
}

func renderFolderOverview(c *ui.Context, coord *app.Coordinator, pane *app.PaneState) {
	t := c.Theme()
	title := filepath.Base(pane.Path)
	if pane.Path == "/" {
		title = "Macintosh HD"
	}
	ui.Column(c).FillWidth().MinWidth(0).Clip().AlignItems(ui.Center).Gap(8).Padding(20, 0).Children(func() {
		var bmp *ui.Bitmap
		if coord.Icons != nil {
			bmp = coord.Icons.GetOrQueue(pane.Path, 0, 0, 128, func() {
				c.Services().Invalidate()
			})
		}
		if bmp != nil {
			ui.Image(c, bmp).Size(64, 64).Fit(ui.Contain)
		} else {
			ui.Icon(c, IcFolder).Size(56, 56).TextColor(t.Accent)
		}
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.Text).FillWidth().MinWidth(0).SingleLine().TextAlign(ui.Center).Tooltip(title)
		ui.Text(c, domain.CollapseHome(pane.Path, userHomeDir())).FontSize(11).TextColor(t.TextMuted).FillWidth().MinWidth(0).SingleLine().TruncateStart().TextAlign(ui.Center).Tooltip(pane.Path)
		ui.Text(c, fmtItemCount(len(pane.DisplayEntries))).FontSize(11).TextColor(t.TextMuted)
	})
}

func fmtItemCount(n int) string {
	return fmt.Sprintf("%d 个项目", n)
}

func renderHeaderPreview(c *ui.Context, coord *app.Coordinator, prev *app.PreviewSnapshot, pWidth float32) {
	t := c.Theme()
	renderHeaderCanvas(c, coord, prev, pWidth)

	ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Text(c, "点击或按空格快速查看").FontSize(10).TextColor(t.TextMuted.Alpha(0.6))
	})

	renderHeaderTitle(c, prev)
}

func renderHeaderCanvas(c *ui.Context, coord *app.Coordinator, prev *app.PreviewSnapshot, pWidth float32) {
	t := c.Theme()
	pal := Pal(t)

	// High-resolution canvas for rich file preview
	canvasW := pWidth - 20
	if canvasW < 160 {
		canvasW = 160
	}
	canvasH := float32(160)

	btnCanvas := ui.ButtonBase(c).Width(canvasW).Height(canvasH).Radius(6).Background(pal.Inset).AlignItems(ui.Center).Justify(ui.Center)
	if btnCanvas.Hovered() {
		btnCanvas.Background(pal.Hover)
	}

	btnCanvas.Children(func() {
		if coord.CurrentVideoPlayer != nil && coord.CurrentVideoPath == prev.Path {
			ui.Video(c, coord.CurrentVideoPlayer).Size(canvasW-16, canvasH-24).Fit(ui.Contain)
		} else {
			var bmp *ui.Bitmap
			if coord.Icons != nil {
				bmp = coord.Icons.GetOrQueue(prev.Path, prev.ModTimeUnix, prev.Size, 512, func() {
					c.Services().Invalidate()
				})
			}
			if bmp != nil {
				ui.Image(c, bmp).Size(canvasW-16, canvasH-24).Fit(ui.Contain)
			} else {
				ic := IcFile
				if prev.Kind == "文件夹" {
					ic = IcFolder
				}
				ui.Icon(c, ic).Size(64, 64).TextColor(t.Accent)
			}
		}
	})

	if btnCanvas.Clicked() {
		macos.ToggleQuickLook(prev.Path)
	}
}

func renderHeaderTitle(c *ui.Context, prev *app.PreviewSnapshot) {
	t := c.Theme()
	ui.Column(c).FillWidth().MinWidth(0).Clip().AlignItems(ui.Center).Gap(2).Children(func() {
		ui.Text(c, prev.Name).FontSize(13).FontWeight(600).TextColor(t.Text).Lines(1, 2).TextAlign(ui.Center).FillWidth().MinWidth(0).Tooltip(prev.Path)

		subText := prev.Kind
		if prev.IsGIF {
			subText = "动态动图"
			if prev.ImageDimensions != "" {
				subText = fmt.Sprintf("动态动图 · %s", prev.ImageDimensions)
			}
		} else if prev.PDFPages > 0 {
			subText = fmt.Sprintf("%s · 共 %d 页", prev.Kind, prev.PDFPages)
		} else if prev.ImageDimensions != "" {
			subText = fmt.Sprintf("%s · %s", prev.Kind, prev.ImageDimensions)
		}
		ui.Text(c, subText).FontSize(11).TextColor(t.TextMuted).SingleLine().FillWidth().MinWidth(0).TextAlign(ui.Center).Tooltip(subText)
	})
}

func renderMetadataSection(c *ui.Context, prev *app.PreviewSnapshot) {
	ui.Column(c).FillWidth().MinWidth(0).Clip().Gap(4).Children(func() {
		metaRow(c, "大小", domain.FormatSize(prev.Size), false)
		if prev.ImageDimensions != "" {
			metaRow(c, "尺寸", prev.ImageDimensions, false)
		}
		if prev.PDFPages > 0 {
			metaRow(c, "页数", fmt.Sprintf("%d 页", prev.PDFPages), false)
		}
		metaRow(c, "修改时间", prev.ModTime, false)
		metaRow(c, "权限", prev.Mode, false)
		metaRow(c, "路径", domain.CollapseHome(prev.Path, userHomeDir()), true)
	})
}

func metaRow(c *ui.Context, label, val string, truncateStart bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinWidth(0).Clip().Justify(ui.SpaceBetween).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).Width(56).Shrink(0)
		txt := ui.Text(c, val).FontSize(11).TextColor(t.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.End).Tooltip(val)
		if truncateStart {
			txt.TruncateStart()
		}
	})
}

type colorTagDef struct {
	Idx   int
	Name  string
	Color ui.Color
}

func getColorTagDefs(t *ui.Theme) []colorTagDef {
	return []colorTagDef{
		{macos.TagRed, "红色", TintRed.C(t)},
		{macos.TagOrange, "橙色", TintOrange.C(t)},
		{macos.TagYellow, "黄色", ui.Hex("#FFCC00")},
		{macos.TagGreen, "绿色", TintGreen.C(t)},
		{macos.TagBlue, "蓝色", TintBlue.C(t)},
		{macos.TagPurple, "紫色", TintPurple.C(t)},
		{macos.TagGray, "灰色", TintGray.C(t)},
	}
}

func renderColorTagsPicker(c *ui.Context, coord *app.Coordinator, pane *app.PaneState, prev *app.PreviewSnapshot) {
	t := c.Theme()
	tags := getColorTagDefs(t)

	ui.Column(c).FillWidth().MinWidth(0).Gap(6).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Finder 颜色标签").FontSize(11).FontWeight(600).TextColor(t.TextMuted)
			if prev.ColorTag != macos.TagNone {
				btnClear := ui.ButtonBase(c).Padding(1, 4).Radius(3)
				btnClear.Children(func() {
					ui.Text(c, "清除").FontSize(10).TextColor(t.TextMuted)
				})
				if btnClear.Clicked() {
					_ = macos.RemoveFileTags(prev.Path)
					prev.ColorTag = macos.TagNone
					applyTagToPaneItem(pane, prev.Path, nil)
					coord.Invalidate()
				}
			}
		})
		renderColorTagButtons(c, coord, pane, prev, tags)
	})
}

func renderColorTagButtons(c *ui.Context, coord *app.Coordinator, pane *app.PaneState, prev *app.PreviewSnapshot, tags []colorTagDef) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinWidth(0).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		for _, tg := range tags {
			tagIdx := tg.Idx
			tagName := tg.Name
			isSelected := prev.ColorTag == tagIdx
			btn := ui.ButtonBase(c).Padding(2).Radius(10).AlignItems(ui.Center)
			if isSelected {
				btn.Border(1.5, t.Accent)
			}
			btn.Children(func() {
				ColorDot(c, tg.Color, 12)
			})
			if btn.Clicked() {
				if isSelected {
					_ = macos.RemoveFileTags(prev.Path)
					prev.ColorTag = macos.TagNone
					applyTagToPaneItem(pane, prev.Path, nil)
				} else {
					_ = macos.SetFileTag(prev.Path, tagIdx)
					prev.ColorTag = tagIdx
					applyTagToPaneItem(pane, prev.Path, []string{tagName})
				}
				coord.Invalidate()
			}
		}
	})
}

func renderQuickActions(c *ui.Context, coord *app.Coordinator, prev *app.PreviewSnapshot) {
	ui.Row(c).FillWidth().MinWidth(0).Wrap().Gap(6).Children(func() {
		btnTerm := PillButton(c, IcTerminal, "终端", false).Padding(4, 8).Shrink(0)
		if btnTerm.Clicked() {
			_ = macos.OpenInTerminal(prev.Path)
		}

		btnEdit := PillButton(c, IcEdit, "编辑", false).Padding(4, 8).Shrink(0)
		if btnEdit.Clicked() {
			_ = macos.OpenInEditor(prev.Path)
		}

		btnCopy := PillButton(c, IcCopy, "复制路径", false).Padding(4, 8).Shrink(0)
		if btnCopy.Clicked() {
			_ = macos.CopyPath(prev.Path, "posix")
		}
	})

	_ = coord
}

func renderSnippetPreview(c *ui.Context, coord *app.Coordinator, pane *app.PaneState, prev *app.PreviewSnapshot) {
	t := c.Theme()
	snippet := prev.Snippet
	truncated := len(snippet) >= 32768

	ui.Column(c).FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			title := "内容预览"
			if prev.IsMarkdown {
				title = "Markdown 预览"
			} else if prev.IsCode && prev.CodeLang != "" {
				title = fmt.Sprintf("代码预览 (%s)", prev.CodeLang)
			}
			ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(t.TextMuted)
			if truncated {
				ui.Text(c, "(展示前 32KB)").FontSize(10).TextColor(t.TextMuted.Alpha(0.6))
			}
		})

		if prev.IsMarkdown {
			ui.Scroll(c).MaxHeight(200).Padding(8).Radius(6).Background(Pal(t).Inset).Children(func() {
				markdown.View(c, snippet, buildMarkdownOptions(c, coord, pane, prev))
			})
		} else if coord.CurrentEditorState != nil && coord.CurrentEditorPath == prev.Path {
			ui.Box(c).Height(180).Radius(6).Background(Pal(t).Inset).Padding(4).Children(func() {
				editor.View(c, coord.CurrentEditorState).Fill()
			})
		} else {
			lines := snippet
			if len(lines) > 4096 {
				lines = lines[:4096]
			}
			ui.Scroll(c).MaxHeight(160).Padding(6).Radius(6).Background(Pal(t).Inset).Children(func() {
				ui.Text(c, lines).FontSize(10).TextColor(t.Text).Lines(1, 100).PreserveSpaces()
			})
		}
	})
}
