package fs

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Has7z probes for a usable 7zz or 7z executable in the app bundle, PATH,
// Homebrew, or /usr/local/bin.
func Has7z() (string, bool) {
	var candidates []string

	if exe, err := os.Executable(); err == nil {
		// App Bundle: Contents/MacOS/<bin> -> Contents/Helpers/7zz
		bundleHelper := filepath.Join(filepath.Dir(exe), "..", "Helpers", "7zz")
		candidates = append(candidates, bundleHelper)
	}

	for _, name := range []string{"7zz", "7z"} {
		if p, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, p)
		}
	}

	candidates = append(candidates,
		"/opt/homebrew/bin/7zz",
		"/opt/homebrew/bin/7z",
		"/usr/local/bin/7zz",
		"/usr/local/bin/7z",
	)

	for _, c := range candidates {
		info, err := os.Stat(c)
		if err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return c, true
		}
	}
	return "", false
}

var sevenZipProgressRe = regexp.MustCompile(`(\d{1,3})%(?:\s+\d+\s+[+\-=]\s+(.*))?`)

func compressWith7z(ctx context.Context, srcPaths []string, dstPath string, opts CompressOptions) error {
	bin, ok := Has7z()
	if !ok {
		return fmt.Errorf("未检测到 7zz/7z 工具，无法执行 .7z、加密或分卷压缩（请安装 7zip）")
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return fmt.Errorf("create destination dir: %w", err)
	}

	// Ensure 7zz creates a fresh archive rather than appending to an existing file.
	_ = os.Remove(dstPath)

	args := []string{"a"}
	switch opts.Format {
	case Format7z:
		args = append(args, "-t7z")
	case FormatZip:
		args = append(args, "-tzip")
		if opts.Mode == ModeWinClean {
			args = append(args, "-mcu=on")
		}
	case FormatTarGz:
		return fmt.Errorf("7z 引擎不支持直接创建 .tar.gz，请使用默认纯 Go 引擎")
	default:
		return fmt.Errorf("不支持的归档格式: %s", opts.Format)
	}

	args = append(args, "-mx="+sevenZipLevelFor(opts.Level))

	if opts.Password != "" {
		args = append(args, "-p"+opts.Password)
		if opts.Format == Format7z {
			args = append(args, "-mhe=on")
		}
	}
	if opts.SplitSize != "" {
		args = append(args, "-v"+opts.SplitSize)
	}
	if opts.Mode == ModeWinClean {
		args = append(args,
			"-xr!.DS_Store",
			"-xr!__MACOSX",
			"-xr!._*",
			"-xr!.localized",
			"-xr!.Spotlight-V100",
			"-xr!.Trashes",
			"-xr!.fseventsd",
		)
	}
	args = append(args, "-bsp1", "-y", dstPath)

	var cmdDir string
	if len(srcPaths) == 1 && !opts.KeepTopDir {
		if info, err := os.Lstat(srcPaths[0]); err == nil && info.IsDir() {
			cmdDir = srcPaths[0]
			args = append(args, ".")
		} else {
			args = append(args, srcPaths[0])
		}
	} else {
		args = append(args, srcPaths...)
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	if cmdDir != "" {
		cmd.Dir = cmdDir
	}

	if err := run7zWithProgress(ctx, cmd, opts.OnProgress); err != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("7z 压缩失败: %w", err)
	}
	return nil
}

func extractWith7z(ctx context.Context, srcPath, dstDir, password string, onProgress func(done, total int64, currentFile string)) error {
	bin, ok := Has7z()
	if !ok {
		return fmt.Errorf("未检测到 7zz/7z 工具，无法解压 %s（请安装 7zip）", filepath.Base(srcPath))
	}
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return fmt.Errorf("create extraction dir: %w", err)
	}

	args := []string{"x", "-y", "-bsp1", "-o" + dstDir}
	if password != "" {
		args = append(args, "-p"+password)
	} else {
		// Prevent 7zz from blocking on stdin if the archive is encrypted.
		args = append(args, "-p-")
	}
	args = append(args, srcPath)

	cmd := exec.CommandContext(ctx, bin, args...)
	if err := run7zWithProgress(ctx, cmd, onProgress); err != nil {
		return fmt.Errorf("7z 解压失败: %w", err)
	}
	return nil
}

func run7zWithProgress(ctx context.Context, cmd *exec.Cmd, onProgress func(done, total int64, currentFile string)) error {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	if onProgress != nil {
		scanner := bufio.NewScanner(stdout)
		scanner.Split(scanCRorLF)
		for scanner.Scan() {
			line := scanner.Text()
			if m := sevenZipProgressRe.FindStringSubmatch(line); len(m) > 0 {
				if pct, convErr := strconv.ParseInt(m[1], 10, 64); convErr == nil {
					file := ""
					if len(m) > 2 {
						file = strings.TrimSpace(m[2])
					}
					onProgress(pct, 100, file)
				}
			}
		}
	} else {
		_, _ = io.Copy(io.Discard, stdout)
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return fmt.Errorf("%s (%w)", errMsg, err)
		}
		return err
	}
	if onProgress != nil {
		onProgress(100, 100, "")
	}
	return nil
}

func scanCRorLF(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func sevenZipLevelFor(level CompressLevel) string {
	switch level {
	case LevelStore:
		return "0"
	case LevelFast:
		return "1"
	case LevelUltra:
		return "9"
	default:
		return "5"
	}
}
