package ui

import (
	"testing"

	"github.com/bighaidao/clover-go/internal/fs"
	"github.com/egoist/mygo/ui"
)

func TestCompressModal_Render(t *testing.T) {
	coord := createTestCoordinator(t)
	defer coord.Close()

	coord.ShowCompressModal = true
	coord.CompressSources = []string{"/tmp/demo.txt"}
	coord.CompressOutputDir = "/tmp"
	coord.CompressOutputName = "demo.txt.zip"
	coord.CompressFormat = fs.FormatZip
	coord.CompressMode = fs.ModeWinClean
	coord.CompressLevel = fs.LevelNormal

	tt := ui.NewTester(func(c *ui.Context) {
		CompressModal(c, coord)
	}, 800, 600)
	tt.Frame()

	coord.CompressError = "测试错误提示"
	coord.CompressShowPassword = true
	tt.Frame()
}

func TestStatusBar_ArchiveProgressRender(t *testing.T) {
	coord := createTestCoordinator(t)
	defer coord.Close()

	coord.ArchiveTaskRunning = true
	coord.ArchiveTaskLabel = "正在压缩 demo.zip"
	coord.ArchiveTaskPercent = 42
	coord.ArchiveTaskCurrent = "/tmp/demo.txt"

	tt := ui.NewTester(func(c *ui.Context) {
		renderStatusBar(c, coord, coord.Tabs.ActiveTab())
	}, 900, 80)
	tt.Frame()
}
