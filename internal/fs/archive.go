package fs

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ArchiveFormat identifies the target archive container format.
type ArchiveFormat string

const (
	FormatZip   ArchiveFormat = "zip"
	FormatTarGz ArchiveFormat = "tar.gz"
	Format7z    ArchiveFormat = "7z"
)

// CompressMode controls cross-platform compatibility vs macOS metadata preservation.
type CompressMode string

const (
	ModeWinClean  CompressMode = "win_clean"
	ModeMacNative CompressMode = "mac_native"
)

// CompressLevel controls the compression ratio vs speed tradeoff.
type CompressLevel string

const (
	LevelNormal CompressLevel = "normal"
	LevelStore  CompressLevel = "store"
	LevelFast   CompressLevel = "fast"
	LevelUltra  CompressLevel = "ultra"
)

// CompressOptions configures archive creation behavior.
type CompressOptions struct {
	Format     ArchiveFormat
	Mode       CompressMode
	Level      CompressLevel
	Password   string
	SplitSize  string
	KeepTopDir bool
	OnProgress func(done, total int64, currentFile string)
}

// Compress creates an archive at dstPath from srcPaths according to opts.
// By default (ModeWinClean + FormatZip), it uses the pure-Go streaming ZIP
// engine with UTF-8 EFS Bit 11, NFC normalization, and macOS junk filtering.
func Compress(ctx context.Context, srcPaths []string, dstPath string, opts CompressOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(srcPaths) == 0 {
		return fmt.Errorf("no source items to compress")
	}
	for _, src := range srcPaths {
		if _, err := os.Lstat(src); err != nil {
			return fmt.Errorf("source item not found: %w", err)
		}
	}

	if opts.Format == "" {
		opts.Format = FormatZip
	}
	if opts.Mode == "" {
		opts.Mode = ModeWinClean
	}
	if opts.Level == "" {
		opts.Level = LevelNormal
	}

	if opts.Format == Format7z || opts.Password != "" || opts.SplitSize != "" {
		return compressWith7z(ctx, srcPaths, dstPath, opts)
	}

	switch opts.Format {
	case FormatZip:
		if opts.Mode == ModeMacNative {
			return compressWithDitto(ctx, srcPaths, dstPath, opts)
		}
		return createCleanZip(ctx, srcPaths, dstPath, opts)
	case FormatTarGz:
		return createCleanTarGz(ctx, srcPaths, dstPath, opts)
	default:
		return fmt.Errorf("unsupported archive format: %s", opts.Format)
	}
}

// CreateZip compresses srcPath into dstZip using the Win-clean pure-Go engine.
func CreateZip(srcPath, dstZip string) error {
	return CreateZipMulti([]string{srcPath}, dstZip)
}

// CreateZipMulti compresses one or more source paths into dstZip using the
// Win-clean pure-Go streaming engine (no temporary physical staging copy).
func CreateZipMulti(srcPaths []string, dstZip string) error {
	return Compress(context.Background(), srcPaths, dstZip, CompressOptions{
		Format:     FormatZip,
		Mode:       ModeWinClean,
		Level:      LevelNormal,
		KeepTopDir: false,
	})
}

func compressWithDitto(ctx context.Context, srcPaths []string, dstZip string, opts CompressOptions) error {
	if err := os.MkdirAll(filepath.Dir(dstZip), 0755); err != nil {
		return fmt.Errorf("create zip destination dir: %w", err)
	}

	archiveSrc := srcPaths[0]
	var args []string
	if len(srcPaths) > 1 {
		stageDir, err := os.MkdirTemp(filepath.Dir(dstZip), ".clover-ditto-*")
		if err != nil {
			return fmt.Errorf("create staging dir: %w", err)
		}
		defer os.RemoveAll(stageDir)

		for _, src := range srcPaths {
			if _, err := CopyItem(src, stageDir, PolicyKeepBoth); err != nil {
				return fmt.Errorf("stage %q: %w", src, err)
			}
		}
		archiveSrc = stageDir
		args = []string{"-c", "-k", "--sequesterRsrc", archiveSrc, dstZip}
	} else {
		args = []string{"-c", "-k", "--sequesterRsrc"}
		if opts.KeepTopDir {
			if info, err := os.Lstat(archiveSrc); err == nil && info.IsDir() {
				args = append(args, "--keepParent")
			}
		}
		args = append(args, archiveSrc, dstZip)
	}

	cmd := exec.CommandContext(ctx, "/usr/bin/ditto", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ditto zip failed: %s (%w)", stderr.String(), err)
	}
	if opts.OnProgress != nil {
		opts.OnProgress(100, 100, "")
	}
	return nil
}

// ExtractZip extracts zipPath into dstDir using macOS native ditto.
func ExtractZip(zipPath, dstDir string) error {
	return ExtractArchiveWithContext(context.Background(), zipPath, dstDir, "", nil)
}

// ExtractArchive extracts zip, tar, tar.gz, or 7z to dstDir.
func ExtractArchive(archivePath, dstDir string) error {
	return ExtractArchiveWithContext(context.Background(), archivePath, dstDir, "", nil)
}

// ExtractArchiveWithContext extracts zip, tar, tar.gz, or 7z to dstDir with
// cancellation, optional password, and optional progress callback.
func ExtractArchiveWithContext(ctx context.Context, srcPath, dstDir, password string, onProgress func(done, total int64, currentFile string)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, err := os.Lstat(srcPath); err != nil {
		return fmt.Errorf("archive file not found: %w", err)
	}
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return fmt.Errorf("create extraction dir: %w", err)
	}

	lower := strings.ToLower(srcPath)
	if strings.HasSuffix(lower, ".7z") || password != "" {
		return extractWith7z(ctx, srcPath, dstDir, password, onProgress)
	}

	if strings.HasSuffix(lower, ".zip") {
		cmd := exec.CommandContext(ctx, "/usr/bin/ditto", "-x", "-k", srcPath, dstDir)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			// Fallback to 7z if available (e.g. encrypted/unsupported zip method).
			if _, ok := Has7z(); ok {
				return extractWith7z(ctx, srcPath, dstDir, password, onProgress)
			}
			return fmt.Errorf("ditto unzip failed: %s (%w)", stderr.String(), err)
		}
		if onProgress != nil {
			onProgress(100, 100, "")
		}
		return nil
	}

	var cmd *exec.Cmd
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		cmd = exec.CommandContext(ctx, "/usr/bin/tar", "-xzf", srcPath, "-C", dstDir)
	} else if strings.HasSuffix(lower, ".tar") {
		cmd = exec.CommandContext(ctx, "/usr/bin/tar", "-xf", srcPath, "-C", dstDir)
	} else {
		return fmt.Errorf("unsupported archive format: %s", srcPath)
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tar extract failed: %s (%w)", stderr.String(), err)
	}
	if onProgress != nil {
		onProgress(100, 100, "")
	}
	return nil
}
