package fs

import (
	"archive/tar"
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// isMacOSJunk reports whether a path segment or filename is macOS metadata
// that should be excluded in ModeWinClean archives.
func isMacOSJunk(name string) bool {
	if name == ".DS_Store" ||
		name == "__MACOSX" ||
		name == ".localized" ||
		name == ".Spotlight-V100" ||
		name == ".Trashes" ||
		name == ".fseventsd" {
		return true
	}
	return strings.HasPrefix(name, "._")
}

// hasMacOSJunkSegment reports whether any segment in a slash-separated
// relative path is macOS metadata.
func hasMacOSJunkSegment(relSlash string) bool {
	for _, seg := range strings.Split(relSlash, "/") {
		if seg != "" && isMacOSJunk(seg) {
			return true
		}
	}
	return false
}

// normalizeArchiveRelPath converts a relative path to NFC-normalized,
// slash-separated form, rejecting empty or traversal paths.
func normalizeArchiveRelPath(rel string) (string, bool) {
	slash := filepath.ToSlash(rel)
	slash = strings.TrimLeft(slash, "/")
	if slash == "" || slash == "." {
		return "", false
	}
	cleaned := path.Clean(slash)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return norm.NFC.String(cleaned), true
}

type archiveEntryTask struct {
	srcPath     string
	archivePath string
	isDir       bool
	size        int64
	info        os.FileInfo
}

// collectArchiveEntries walks srcPaths and builds the list of entries to write
// along with total byte size for progress reporting. Symlinks are skipped in
// ModeWinClean (and in general to avoid cycles/broken Windows placeholders).
func collectArchiveEntries(ctx context.Context, srcPaths []string, opts CompressOptions) ([]archiveEntryTask, int64, error) {
	var tasks []archiveEntryTask
	var totalBytes int64
	usedRoots := make(map[string]int)

	for _, rawSrc := range srcPaths {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		src := filepath.Clean(rawSrc)
		rootInfo, err := os.Lstat(src)
		if err != nil {
			return nil, 0, fmt.Errorf("source item not found: %w", err)
		}
		if rootInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}

		baseName := norm.NFC.String(filepath.Base(src))
		if opts.Mode == ModeWinClean && isMacOSJunk(baseName) {
			continue
		}

		// Single directory with KeepTopDir == false flattens its contents at root.
		flattenSingleDir := len(srcPaths) == 1 && rootInfo.IsDir() && !opts.KeepTopDir
		topPrefix := ""
		if !flattenSingleDir {
			topPrefix = uniqueTopName(baseName, usedRoots)
		}

		if !rootInfo.IsDir() {
			tasks = append(tasks, archiveEntryTask{
				srcPath:     src,
				archivePath: topPrefix,
				isDir:       false,
				size:        rootInfo.Size(),
				info:        rootInfo,
			})
			totalBytes += rootInfo.Size()
			continue
		}

		err = filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}

			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			if rel == "." {
				if topPrefix != "" {
					tasks = append(tasks, archiveEntryTask{
						srcPath:     p,
						archivePath: topPrefix,
						isDir:       true,
						info:        rootInfo,
					})
				}
				return nil
			}

			normRel, ok := normalizeArchiveRelPath(rel)
			if !ok {
				return nil
			}
			if opts.Mode == ModeWinClean && hasMacOSJunkSegment(normRel) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}

			archiveRel := normRel
			if topPrefix != "" {
				archiveRel = topPrefix + "/" + normRel
			}

			info, err := d.Info()
			if err != nil {
				return err
			}
			tasks = append(tasks, archiveEntryTask{
				srcPath:     p,
				archivePath: archiveRel,
				isDir:       d.IsDir(),
				size:        info.Size(),
				info:        info,
			})
			if !d.IsDir() {
				totalBytes += info.Size()
			}
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}

	return tasks, totalBytes, nil
}

func uniqueTopName(base string, used map[string]int) string {
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return fmt.Sprintf("%s %d%s", stem, count+1, ext)
}

// createCleanZip streams srcPaths directly into a Windows-compatible ZIP
// without creating temporary physical copies of source files.
func createCleanZip(ctx context.Context, srcPaths []string, dstZip string, opts CompressOptions) error {
	tasks, totalBytes, err := collectArchiveEntries(ctx, srcPaths, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstZip), 0755); err != nil {
		return fmt.Errorf("create zip destination dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(dstZip), ".clover-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp zip file: %w", err)
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmpFile)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flateLevelFor(opts.Level))
	})

	var doneBytes int64
	buf := make([]byte, 32*1024)

	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			_ = zw.Close()
			return err
		}

		hdr := &zip.FileHeader{
			Name:     task.archivePath,
			Modified: task.info.ModTime(),
		}
		if task.isDir {
			if !strings.HasSuffix(hdr.Name, "/") {
				hdr.Name += "/"
			}
			hdr.Method = zip.Store
			hdr.SetMode(os.ModeDir | 0755)
		} else {
			if opts.Level == LevelStore {
				hdr.Method = zip.Store
			} else {
				hdr.Method = zip.Deflate
			}
			hdr.SetMode(0644)
		}

		// Ensure UTF-8 EFS Bit 11 (0x800) is set for any non-ASCII entry name
		// so Windows Explorer decodes UTF-8 instead of local codepage (e.g. CP936).
		if !isASCII(hdr.Name) && utf8.ValidString(hdr.Name) {
			hdr.NonUTF8 = false
			hdr.Flags |= 0x800
		}

		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return fmt.Errorf("create zip header %q: %w", hdr.Name, err)
		}
		if task.isDir {
			if opts.OnProgress != nil {
				opts.OnProgress(doneBytes, totalBytes, task.archivePath)
			}
			continue
		}

		if err := copyFileWithContext(ctx, w, task.srcPath, buf, func(n int64) {
			doneBytes += n
			if opts.OnProgress != nil {
				opts.OnProgress(doneBytes, totalBytes, task.archivePath)
			}
		}); err != nil {
			_ = zw.Close()
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize zip central directory: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("sync zip file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close zip file: %w", err)
	}
	if err := os.Rename(tmpPath, dstZip); err != nil {
		return fmt.Errorf("rename zip file: %w", err)
	}
	committed = true
	if opts.OnProgress != nil {
		opts.OnProgress(totalBytes, totalBytes, "")
	}
	return nil
}

// createCleanTarGz streams srcPaths into a .tar.gz archive using the same
// filtering, NFC normalization, progress, cancellation and atomic rename logic.
func createCleanTarGz(ctx context.Context, srcPaths []string, dstPath string, opts CompressOptions) error {
	tasks, totalBytes, err := collectArchiveEntries(ctx, srcPaths, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return fmt.Errorf("create tar.gz destination dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(dstPath), ".clover-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp tar.gz file: %w", err)
	}
	tmpPath := tmpFile.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	gw, err := gzip.NewWriterLevel(tmpFile, flateLevelFor(opts.Level))
	if err != nil {
		return fmt.Errorf("init gzip writer: %w", err)
	}
	tw := tar.NewWriter(gw)

	var doneBytes int64
	buf := make([]byte, 32*1024)

	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}

		hdr := &tar.Header{
			Name:    task.archivePath,
			ModTime: task.info.ModTime(),
			Format:  tar.FormatPAX,
		}
		if task.isDir {
			if !strings.HasSuffix(hdr.Name, "/") {
				hdr.Name += "/"
			}
			hdr.Typeflag = tar.TypeDir
			hdr.Mode = 0755
		} else {
			hdr.Typeflag = tar.TypeReg
			hdr.Size = task.size
			hdr.Mode = 0644
		}

		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return fmt.Errorf("write tar header %q: %w", hdr.Name, err)
		}
		if task.isDir {
			if opts.OnProgress != nil {
				opts.OnProgress(doneBytes, totalBytes, task.archivePath)
			}
			continue
		}

		if err := copyFileWithContext(ctx, tw, task.srcPath, buf, func(n int64) {
			doneBytes += n
			if opts.OnProgress != nil {
				opts.OnProgress(doneBytes, totalBytes, task.archivePath)
			}
		}); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
	}

	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return fmt.Errorf("close tar writer: %w", err)
	}
	if err := gw.Close(); err != nil {
		return fmt.Errorf("close gzip writer: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("sync tar.gz file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close tar.gz file: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return fmt.Errorf("rename tar.gz file: %w", err)
	}
	committed = true
	if opts.OnProgress != nil {
		opts.OnProgress(totalBytes, totalBytes, "")
	}
	return nil
}

func copyFileWithContext(ctx context.Context, dst io.Writer, srcPath string, buf []byte, onChunk func(int64)) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open source %q: %w", srcPath, err)
	}
	defer f.Close()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
			if onChunk != nil {
				onChunk(int64(n))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	return nil
}

func flateLevelFor(level CompressLevel) int {
	switch level {
	case LevelStore:
		return flate.NoCompression
	case LevelFast:
		return flate.BestSpeed
	case LevelUltra:
		return flate.BestCompression
	default:
		return flate.DefaultCompression
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
