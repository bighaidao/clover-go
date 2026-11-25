package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/bighaidao/clover-go/internal/fs"
)

func formatExtension(format fs.ArchiveFormat) string {
	switch format {
	case fs.Format7z:
		return "7z"
	case fs.FormatTarGz:
		return "tar.gz"
	default:
		return "zip"
	}
}

func defaultArchiveName(items []domain.FileInfo, dstDir string, format fs.ArchiveFormat) string {
	ext := formatExtension(format)
	if len(items) == 1 {
		return items[0].Name + "." + ext
	}
	parent := filepath.Base(dstDir)
	if parent != "" && parent != "." && parent != "/" && parent != string(filepath.Separator) {
		return parent + "." + ext
	}
	return fmt.Sprintf("%s等%d项.%s", items[0].Name, len(items), ext)
}

func stripKnownArchiveExt(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tgz", ".zip", ".7z", ".tar"} {
		if strings.HasSuffix(lower, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

// OpenCompressModal opens the advanced compression options modal for selected items.
func (c *Coordinator) OpenCompressModal(pane *PaneState) {
	if pane == nil {
		return
	}
	items := c.SelectedItems(pane)
	if len(items) == 0 {
		return
	}
	paths := make([]string, len(items))
	for i, it := range items {
		paths[i] = it.Path
	}
	c.CompressPane = pane
	c.CompressSources = paths
	c.CompressOutputDir = pane.Path
	c.CompressFormat = fs.FormatZip
	c.CompressMode = fs.ModeWinClean
	c.CompressLevel = fs.LevelNormal
	c.CompressPassword = ""
	c.CompressSplitSize = ""
	c.CompressShowPassword = false
	c.CompressError = ""
	c.CompressOutputName = defaultArchiveName(items, pane.Path, fs.FormatZip)
	c.ShowCompressModal = true
	c.Invalidate()
}

// SetCompressFormat updates the target archive format and syncs the output filename extension.
func (c *Coordinator) SetCompressFormat(format fs.ArchiveFormat) {
	c.CompressFormat = format
	c.CompressError = ""
	stem := strings.TrimSpace(stripKnownArchiveExt(c.CompressOutputName))
	if stem == "" {
		stem = "归档"
	}
	c.CompressOutputName = stem + "." + formatExtension(format)
}

// CloseCompressModal closes the advanced compression modal and clears sensitive fields.
func (c *Coordinator) CloseCompressModal() {
	c.ShowCompressModal = false
	c.CompressError = ""
	c.CompressPassword = ""
	c.CompressShowPassword = false
	c.Invalidate()
}

// ExecuteCompressModal validates modal inputs and starts the background compression job.
func (c *Coordinator) ExecuteCompressModal() {
	if len(c.CompressSources) == 0 {
		c.CompressError = "未选择任何待压缩项目"
		return
	}
	name := strings.TrimSpace(c.CompressOutputName)
	if name == "" {
		c.CompressError = "请输入输出文件名"
		return
	}
	if strings.ContainsAny(name, "/\\") {
		c.CompressError = "文件名不能包含路径分隔符"
		return
	}
	expectedExt := "." + formatExtension(c.CompressFormat)
	if !strings.HasSuffix(strings.ToLower(name), expectedExt) {
		name += expectedExt
	}

	needs7z := c.CompressFormat == fs.Format7z || c.CompressPassword != "" || c.CompressSplitSize != ""
	if needs7z {
		if _, ok := fs.Has7z(); !ok {
			c.CompressError = "当前未检测到 7zz/7z 工具，无法使用 7z 格式、密码加密或分卷功能"
			return
		}
	}
	if c.IsArchiveTaskRunning() {
		c.CompressError = "已有压缩或解压任务正在进行，请等待完成或先取消"
		return
	}

	dstPath := fs.NextAvailableName(filepath.Join(c.CompressOutputDir, name))
	sources := append([]string(nil), c.CompressSources...)
	opts := fs.CompressOptions{
		Format:     c.CompressFormat,
		Mode:       c.CompressMode,
		Level:      c.CompressLevel,
		Password:   c.CompressPassword,
		SplitSize:  c.CompressSplitSize,
		KeepTopDir: true,
	}

	c.CloseCompressModal()
	c.runCompress(sources, dstPath, opts)
}

// IsArchiveTaskRunning reports whether an archive compression or extraction task is active.
func (c *Coordinator) IsArchiveTaskRunning() bool {
	c.archiveMu.Lock()
	defer c.archiveMu.Unlock()
	return c.ArchiveTaskRunning
}

// ArchiveTaskSnapshot returns a consistent snapshot of the active archive task for UI rendering.
func (c *Coordinator) ArchiveTaskSnapshot() (running bool, label string, percent float32, current string) {
	c.archiveMu.Lock()
	defer c.archiveMu.Unlock()
	return c.ArchiveTaskRunning, c.ArchiveTaskLabel, c.ArchiveTaskPercent, c.ArchiveTaskCurrent
}

// CancelArchiveTask cancels the currently running compression or extraction task, if any.
func (c *Coordinator) CancelArchiveTask() {
	c.archiveMu.Lock()
	cancel := c.archiveCancel
	c.archiveMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *Coordinator) beginArchiveTask(label string) (context.Context, bool) {
	c.archiveMu.Lock()
	if c.ArchiveTaskRunning {
		c.archiveMu.Unlock()
		return nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.archiveCancel = cancel
	c.ArchiveTaskRunning = true
	c.ArchiveTaskLabel = label
	c.ArchiveTaskPercent = 0
	c.ArchiveTaskCurrent = ""
	c.archiveMu.Unlock()
	c.Invalidate()
	return ctx, true
}

func (c *Coordinator) finishArchiveTask() {
	c.archiveMu.Lock()
	if c.archiveCancel != nil {
		c.archiveCancel()
		c.archiveCancel = nil
	}
	c.ArchiveTaskRunning = false
	c.ArchiveTaskLabel = ""
	c.ArchiveTaskPercent = 0
	c.ArchiveTaskCurrent = ""
	c.archiveMu.Unlock()
}

func (c *Coordinator) makeProgressReporter() func(done, total int64, currentFile string) {
	var lastUpdate time.Time
	var lastPct int
	return func(done, total int64, currentFile string) {
		var pct float32
		if total > 0 {
			pct = float32(done) * 100 / float32(total)
			if pct > 100 {
				pct = 100
			}
		}
		now := time.Now()
		intPct := int(pct)
		if now.Sub(lastUpdate) < 80*time.Millisecond && intPct == lastPct && intPct < 100 {
			return
		}
		lastUpdate = now
		lastPct = intPct
		c.runOnMain(func() {
			c.archiveMu.Lock()
			running := c.ArchiveTaskRunning
			if running {
				c.ArchiveTaskPercent = pct
				c.ArchiveTaskCurrent = currentFile
			}
			c.archiveMu.Unlock()
			if running {
				c.Invalidate()
			}
		})
	}
}

func (c *Coordinator) runCompress(srcPaths []string, dstPath string, opts fs.CompressOptions) {
	baseName := filepath.Base(dstPath)
	ctx, ok := c.beginArchiveTask("正在压缩 " + baseName)
	if !ok {
		c.Toast("已有压缩或解压任务正在进行，请稍候…")
		return
	}
	opts.OnProgress = c.makeProgressReporter()

	go func() {
		err := fs.Compress(ctx, srcPaths, dstPath, opts)
		c.runOnMain(func() {
			c.finishArchiveTask()
			switch {
			case errors.Is(err, context.Canceled):
				c.Toast("已取消压缩: " + baseName)
			case err != nil:
				c.Toast(fmt.Sprintf("压缩失败: %v", err))
			default:
				c.Toast("压缩完成: " + baseName)
			}
			c.LoadCurrentTab(nil)
		})
	}()
}

func (c *Coordinator) runExtract(archivePaths []string, dstDir string, onSuccess func()) {
	if len(archivePaths) == 0 {
		return
	}
	labelName := filepath.Base(archivePaths[0])
	if len(archivePaths) > 1 {
		labelName = fmt.Sprintf("%s 等 %d 项", labelName, len(archivePaths))
	}
	ctx, ok := c.beginArchiveTask("正在解压 " + labelName)
	if !ok {
		c.Toast("已有压缩或解压任务正在进行，请稍候…")
		return
	}
	report := c.makeProgressReporter()

	go func() {
		var firstErr error
		totalCount := len(archivePaths)
		for idx, ap := range archivePaths {
			if ctx.Err() != nil {
				firstErr = ctx.Err()
				break
			}
			err := fs.ExtractArchiveWithContext(ctx, ap, dstDir, "", func(done, total int64, currentFile string) {
				if totalCount > 1 && total > 0 {
					overallDone := int64(idx)*100 + done*100/total
					report(overallDone, int64(totalCount)*100, currentFile)
					return
				}
				report(done, total, currentFile)
			})
			if err != nil {
				firstErr = err
				break
			}
		}

		c.runOnMain(func() {
			c.finishArchiveTask()
			switch {
			case errors.Is(firstErr, context.Canceled):
				c.Toast("已取消解压: " + labelName)
			case firstErr != nil:
				c.Toast(fmt.Sprintf("解压失败: %v", firstErr))
			default:
				c.Toast("解压完成: " + labelName)
				if onSuccess != nil {
					onSuccess()
				}
			}
			c.LoadCurrentTab(nil)
		})
	}()
}
