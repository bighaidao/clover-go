package ui

import (
	"fmt"

	"github.com/bighaidao/clover-go/internal/app"
	"github.com/bighaidao/clover-go/internal/fs"
	"github.com/egoist/mygo/ui"
)

// CompressModal renders the advanced archive compression dialog.
func CompressModal(c *ui.Context, coord *app.Coordinator) {
	if !coord.ShowCompressModal {
		return
	}

	t := c.Theme()
	pal := Pal(t)

	backdrop := ui.Box(c).Fill().Background(ui.Hex("#000000").Alpha(0.4)).AlignItems(ui.Center).Justify(ui.Center)
	backdrop.Children(func() {
		dialog := ui.Column(c).Width(480).Background(t.Background).Radius(10).Border(1, pal.Line).Padding(16).Gap(12)
		dialog.Shadow(0, 8, 24, 0, ui.Hex("#000000").Alpha(0.25))

		dialog.Children(func() {
			renderCompressHeader(c, coord)
			ui.Box(c).Height(1).Background(pal.Line)

			renderCompressBody(c, coord)

			if coord.CompressError != "" {
				ui.Text(c, "错误："+coord.CompressError).FontSize(11).TextColor(ui.Hex("#FF3B30")).Wrap()
			}

			ui.Box(c).Height(1).Background(pal.Line)
			renderCompressFooter(c, coord)
		})
	})
}

func renderCompressHeader(c *ui.Context, coord *app.Coordinator) {
	t := c.Theme()
	title := fmt.Sprintf("🗜️ 高级压缩 (%d 个项目)", len(coord.CompressSources))
	ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.Text)
		btnClose := ui.ButtonBase(c).Padding(2).Radius(4)
		btnClose.Children(func() {
			ui.Icon(c, IcClose).Size(12, 12).TextColor(t.TextMuted)
		})
		if btnClose.Clicked() {
			coord.CloseCompressModal()
		}
	})
}

func renderCompressBody(c *ui.Context, coord *app.Coordinator) {
	t := c.Theme()
	_, has7z := fs.Has7z()

	// 1. Output filename
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "输出文件名:").FontSize(11).TextColor(t.Text)
		ui.TextInput(c, &coord.CompressOutputName).FillWidth().FontSize(12)
	})

	// 2. Format selector
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "归档格式:").FontSize(11).TextColor(t.Text)
		ui.Row(c).Gap(6).Children(func() {
			renderCompressOptionBtn(c, "Zip (.zip)", coord.CompressFormat == fs.FormatZip, func() {
				coord.SetCompressFormat(fs.FormatZip)
			})
			label7z := "7z (.7z)"
			if !has7z {
				label7z = "7z (需安装7zz)"
			}
			renderCompressOptionBtn(c, label7z, coord.CompressFormat == fs.Format7z, func() {
				coord.SetCompressFormat(fs.Format7z)
			})
			renderCompressOptionBtn(c, "Tar.gz (.tar.gz)", coord.CompressFormat == fs.FormatTarGz, func() {
				coord.SetCompressFormat(fs.FormatTarGz)
			})
		})
	})

	// 3. Compatibility mode
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "兼容模式:").FontSize(11).TextColor(t.Text)
		ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
			renderRadioBtn(c, "Win 纯净 (去除 macOS 元数据/UTF-8)", coord.CompressMode == fs.ModeWinClean, func() {
				coord.CompressMode = fs.ModeWinClean
			})
			renderRadioBtn(c, "macOS 原生", coord.CompressMode == fs.ModeMacNative, func() {
				coord.CompressMode = fs.ModeMacNative
			})
		})
	})

	// 4. Compression level
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "压缩等级:").FontSize(11).TextColor(t.Text)
		ui.Row(c).Gap(6).Children(func() {
			renderCompressOptionBtn(c, "存储", coord.CompressLevel == fs.LevelStore, func() {
				coord.CompressLevel = fs.LevelStore
			})
			renderCompressOptionBtn(c, "快速", coord.CompressLevel == fs.LevelFast, func() {
				coord.CompressLevel = fs.LevelFast
			})
			renderCompressOptionBtn(c, "标准", coord.CompressLevel == fs.LevelNormal, func() {
				coord.CompressLevel = fs.LevelNormal
			})
			renderCompressOptionBtn(c, "极限", coord.CompressLevel == fs.LevelUltra, func() {
				coord.CompressLevel = fs.LevelUltra
			})
		})
	})

	// 5. Optional password
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "压缩密码 (可选):").FontSize(11).TextColor(t.Text)
			toggleLabel := "显示密码"
			if coord.CompressShowPassword {
				toggleLabel = "隐藏密码"
			}
			btnToggle := ui.ButtonBase(c).Padding(2, 6).Radius(4)
			btnToggle.Children(func() {
				ui.Text(c, toggleLabel).FontSize(10).TextColor(t.Accent)
			})
			if btnToggle.Clicked() {
				coord.CompressShowPassword = !coord.CompressShowPassword
			}
		})
		pwdInput := ui.TextInput(c, &coord.CompressPassword).FillWidth().FontSize(12).Placeholder("留空则不加密（加密需本机存在 7zz/7z）")
		if !coord.CompressShowPassword {
			pwdInput.Password()
		}
	})

	// 6. Optional split volume size
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, "分卷大小 (可选):").FontSize(11).TextColor(t.Text)
		ui.Row(c).Gap(6).Children(func() {
			renderCompressOptionBtn(c, "不分卷", coord.CompressSplitSize == "", func() {
				coord.CompressSplitSize = ""
			})
			renderCompressOptionBtn(c, "100 MB", coord.CompressSplitSize == "100m", func() {
				coord.CompressSplitSize = "100m"
			})
			renderCompressOptionBtn(c, "500 MB", coord.CompressSplitSize == "500m", func() {
				coord.CompressSplitSize = "500m"
			})
			renderCompressOptionBtn(c, "1 GB", coord.CompressSplitSize == "1g", func() {
				coord.CompressSplitSize = "1g"
			})
		})
	})
}

func renderCompressOptionBtn(c *ui.Context, label string, selected bool, onClick func()) {
	t := c.Theme()
	bg := Pal(t).Line.Alpha(0.5)
	txtCol := t.TextMuted
	if selected {
		bg = t.Accent.Alpha(0.15)
		txtCol = t.Accent
	}
	btn := ui.ButtonBase(c).Padding(5, 10).Radius(5).Background(bg)
	btn.Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(txtCol)
	})
	if btn.Clicked() {
		onClick()
	}
}

func renderCompressFooter(c *ui.Context, coord *app.Coordinator) {
	t := c.Theme()
	ui.Row(c).Justify(ui.End).Gap(8).AlignItems(ui.Center).Children(func() {
		btnCancel := ui.ButtonBase(c).Padding(5, 12).Radius(4).Background(Pal(t).Line)
		btnCancel.Children(func() {
			ui.Text(c, "取消").FontSize(11).TextColor(t.Text)
		})
		if btnCancel.Clicked() {
			coord.CloseCompressModal()
		}

		btnExec := ui.ButtonBase(c).Padding(5, 16).Radius(4).Background(t.Accent)
		btnExec.Children(func() {
			ui.Text(c, "开始压缩").FontSize(11).FontWeight(600).TextColor(ui.Hex("#FFFFFF"))
		})
		if btnExec.Clicked() {
			coord.ExecuteCompressModal()
		}
	})
}
