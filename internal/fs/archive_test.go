package fs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestCreateAndExtractZip(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Prepare source directory
	srcDir := filepath.Join(tempDir, "to_zip")
	_ = os.Mkdir(srcDir, 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "test.txt"), []byte("archive content"), 0644)

	zipFile := filepath.Join(tempDir, "archive.zip")

	// 2. Compress with ditto
	if err := CreateZip(srcDir, zipFile); err != nil {
		t.Fatalf("CreateZip failed: %v", err)
	}

	if _, err := os.Stat(zipFile); err != nil {
		t.Fatalf("zip file was not created: %v", err)
	}

	// 3. Extract with ditto
	extractDir := filepath.Join(tempDir, "extracted")
	if err := ExtractZip(zipFile, extractDir); err != nil {
		t.Fatalf("ExtractZip failed: %v", err)
	}

	extractedFile := filepath.Join(extractDir, "test.txt")
	content, err := os.ReadFile(extractedFile)
	if err != nil {
		t.Fatalf("read extracted file failed: %v", err)
	}
	if string(content) != "archive content" {
		t.Errorf("got %q, want 'archive content'", string(content))
	}
}

// TestCreateZipMulti_Regression: ditto overwrites an existing archive
// entirely, so compressing multiple items requires one multi-source call.
// The previous per-item loop into the same target silently kept only the
// last entry — this test guards that regression.
func TestCreateZipMulti_Regression(t *testing.T) {
	tempDir := t.TempDir()

	src1 := filepath.Join(tempDir, "one.txt")
	src2 := filepath.Join(tempDir, "two.txt")
	_ = os.WriteFile(src1, []byte("first"), 0644)
	_ = os.WriteFile(src2, []byte("second"), 0644)

	zipFile := filepath.Join(tempDir, "multi.zip")
	if err := CreateZipMulti([]string{src1, src2}, zipFile); err != nil {
		t.Fatalf("CreateZipMulti failed: %v", err)
	}

	extractDir := filepath.Join(tempDir, "out")
	if err := ExtractZip(zipFile, extractDir); err != nil {
		t.Fatalf("ExtractZip failed: %v", err)
	}

	for name, want := range map[string]string{"one.txt": "first", "two.txt": "second"} {
		got, err := os.ReadFile(filepath.Join(extractDir, name))
		if err != nil {
			t.Fatalf("extracted archive missing %s: %v", name, err)
		}
		if string(got) != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestIsArchiveFile_AllFormats(t *testing.T) {
	for _, name := range []string{"a.zip", "A.ZIP", "b.tar.gz", "c.tgz", "d.tar", "e.7z", "E.7Z"} {
		if !IsArchiveFile(name) {
			t.Errorf("IsArchiveFile(%q) = false, want true", name)
		}
	}
	if IsArchiveFile("notes.txt") {
		t.Errorf("IsArchiveFile(notes.txt) = true, want false")
	}
}

func TestCompress_WinClean_UTF8_NFD_To_NFC_And_RawBit11(t *testing.T) {
	tempDir := t.TempDir()
	nfdName := norm.NFD.String("测试文档_cafe\u0301.txt")
	nfcName := norm.NFC.String(nfdName)
	srcFile := filepath.Join(tempDir, nfdName)
	if err := os.WriteFile(srcFile, []byte("hello utf8"), 0644); err != nil {
		t.Fatal(err)
	}

	dstZip := filepath.Join(tempDir, "utf8.zip")
	if err := Compress(context.Background(), []string{srcFile}, dstZip, CompressOptions{
		Format: FormatZip,
		Mode:   ModeWinClean,
	}); err != nil {
		t.Fatalf("Compress failed: %v", err)
	}

	raw, err := os.ReadFile(dstZip)
	if err != nil {
		t.Fatal(err)
	}

	// Verify Local File Header (PK\x03\x04) general purpose bit flag has Bit 11 (0x0800).
	if len(raw) < 30 || !bytes.Equal(raw[:4], []byte{0x50, 0x4b, 0x03, 0x04}) {
		t.Fatalf("missing local file header signature")
	}
	localFlags := binary.LittleEndian.Uint16(raw[6:8])
	if localFlags&0x0800 == 0 {
		t.Errorf("local header flags = 0x%04x, want Bit 11 (0x0800) set", localFlags)
	}

	// Verify Central Directory Header (PK\x01\x02) also has Bit 11 (0x0800).
	cdIdx := bytes.Index(raw, []byte{0x50, 0x4b, 0x01, 0x02})
	if cdIdx < 0 || cdIdx+10 > len(raw) {
		t.Fatalf("missing central directory header")
	}
	cdFlags := binary.LittleEndian.Uint16(raw[cdIdx+8 : cdIdx+10])
	if cdFlags&0x0800 == 0 {
		t.Errorf("central directory flags = 0x%04x, want Bit 11 (0x0800) set", cdFlags)
	}

	// Verify archive/zip reads NFC normalized filename.
	r, err := zip.OpenReader(dstZip)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(r.File))
	}
	if r.File[0].Name != nfcName {
		t.Errorf("entry name = %q, want NFC %q", r.File[0].Name, nfcName)
	}
	if r.File[0].Flags&0x0800 == 0 {
		t.Errorf("zip.File.Flags missing Bit 11: 0x%04x", r.File[0].Flags)
	}
}

func TestCompress_WinClean_FiltersMacOSJunk(t *testing.T) {
	tempDir := t.TempDir()
	srcDir := filepath.Join(tempDir, "bundle")
	_ = os.MkdirAll(filepath.Join(srcDir, "__MACOSX"), 0755)
	_ = os.MkdirAll(filepath.Join(srcDir, ".Spotlight-V100"), 0755)
	_ = os.MkdirAll(filepath.Join(srcDir, ".Trashes"), 0755)
	_ = os.MkdirAll(filepath.Join(srcDir, ".fseventsd"), 0755)
	_ = os.WriteFile(filepath.Join(srcDir, ".DS_Store"), []byte("junk"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, ".localized"), []byte("junk"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "._secret.txt"), []byte("appledouble"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "__MACOSX", "._foo"), []byte("junk"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, ".Spotlight-V100", "idx"), []byte("junk"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "real.txt"), []byte("clean data"), 0644)

	dstZip := filepath.Join(tempDir, "clean.zip")
	if err := Compress(context.Background(), []string{srcDir}, dstZip, CompressOptions{
		Format:     FormatZip,
		Mode:       ModeWinClean,
		KeepTopDir: true,
	}); err != nil {
		t.Fatalf("Compress failed: %v", err)
	}

	r, err := zip.OpenReader(dstZip)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		if strings.Contains(f.Name, ".DS_Store") ||
			strings.Contains(f.Name, "__MACOSX") ||
			strings.Contains(f.Name, "._") ||
			strings.Contains(f.Name, ".localized") ||
			strings.Contains(f.Name, ".Spotlight-V100") ||
			strings.Contains(f.Name, ".Trashes") ||
			strings.Contains(f.Name, ".fseventsd") {
			t.Errorf("unexpected macOS junk entry in zip: %s", f.Name)
		}
	}
	if len(names) != 2 || names[0] != "bundle/" || names[1] != "bundle/real.txt" {
		t.Errorf("unexpected zip entries: %v", names)
	}
}

func TestCompress_KeepTopDir_And_DirEntryStore(t *testing.T) {
	tempDir := t.TempDir()
	srcDir := filepath.Join(tempDir, "project")
	_ = os.MkdirAll(filepath.Join(srcDir, "empty"), 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main"), 0600)

	dstZip := filepath.Join(tempDir, "project.zip")
	if err := Compress(context.Background(), []string{srcDir}, dstZip, CompressOptions{
		Format:     FormatZip,
		Mode:       ModeWinClean,
		KeepTopDir: true,
	}); err != nil {
		t.Fatalf("Compress failed: %v", err)
	}

	r, err := zip.OpenReader(dstZip)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	seen := map[string]*zip.File{}
	for _, f := range r.File {
		seen[f.Name] = f
	}
	for _, dirName := range []string{"project/", "project/empty/"} {
		f, ok := seen[dirName]
		if !ok {
			t.Fatalf("missing directory entry %q", dirName)
		}
		if f.Method != zip.Store {
			t.Errorf("dir %q method = %d, want Store (%d)", dirName, f.Method, zip.Store)
		}
		if f.Mode().Perm() != 0755 {
			t.Errorf("dir %q perm = %o, want 0755", dirName, f.Mode().Perm())
		}
	}
	mf, ok := seen["project/main.go"]
	if !ok {
		t.Fatalf("missing file entry project/main.go")
	}
	if mf.Mode().Perm() != 0644 {
		t.Errorf("file perm = %o, want 0644", mf.Mode().Perm())
	}
}

func TestCompress_Cancel_CleansUpTempFile(t *testing.T) {
	tempDir := t.TempDir()
	bigFile := filepath.Join(tempDir, "big.bin")
	data := bytes.Repeat([]byte("A"), 2*1024*1024)
	if err := os.WriteFile(bigFile, data, 0644); err != nil {
		t.Fatal(err)
	}

	dstDir := filepath.Join(tempDir, "out")
	_ = os.MkdirAll(dstDir, 0755)
	dstZip := filepath.Join(dstDir, "cancelled.zip")

	ctx, cancel := context.WithCancel(context.Background())
	err := Compress(ctx, []string{bigFile}, dstZip, CompressOptions{
		Format: FormatZip,
		Mode:   ModeWinClean,
		OnProgress: func(done, total int64, currentFile string) {
			if done > 0 {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, statErr := os.Stat(dstZip); !os.IsNotExist(statErr) {
		t.Errorf("cancelled destination zip should not exist")
	}
	entries, _ := os.ReadDir(dstDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".clover-") {
			t.Errorf("temp file leaked after cancel: %s", e.Name())
		}
	}
}

func TestCompress_TarGz_RoundTrip(t *testing.T) {
	tempDir := t.TempDir()
	srcDir := filepath.Join(tempDir, "tar_src")
	_ = os.MkdirAll(srcDir, 0755)
	_ = os.WriteFile(filepath.Join(srcDir, ".DS_Store"), []byte("junk"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("tarball payload"), 0644)

	dstTarGz := filepath.Join(tempDir, "out.tar.gz")
	if err := Compress(context.Background(), []string{srcDir}, dstTarGz, CompressOptions{
		Format:     FormatTarGz,
		Mode:       ModeWinClean,
		KeepTopDir: true,
	}); err != nil {
		t.Fatalf("Compress tar.gz failed: %v", err)
	}

	extractDir := filepath.Join(tempDir, "extracted")
	if err := ExtractArchiveWithContext(context.Background(), dstTarGz, extractDir, "", nil); err != nil {
		t.Fatalf("ExtractArchiveWithContext tar.gz failed: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(extractDir, "tar_src", "hello.txt"))
	if err != nil {
		t.Fatalf("missing extracted file: %v", err)
	}
	if string(got) != "tarball payload" {
		t.Errorf("got %q, want 'tarball payload'", string(got))
	}
	if _, err := os.Stat(filepath.Join(extractDir, "tar_src", ".DS_Store")); !os.IsNotExist(err) {
		t.Errorf(".DS_Store should have been filtered from tar.gz")
	}
}

func TestCompress_7z_RoundTrip_And_Encrypted(t *testing.T) {
	if _, ok := Has7z(); !ok {
		t.Skip("7zz/7z not installed on host")
	}
	tempDir := t.TempDir()
	srcDir := filepath.Join(tempDir, "seven_src")
	_ = os.MkdirAll(srcDir, 0755)
	_ = os.WriteFile(filepath.Join(srcDir, "secret.txt"), []byte("top secret 7z"), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, ".DS_Store"), []byte("junk"), 0644)

	dst7z := filepath.Join(tempDir, "out.7z")
	if err := Compress(context.Background(), []string{srcDir}, dst7z, CompressOptions{
		Format:     Format7z,
		Mode:       ModeWinClean,
		Level:      LevelFast,
		Password:   "pass1234",
		KeepTopDir: true,
	}); err != nil {
		t.Fatalf("Compress 7z failed: %v", err)
	}

	// Wrong/empty password must fail cleanly without hanging.
	badDir := filepath.Join(tempDir, "bad")
	if err := ExtractArchiveWithContext(context.Background(), dst7z, badDir, "", nil); err == nil {
		t.Fatalf("expected error extracting encrypted 7z without password")
	}

	// Correct password succeeds and preserves content without .DS_Store.
	okDir := filepath.Join(tempDir, "ok")
	if err := ExtractArchiveWithContext(context.Background(), dst7z, okDir, "pass1234", nil); err != nil {
		t.Fatalf("ExtractArchiveWithContext 7z failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(okDir, "seven_src", "secret.txt"))
	if err != nil {
		t.Fatalf("missing extracted 7z file: %v", err)
	}
	if string(got) != "top secret 7z" {
		t.Errorf("got %q, want 'top secret 7z'", string(got))
	}
	if _, err := os.Stat(filepath.Join(okDir, "seven_src", ".DS_Store")); !os.IsNotExist(err) {
		t.Errorf(".DS_Store should have been filtered from 7z")
	}
}
