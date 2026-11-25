package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bighaidao/clover-go/internal/config"
	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/bighaidao/clover-go/internal/fs"
)

func setupMainQueueCoordinator(t *testing.T) (*Coordinator, string, chan func()) {
	t.Helper()
	tempDir := t.TempDir()
	prefsMgr, _ := config.NewPrefsManager(filepath.Join(tempDir, "prefs.json"))
	wsMgr, _ := config.NewWorkspaceManager(filepath.Join(tempDir, "spaces.json"))
	mainQ := make(chan func(), 128)
	coord := NewCoordinator(tempDir, prefsMgr, wsMgr, nil, func(f func()) {
		mainQ <- f
	})
	return coord, tempDir, mainQ
}

func drainUntil(t *testing.T, mainQ chan func(), timeout time.Duration, cond func() bool) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for !cond() {
		select {
		case fn := <-mainQ:
			fn()
		case <-timer.C:
			return
		}
	}
}

func TestDefaultArchiveName(t *testing.T) {
	single := []domain.FileInfo{{Name: "报告.docx"}}
	if got := defaultArchiveName(single, "/Users/test/Docs", fs.FormatZip); got != "报告.docx.zip" {
		t.Fatalf("single zip name = %q, want 报告.docx.zip", got)
	}

	multi := []domain.FileInfo{{Name: "a.txt"}, {Name: "b.txt"}}
	if got := defaultArchiveName(multi, "/Users/test/Projects", fs.Format7z); got != "Projects.7z" {
		t.Fatalf("multi 7z name = %q, want Projects.7z", got)
	}
	if got := defaultArchiveName(multi, "/", fs.FormatTarGz); got != "a.txt等2项.tar.gz" {
		t.Fatalf("root multi tar.gz name = %q, want a.txt等2项.tar.gz", got)
	}
}

func TestCompressModalLifecycleAndValidation(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	f1 := filepath.Join(tempDir, "hello.txt")
	if err := os.WriteFile(f1, []byte("hello world"), 0644); err != nil {
		t.Fatal(err)
	}

	pane := coord.Tabs.ActiveTab().Left()
	pane.DisplayEntries = []domain.FileInfo{{Name: "hello.txt", Path: f1}}
	pane.Chosen.Add(f1)

	coord.OpenCompressModal(pane)
	if !coord.ShowCompressModal {
		t.Fatalf("expected ShowCompressModal=true")
	}
	if coord.CompressOutputName != "hello.txt.zip" {
		t.Fatalf("unexpected default name: %q", coord.CompressOutputName)
	}

	coord.SetCompressFormat(fs.FormatTarGz)
	if coord.CompressOutputName != "hello.txt.tar.gz" {
		t.Fatalf("expected .tar.gz suffix after format switch, got %q", coord.CompressOutputName)
	}

	coord.CompressOutputName = "bad/name.tar.gz"
	coord.ExecuteCompressModal()
	if coord.CompressError == "" || !coord.ShowCompressModal {
		t.Fatalf("expected validation error for slash in filename, got err=%q show=%v", coord.CompressError, coord.ShowCompressModal)
	}

	coord.CompressPassword = "secret"
	coord.CloseCompressModal()
	if coord.ShowCompressModal || coord.CompressPassword != "" {
		t.Fatalf("CloseCompressModal must hide modal and clear password")
	}
}

func TestCompressAndExtractRoundTripWithToast(t *testing.T) {
	coord, tempDir, mainQ := setupMainQueueCoordinator(t)
	defer coord.Close()

	srcFile := filepath.Join(tempDir, "中文文档.txt")
	if err := os.WriteFile(srcFile, []byte("clover go archive test"), 0644); err != nil {
		t.Fatal(err)
	}

	pane := coord.Tabs.ActiveTab().Left()
	pane.Path = tempDir
	pane.DisplayEntries = []domain.FileInfo{{Name: "中文文档.txt", Path: srcFile}}
	pane.Chosen.Add(srcFile)

	coord.CompressSelectedQuick(pane, fs.FormatZip, fs.ModeWinClean)

	zipPath := filepath.Join(tempDir, "中文文档.txt.zip")
	drainUntil(t, mainQ, 5*time.Second, func() bool {
		return !coord.IsArchiveTaskRunning() && strings.Contains(coord.ToastMessage, "压缩完成")
	})
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatalf("expected zip at %s, err=%v, toast=%q", zipPath, err, coord.ToastMessage)
	}

	// Remove original and extract back.
	_ = os.Remove(srcFile)
	pane.Chosen.Clear()
	pane.DisplayEntries = []domain.FileInfo{{Name: "中文文档.txt.zip", Path: zipPath}}
	pane.Chosen.Add(zipPath)

	coord.ExtractSelected(pane)
	drainUntil(t, mainQ, 5*time.Second, func() bool {
		return !coord.IsArchiveTaskRunning() && strings.Contains(coord.ToastMessage, "解压完成")
	})
	got, err := os.ReadFile(srcFile)
	if err != nil || string(got) != "clover go archive test" {
		t.Fatalf("extracted file mismatch: data=%q err=%v toast=%q", string(got), err, coord.ToastMessage)
	}
}
