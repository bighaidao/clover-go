package ui

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/bighaidao/clover-go/internal/app"
	"github.com/bighaidao/clover-go/internal/config"
	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/egoist/mygo/ui"
)

func setupPreviewTestState(t *testing.T, previewWidth float32) (*app.Coordinator, string) {
	t.Helper()
	coord := createTestCoordinator(t)
	coord.ShowPreview = true
	coord.PreviewWidth = previewWidth

	home := userHomeDir()
	baseDir := "/Users/test"
	if home != "" {
		baseDir = home
	}
	longName := "SuperLongDocumentName_ForInspectorContainmentVerification_20261119_Final_v2.pdf"
	longPath := filepath.Join(baseDir, "Projects", "VeryDeepNestedDirectory", "WorkspaceArchive", "SubFolderAlpha", longName)

	pane := coord.Tabs.ActiveTab().ActivePane()
	pane.Path = filepath.Dir(longPath)
	pane.Entries = []domain.FileInfo{
		{
			Name:    "other_item.txt",
			Path:    filepath.Join(filepath.Dir(longPath), "other_item.txt"),
			Kind:    "纯文本",
			Size:    1024,
			ModTime: time.Date(2025, 1, 2, 3, 4, 0, 0, time.Local),
		},
	}
	pane.DisplayEntries = pane.Entries
	pane.SelectedIdx = 0

	coord.CurrentPreview = &app.PreviewSnapshot{
		Path:    longPath,
		Name:    longName,
		Kind:    "PDF 文档",
		Size:    38063308, // 36.3 MB — unique to preview pane for tt.Find
		ModTime: "2026/11/19 10:35",
		Mode:    "-rw-r--r--",
	}
	return coord, longPath
}

func TestPreviewPane_ContainmentAt220And260(t *testing.T) {
	const winW = 960
	const winH = 680

	for _, pWidth := range []float32{220, 260} {
		t.Run(fmt.Sprintf("width_%.0fpx", pWidth), func(t *testing.T) {
			coord, longPath := setupPreviewTestState(t, pWidth)
			appState := NewAppState(coord)

			tt := ui.NewTester(func(c *ui.Context) {
				appState.View(c)
			}, winW, winH)
			tt.Frame()

			previewRight := float32(winW)
			previewLeft := previewRight - pWidth

			// Top bar title & hide button must be inside preview pane bounds.
			titleRect, ok := tt.Find("简介")
			if !ok {
				t.Fatalf("width=%.0f: expected preview header '简介' to be rendered", pWidth)
			}
			if titleRect.X < previewLeft-1 || titleRect.X+titleRect.W > previewRight+0.5 {
				t.Errorf("width=%.0f: header '简介' out of bounds: rect=%+v, pane=[%.1f, %.1f]",
					pWidth, titleRect, previewLeft, previewRight)
			}

			hideRect, ok := tt.Find("隐藏预览栏 (⇧⌘P / ⌘I)")
			if !ok {
				t.Fatalf("width=%.0f: expected hide button to be found", pWidth)
			}
			if hideRect.X+hideRect.W > previewRight+0.5 {
				t.Errorf("width=%.0f: hide button overflows right edge: rect=%+v, right=%.1f",
					pWidth, hideRect, previewRight)
			}

			// All metadata values must stay strictly within previewPane.Right.
			collapsedPath := domain.CollapseHome(longPath, userHomeDir())
			metaValues := []string{
				domain.FormatSize(coord.CurrentPreview.Size),
				coord.CurrentPreview.ModTime,
				coord.CurrentPreview.Mode,
				collapsedPath,
			}
			for _, val := range metaValues {
				r, found := tt.Find(val)
				if !found {
					t.Errorf("width=%.0f: metadata value %q not found in rendered tree", pWidth, val)
					continue
				}
				if r.X < previewLeft-1 || r.X+r.W > previewRight+0.5 {
					t.Errorf("width=%.0f: metadata value %q overflows preview pane: rect=%+v, pane=[%.1f, %.1f]",
						pWidth, val, r, previewLeft, previewRight)
				}
			}

			// Quick action buttons must wrap and stay strictly within previewPane.Right.
			for _, label := range []string{"终端", "编辑", "复制路径"} {
				r, found := tt.Find(label)
				if !found {
					t.Errorf("width=%.0f: quick action button %q not found", pWidth, label)
					continue
				}
				if r.X < previewLeft-1 || r.X+r.W > previewRight+0.5 {
					t.Errorf("width=%.0f: quick action button %q overflows preview pane: rect=%+v, pane=[%.1f, %.1f]",
						pWidth, label, r, previewLeft, previewRight)
				}
			}
		})
	}
}

func TestPreviewPane_HideButtonTogglesPreviewOff(t *testing.T) {
	coord, _ := setupPreviewTestState(t, 250)
	appState := NewAppState(coord)

	tt := ui.NewTester(func(c *ui.Context) {
		appState.View(c)
	}, 960, 680)
	tt.Frame()

	if !coord.ShowPreview {
		t.Fatalf("expected ShowPreview=true initially")
	}

	// Click the [×] hide button in the preview pane header (not the toolbar eye button).
	// Both have label/tooltip containing "隐藏预览栏 (⇧⌘P / ⌘I)", so locate the one
	// inside the preview pane header (same row as "简介") to be exact.
	headerRect, ok := tt.Find("简介")
	if !ok {
		t.Fatalf("expected preview header '简介' to be rendered")
	}
	// The [×] button sits at the right end of the header row (padding right 10px, button ~18px).
	tt.ClickAt(960-18, headerRect.Y+headerRect.H/2)
	tt.Frame()

	if coord.ShowPreview {
		t.Fatalf("expected coord.ShowPreview == false after clicking preview [×] hide button")
	}
}

func TestStatusBar_LongToastKeepsGridControlsVisible(t *testing.T) {
	coord := createTestCoordinator(t)
	coord.ViewMode = config.ViewGrid
	coord.ToastMessage = "这是一条非常非常非常非常长的状态栏提示消息，用于测试最大宽度限制不会把右侧网格缩放按钮挤出屏幕之外_1234567890"
	appState := NewAppState(coord)

	const winW = 700
	tt := ui.NewTester(func(c *ui.Context) {
		appState.View(c)
	}, winW, 500)
	tt.Frame()

	plusRect, ok := tt.Find("放大图标")
	if !ok {
		t.Fatalf("expected grid zoom-in button '放大图标' to be rendered")
	}
	if plusRect.X+plusRect.W > float32(winW)+0.5 {
		t.Errorf("grid zoom-in button pushed off-screen by long toast: rect=%+v, winW=%d", plusRect, winW)
	}
}
