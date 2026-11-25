package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bighaidao/clover-go/internal/config"
	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/bighaidao/clover-go/internal/fs"
	"github.com/bighaidao/clover-go/internal/icon"
	"github.com/bighaidao/clover-go/internal/macos"
	"github.com/egoist/mygo"
)

func setupTestCoordinator(t *testing.T) (*Coordinator, string) {
	tempDir := t.TempDir()
	prefsFile := filepath.Join(tempDir, "prefs.json")
	spacesFile := filepath.Join(tempDir, "spaces.json")
	thumbsDir := filepath.Join(tempDir, "thumbs")

	prefs, err := config.NewPrefsManager(prefsFile)
	if err != nil {
		t.Fatalf("NewPrefsManager: %v", err)
	}
	spaces, err := config.NewWorkspaceManager(spacesFile)
	if err != nil {
		t.Fatalf("NewWorkspaceManager: %v", err)
	}
	pipeline := icon.NewPipeline(thumbsDir)

	coord := NewCoordinator(tempDir, prefs, spaces, pipeline, func(f func()) {
		f()
	})
	return coord, tempDir
}

func TestCoordinator_SelectedItems(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	file1 := filepath.Join(tempDir, "a.txt")
	file2 := filepath.Join(tempDir, "b.txt")
	_ = os.WriteFile(file1, []byte("1"), 0644)
	_ = os.WriteFile(file2, []byte("2"), 0644)

	tab := coord.Tabs.ActiveTab()
	pane := tab.Left()
	pane.DisplayEntries = []domain.FileInfo{
		{Name: "a.txt", Path: file1},
		{Name: "b.txt", Path: file2},
	}

	// 1. Single selection fallback
	pane.SelectedIdx = 0
	items := coord.SelectedItems(pane)
	if len(items) != 1 || items[0].Path != file1 {
		t.Errorf("expected single selected file1, got %v", items)
	}

	// 2. Multi-selection via Chosen
	pane.Chosen.Add(file1)
	pane.Chosen.Add(file2)
	items = coord.SelectedItems(pane)
	if len(items) != 2 {
		t.Errorf("expected 2 selected items, got %d", len(items))
	}
}

func TestCoordinator_ClipboardOperations(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	subDir := filepath.Join(tempDir, "dest")
	_ = os.Mkdir(subDir, 0755)

	srcFile := filepath.Join(tempDir, "copy_me.txt")
	_ = os.WriteFile(srcFile, []byte("hello"), 0644)

	tab := coord.Tabs.ActiveTab()
	pane := tab.Left()
	pane.DisplayEntries = []domain.FileInfo{
		{Name: "copy_me.txt", Path: srcFile},
	}
	pane.SelectedIdx = 0

	// 1. Copy
	coord.CopySelected(pane)
	if coord.Clipboard.Op != ClipCopy || len(coord.Clipboard.Paths) != 1 {
		t.Fatalf("CopySelected failed: %v", coord.Clipboard)
	}

	// 2. Paste into subDir
	pane.Path = subDir
	coord.Paste(pane)

	time.Sleep(50 * time.Millisecond)
	pastedFile := filepath.Join(subDir, "copy_me.txt")
	if _, err := os.Stat(pastedFile); err != nil {
		t.Errorf("pasted file not found at %s", pastedFile)
	}
}

func TestCoordinator_BatchRename(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	f1 := filepath.Join(tempDir, "img1.png")
	f2 := filepath.Join(tempDir, "img2.png")
	_ = os.WriteFile(f1, []byte("x"), 0644)
	_ = os.WriteFile(f2, []byte("y"), 0644)

	tab := coord.Tabs.ActiveTab()
	pane := tab.Left()
	pane.DisplayEntries = []domain.FileInfo{
		{Name: "img1.png", Path: f1},
		{Name: "img2.png", Path: f2},
	}
	pane.Chosen.Add(f1)
	pane.Chosen.Add(f2)

	coord.OpenBatchRename(pane)
	if !coord.ShowBatchRenameModal || len(coord.BatchRenameItems) != 2 {
		t.Fatalf("OpenBatchRename failed: %v", coord.ShowBatchRenameModal)
	}

	coord.BatchRenameBase = "vacation"
	coord.BatchRenameMode = domain.ModeSequential
	err := coord.ExecuteBatchRename()
	if err != nil {
		t.Fatalf("ExecuteBatchRename error: %v", err)
	}

	new1 := filepath.Join(tempDir, "vacation_01.png")
	new2 := filepath.Join(tempDir, "vacation_02.png")
	if _, err := os.Stat(new1); err != nil {
		t.Errorf("expected %s to exist", new1)
	}
	if _, err := os.Stat(new2); err != nil {
		t.Errorf("expected %s to exist", new2)
	}
}

func TestCoordinator_TagFilter(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	fRed := filepath.Join(tempDir, "red.txt")
	fNormal := filepath.Join(tempDir, "normal.txt")
	_ = os.WriteFile(fRed, []byte("r"), 0644)
	_ = os.WriteFile(fNormal, []byte("n"), 0644)

	_ = macos.SetFileTag(fRed, macos.TagRed)

	tab := coord.Tabs.ActiveTab()
	// ApplyFilter resolves tags against the FileInfo.ColorTags snapshot that
	// fs.ReadDirPage fills from xattr in its background loader; mirror that
	// real production data flow instead of relying on per-frame xattr reads.
	redTags, _, _ := macos.GetFileTags(fRed)
	tab.Entries = []domain.FileInfo{
		{Name: "red.txt", Path: fRed, ColorTags: redTags},
		{Name: "normal.txt", Path: fNormal},
	}

	coord.FilterTag = macos.TagRed
	coord.ApplyFilter(tab)

	if len(tab.DisplayEntries) != 1 || tab.DisplayEntries[0].Name != "red.txt" {
		t.Errorf("tag filter expected red.txt only, got %v", tab.DisplayEntries)
	}
}

func TestCoordinator_Bookmarks(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	testDir := filepath.Join(tempDir, "favorite_folder")
	_ = os.Mkdir(testDir, 0755)

	// 1. Initial state
	if coord.IsBookmarked(testDir) {
		t.Errorf("expected not bookmarked initially")
	}

	// 2. Add bookmark
	err := coord.AddBookmark(testDir, "我的项目")
	if err != nil {
		t.Fatalf("AddBookmark error: %v", err)
	}
	if !coord.IsBookmarked(testDir) {
		t.Errorf("expected bookmarked after adding")
	}

	// 3. Duplicate add should be idempotent
	_ = coord.AddBookmark(testDir, "我的项目")
	ws := coord.Workspaces.Get()
	count := 0
	for _, b := range ws.Bookmarks {
		if b.Path == testDir {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected exactly 1 bookmark entry, got %d", count)
	}

	// 4. Remove bookmark
	err = coord.RemoveBookmark(testDir)
	if err != nil {
		t.Fatalf("RemoveBookmark error: %v", err)
	}
	if coord.IsBookmarked(testDir) {
		t.Errorf("expected not bookmarked after removing")
	}
}

func TestCoordinator_DefaultSortAppliedOnStartup(t *testing.T) {
	coord, _ := setupTestCoordinator(t)
	defer coord.Close()

	tab := coord.Tabs.ActiveTab()
	if tab == nil {
		t.Fatalf("expected active tab")
	}
	pane := tab.Left()
	if pane.Sort.Field != domain.SortByCreateTime || pane.Sort.Direction != domain.SortDesc {
		t.Errorf("expected initial tab sort to be create_time/desc from prefs, got %v/%v", pane.Sort.Field, pane.Sort.Direction)
	}
}

func TestCoordinator_SetDefaultSortAndResort(t *testing.T) {
	coord, _ := setupTestCoordinator(t)
	defer coord.Close()

	pane := coord.Tabs.ActiveTab().Left()
	now := time.Now()
	pane.Entries = []domain.FileInfo{
		{Name: "b.txt", ModTime: now.Add(-10 * time.Minute)},
		{Name: "a.txt", ModTime: now},
	}
	coord.ApplyPaneFilter(pane)

	// Change default sort to mod_time desc (a.txt before b.txt)
	coord.SetDefaultSortAndResort(domain.SortByModTime, domain.SortDesc)
	if pane.Sort.Field != domain.SortByModTime || pane.Sort.Direction != domain.SortDesc {
		t.Errorf("pane sort not updated: %v/%v", pane.Sort.Field, pane.Sort.Direction)
	}
	if len(pane.DisplayEntries) != 2 || pane.DisplayEntries[0].Name != "a.txt" {
		t.Errorf("entries not resorted immediately: got %v", pane.DisplayEntries)
	}

	// Change default sort to name asc (a.txt before b.txt)
	coord.SetDefaultSortAndResort(domain.SortByName, domain.SortAsc)
	if pane.DisplayEntries[0].Name != "a.txt" {
		t.Errorf("expected a.txt first for name/asc: got %v", pane.DisplayEntries)
	}
}

func TestFilenameStemRunes(t *testing.T) {
	cases := []struct {
		name  string
		isDir bool
		want  int
	}{
		{"报告_v1.docx", false, 5},
		{"archive.tar.gz", false, 11},
		{".gitignore", false, 10},
		{"my.folder", true, 9},
		{"noext", false, 5},
	}
	for _, tc := range cases {
		if got := FilenameStemRunes(tc.name, tc.isDir); got != tc.want {
			t.Errorf("FilenameStemRunes(%q, dir=%v) = %d, want %d", tc.name, tc.isDir, got, tc.want)
		}
	}
}

func TestToggleColumnVisible(t *testing.T) {
	coord, _ := setupTestCoordinator(t)
	defer coord.Close()

	if coord.HideColSize {
		t.Fatalf("expected the size column visible by default")
	}

	coord.ToggleColumnVisible("size")
	if !coord.HideColSize {
		t.Errorf("expected the size column hidden after toggle")
	}
	if !coord.Prefs.Get().HideColSize {
		t.Errorf("expected the visibility to be persisted")
	}

	coord.ToggleColumnVisible("size")
	if coord.HideColSize {
		t.Errorf("expected the size column visible after a second toggle")
	}

	coord.HideColCreateTime = true
	coord.ColWidthName = 400
	coord.NameColManual = true
	coord.ResetAllColumns()
	if coord.HideColCreateTime || coord.HideColModTime || coord.HideColSize || coord.HideColKind {
		t.Errorf("expected every column visible after ResetAllColumns")
	}
	if coord.ColWidthName != 220 || coord.ColWidthCreateTime != 132 || coord.ColWidthModTime != 132 || coord.ColWidthSize != 82 || coord.ColWidthKind != 100 || coord.NameColManual {
		t.Errorf("expected default widths after ResetAllColumns, got %v/%v/%v/%v/%v/manual=%v",
			coord.ColWidthName, coord.ColWidthCreateTime, coord.ColWidthModTime, coord.ColWidthSize, coord.ColWidthKind, coord.NameColManual)
	}
}

func TestCoordinator_ColWidthsUpdateAndReset(t *testing.T) {
	coord, _ := setupTestCoordinator(t)
	defer coord.Close()

	// Initial default
	if coord.ColWidthName != 220 {
		t.Errorf("expected ColWidthName=220, got %v", coord.ColWidthName)
	}

	// Update by +50
	coord.UpdateColWidth("name", 50)
	if coord.ColWidthName != 270 {
		t.Errorf("expected ColWidthName=270, got %v", coord.ColWidthName)
	}

	// Update below min clamp (80)
	coord.UpdateColWidth("name", -500)
	if coord.ColWidthName != 80 {
		t.Errorf("expected ColWidthName=80 clamped, got %v", coord.ColWidthName)
	}

	// Reset to default
	coord.ResetColWidth("name")
	if coord.ColWidthName != 220 {
		t.Errorf("expected ColWidthName=220 after reset, got %v", coord.ColWidthName)
	}
}

// TestCoordinator_ReloadCurrentTab 验证手动刷新（刷新按钮 / ⌘R）即使在搜索
// 模式下也会强制重读目录并退出搜索模式，而不是被静默忽略。
func TestCoordinator_ReloadCurrentTab(t *testing.T) {
	tempDir := t.TempDir()
	prefs, err := config.NewPrefsManager(filepath.Join(tempDir, "prefs.json"))
	if err != nil {
		t.Fatalf("NewPrefsManager: %v", err)
	}
	spaces, err := config.NewWorkspaceManager(filepath.Join(tempDir, "spaces.json"))
	if err != nil {
		t.Fatalf("NewWorkspaceManager: %v", err)
	}
	// 加载在后台 goroutine 完成，runOnMain 回填结果：用锁将两端串行化。
	var mu sync.Mutex
	coord := NewCoordinator(tempDir, prefs, spaces, nil, func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
	})
	defer coord.Close()

	if err := os.WriteFile(filepath.Join(tempDir, "real.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tab := coord.Tabs.ActiveTab()
	pane := tab.Left()
	// 模拟搜索模式下的 pane：列表内容不是真实目录。
	tab.IsSearchMode = true
	pane.IsSearchMode = true
	pane.Entries = nil
	pane.DisplayEntries = nil

	coord.ReloadCurrentTab()

	count, searchMode := 0, true
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count = len(pane.DisplayEntries)
		searchMode = tab.IsSearchMode || pane.IsSearchMode
		mu.Unlock()
		if count > 0 && !searchMode {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if count == 0 {
		t.Fatalf("expected directory entries after ReloadCurrentTab, got 0 (err %q)", pane.LoadErr)
	}
	if searchMode {
		t.Error("expected search mode to be left after ReloadCurrentTab")
	}
}

func TestCoordinator_TogglePreviewPersistenceAndLazyLoad(t *testing.T) {
	tempDir := t.TempDir()
	prefs, err := config.NewPrefsManager(filepath.Join(tempDir, "prefs.json"))
	if err != nil {
		t.Fatalf("NewPrefsManager: %v", err)
	}
	spaces, err := config.NewWorkspaceManager(filepath.Join(tempDir, "spaces.json"))
	if err != nil {
		t.Fatalf("NewWorkspaceManager: %v", err)
	}

	var mu sync.Mutex
	coord := NewCoordinator(tempDir, prefs, spaces, nil, func(f func()) {
		mu.Lock()
		defer mu.Unlock()
		f()
	})
	defer coord.Close()

	if !coord.ShowPreview {
		t.Fatalf("expected ShowPreview=true by default")
	}

	samplePath := filepath.Join(tempDir, "notes.txt")
	if err := os.WriteFile(samplePath, []byte("hello lazy preview"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := domain.FileInfo{
		Name:    "notes.txt",
		Path:    samplePath,
		Size:    18,
		ModTime: time.Now(),
	}
	pane := coord.Tabs.ActiveTab().ActivePane()
	pane.DisplayEntries = []domain.FileInfo{item}
	pane.SelectedIdx = 0

	// 1. Toggle off: persists false and skips background preview I/O.
	coord.TogglePreview()
	if coord.ShowPreview {
		t.Fatalf("expected ShowPreview=false after TogglePreview")
	}
	if coord.Prefs.Get().ShowPreview {
		t.Errorf("expected ShowPreview=false persisted to prefs")
	}

	onDoneCalled := false
	coord.LoadPreview(item, func() {
		onDoneCalled = true
	})
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	hiddenPreview := coord.CurrentPreview
	mu.Unlock()
	if onDoneCalled {
		t.Errorf("expected LoadPreview to return early without invoking onDone when ShowPreview=false")
	}
	if hiddenPreview != nil {
		t.Errorf("expected CurrentPreview=nil when ShowPreview=false, got %+v", hiddenPreview)
	}

	// 2. Toggle back on: persists true and immediately triggers LoadPreview for active selection.
	coord.TogglePreview()
	if !coord.ShowPreview {
		t.Fatalf("expected ShowPreview=true after second TogglePreview")
	}
	if !coord.Prefs.Get().ShowPreview {
		t.Errorf("expected ShowPreview=true persisted to prefs")
	}

	deadline := time.Now().Add(2 * time.Second)
	var snippet string
	var previewPath string
	for time.Now().Before(deadline) {
		mu.Lock()
		if coord.CurrentPreview != nil {
			previewPath = coord.CurrentPreview.Path
			snippet = coord.CurrentPreview.Snippet
		}
		mu.Unlock()
		if previewPath == samplePath && snippet != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if previewPath != samplePath || snippet != "hello lazy preview" {
		t.Errorf("expected lazy preview to populate on TogglePreview(false->true), got path=%q snippet=%q", previewPath, snippet)
	}
}

func TestCoordinator_SidebarAndPreviewWidthClamps(t *testing.T) {
	tempDir := t.TempDir()
	prefsPath := filepath.Join(tempDir, "prefs.json")
	spacesPath := filepath.Join(tempDir, "spaces.json")

	prefs, err := config.NewPrefsManager(prefsPath)
	if err != nil {
		t.Fatalf("NewPrefsManager: %v", err)
	}
	spaces, err := config.NewWorkspaceManager(spacesPath)
	if err != nil {
		t.Fatalf("NewWorkspaceManager: %v", err)
	}

	// 1. SidebarWidth 320px must be preserved (previously rejected >300 and reset to 155).
	p := prefs.Get()
	p.SidebarWidth = 320
	p.PreviewWidth = 480
	if err := prefs.Save(p); err != nil {
		t.Fatalf("Save prefs: %v", err)
	}
	coord := NewCoordinator(tempDir, prefs, spaces, nil, func(f func()) { f() })
	defer coord.Close()
	if coord.SidebarWidth != 320 {
		t.Errorf("expected SidebarWidth=320 preserved, got %v", coord.SidebarWidth)
	}
	if coord.PreviewWidth != 480 {
		t.Errorf("expected PreviewWidth=480 preserved, got %v", coord.PreviewWidth)
	}

	// 2. Out-of-bounds values clamp into 120..320 and 220..480.
	p.SidebarWidth = 450
	p.PreviewWidth = 180
	if err := prefs.Save(p); err != nil {
		t.Fatalf("Save out-of-bounds prefs: %v", err)
	}
	coord2 := NewCoordinator(tempDir, prefs, spaces, nil, func(f func()) { f() })
	defer coord2.Close()
	if coord2.SidebarWidth != 320 {
		t.Errorf("expected SidebarWidth clamped to 320, got %v", coord2.SidebarWidth)
	}
	if coord2.PreviewWidth != 220 {
		t.Errorf("expected PreviewWidth clamped to 220, got %v", coord2.PreviewWidth)
	}

	// 3. Drag resize clamps PreviewWidth to 220..480.
	coord2.UpdatePreviewWidthInMemory(500)
	if coord2.PreviewWidth != 220 {
		t.Errorf("expected drag min clamp 220, got %v", coord2.PreviewWidth)
	}
	coord2.UpdatePreviewWidthInMemory(-500)
	if coord2.PreviewWidth != 480 {
		t.Errorf("expected drag max clamp 480, got %v", coord2.PreviewWidth)
	}
	coord2.CancelPreviewDrag()
}

func TestWindowRegistry_SaveSessionBeforeQuitAndLastWindowClose(t *testing.T) {
	tempDir := t.TempDir()
	sessionFile := filepath.Join(tempDir, "session.json")

	coord1, dir1 := setupTestCoordinator(t)
	defer coord1.Close()
	sub1 := filepath.Join(dir1, "sub1")
	_ = os.Mkdir(sub1, 0o755)
	coord1.Tabs.NewTab(sub1)

	coord2, dir2 := setupTestCoordinator(t)
	defer coord2.Close()

	// Scenario A: App quit snapshots all open windows before Unregister runs.
	reg := NewWindowRegistry(sessionFile, nil)
	reg.Register("main", nil, coord1)
	reg.Register("win2", nil, coord2)

	if err := reg.SaveSessionBeforeQuit(); err != nil {
		t.Fatalf("SaveSessionBeforeQuit: %v", err)
	}
	reg.Unregister("main")
	reg.Unregister("win2")

	data, err := reg.LoadSession()
	if err != nil {
		t.Fatalf("LoadSession after quit: %v", err)
	}
	if len(data.Windows) != 2 {
		t.Fatalf("expected 2 windows preserved in session after quit, got %d (%+v)", len(data.Windows), data.Windows)
	}

	// Scenario B: Closing the last window without quit saves BEFORE deleting the window.
	sessionFile2 := filepath.Join(tempDir, "session2.json")
	reg2 := NewWindowRegistry(sessionFile2, nil)
	reg2.Register("main", nil, coord1)
	reg2.Unregister("main")

	if reg2.Count() != 0 {
		t.Errorf("expected 0 windows after Unregister, got %d", reg2.Count())
	}
	data2, err := reg2.LoadSession()
	if err != nil {
		t.Fatalf("LoadSession after last window close: %v", err)
	}
	if len(data2.Windows) != 1 || len(data2.Windows[0].Tabs) != 2 || data2.Windows[0].Tabs[1] != sub1 {
		t.Errorf("expected last window tabs preserved instead of empty slice, got %+v", data2.Windows)
	}
	_ = dir2
}

func TestWindowRegistry_DetachedWindowLifecycleAndZeroWindowQuit(t *testing.T) {
	tempDir := t.TempDir()
	sessionFile := filepath.Join(tempDir, "session.json")

	mainCoord, dir1 := setupTestCoordinator(t)
	defer mainCoord.Close()
	sub1 := filepath.Join(dir1, "sub1")
	_ = os.Mkdir(sub1, 0o755)
	mainCoord.Tabs.NewTab(sub1)

	var detachedIDs []string
	var detachedCoords []*Coordinator
	var reg *WindowRegistry
	reg = NewWindowRegistry(sessionFile, func(tab *TabState, _ *mygo.Point) {
		id := reg.NextDetachedID()
		c, _ := setupTestCoordinator(t)
		c.Tabs.ActiveTab().Path = tab.Path
		reg.Register(id, nil, c)
		c.OnDetach = func(tabIdx int) {
			reg.DetachTab(id, tabIdx, nil)
		}
		detachedIDs = append(detachedIDs, id)
		detachedCoords = append(detachedCoords, c)
	})

	reg.Register("main", nil, mainCoord)
	reg.DetachTab("main", 1, nil)

	if reg.Count() != 2 {
		t.Fatalf("expected 2 registered windows after detach, got %d", reg.Count())
	}
	if len(detachedIDs) != 1 || detachedIDs[0] != "detached-1" {
		t.Fatalf("expected detached-1 ID, got %v", detachedIDs)
	}

	// Recursive detach from detached-1 should also register detached-2.
	sub2 := filepath.Join(dir1, "sub2")
	_ = os.Mkdir(sub2, 0o755)
	detachedCoords[0].Tabs.NewTab(sub2)
	detachedCoords[0].OnDetach(1)
	if reg.Count() != 3 || len(detachedIDs) != 2 || detachedIDs[1] != "detached-2" {
		t.Fatalf("expected 3 windows with detached-2 after recursive detach, got count=%d ids=%v", reg.Count(), detachedIDs)
	}

	// Close main and detached-1, then close detached-2 (the last window).
	reg.Unregister("main")
	reg.Unregister("detached-1")
	detachedCoords[0].Close()
	reg.Unregister("detached-2")
	detachedCoords[1].Close()

	if reg.Count() != 0 {
		t.Fatalf("expected 0 windows after unregistering all, got %d", reg.Count())
	}

	// Quitting with 0 open windows must NOT overwrite the last-window session with empty Windows.
	if err := reg.SaveSessionBeforeQuit(); err != nil {
		t.Fatalf("SaveSessionBeforeQuit with 0 windows: %v", err)
	}

	data, err := reg.LoadSession()
	if err != nil {
		t.Fatalf("LoadSession after 0-window quit: %v", err)
	}
	if len(data.Windows) != 1 || data.Windows[0].WindowID != "detached-2" || len(data.Windows[0].Tabs) != 1 || data.Windows[0].Tabs[0] != sub2 {
		t.Errorf("expected last-window session preserved across 0-window quit, got %+v", data.Windows)
	}
}

func TestCoordinator_PasteArchiveVirtualPathPreservesClipCut(t *testing.T) {
	coord, tempDir := setupTestCoordinator(t)
	defer coord.Close()

	srcFile := filepath.Join(tempDir, "cut_me.txt")
	if err := os.WriteFile(srcFile, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}

	pane := coord.Tabs.ActiveTab().Left()
	pane.DisplayEntries = []domain.FileInfo{
		{Name: "cut_me.txt", Path: srcFile},
	}
	pane.SelectedIdx = 0

	coord.CutSelected(pane)
	if coord.Clipboard.Op != ClipCut || len(coord.Clipboard.Paths) != 1 {
		t.Fatalf("expected ClipCut clipboard staged, got %+v", coord.Clipboard)
	}

	// Navigate pane to an archive virtual path and attempt Paste.
	archiveVirtual := fs.FormatArchiveVirtualPath(filepath.Join(tempDir, "bundle.zip"), "")
	pane.Path = archiveVirtual
	coord.Paste(pane)

	if coord.ToastMessage == "" {
		t.Errorf("expected toast warning when pasting into archive virtual path")
	}
	if coord.Clipboard.Op != ClipCut || len(coord.Clipboard.Paths) != 1 || coord.Clipboard.Paths[0] != srcFile {
		t.Errorf("expected ClipCut clipboard preserved after rejected archive paste, got %+v", coord.Clipboard)
	}
	if _, err := os.Stat(srcFile); err != nil {
		t.Errorf("expected source file untouched after rejected archive paste: %v", err)
	}
}

func TestCoordinator_PreviewGenPreventsStaleStateAfterHideOrClose(t *testing.T) {
	tempDir := t.TempDir()
	prefs, err := config.NewPrefsManager(filepath.Join(tempDir, "prefs.json"))
	if err != nil {
		t.Fatalf("NewPrefsManager: %v", err)
	}
	spaces, err := config.NewWorkspaceManager(filepath.Join(tempDir, "spaces.json"))
	if err != nil {
		t.Fatalf("NewWorkspaceManager: %v", err)
	}

	// Gate runOnMain so we can deterministically invalidate preview while the
	// background LoadPreview goroutine is in flight.
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var mu sync.Mutex
	coord := NewCoordinator(tempDir, prefs, spaces, nil, func(f func()) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		mu.Lock()
		defer mu.Unlock()
		f()
	})
	defer coord.Close()

	samplePath := filepath.Join(tempDir, "doc.txt")
	if err := os.WriteFile(samplePath, []byte("stale preview payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	item := domain.FileInfo{
		Name:    "doc.txt",
		Path:    samplePath,
		Size:    21,
		ModTime: time.Now(),
	}

	onDoneCalled := false
	coord.LoadPreview(item, func() {
		onDoneCalled = true
	})

	// Wait until the background goroutine reaches runOnMain.
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for LoadPreview goroutine to reach runOnMain")
	}

	// Hide/clear preview resources before the queued callback executes.
	mu.Lock()
	coord.ClosePreviewResources()
	mu.Unlock()

	close(release)
	time.Sleep(30 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if onDoneCalled {
		t.Errorf("expected stale LoadPreview callback not to invoke onDone after ClosePreviewResources")
	}
	if coord.CurrentPreview != nil {
		t.Errorf("expected CurrentPreview to remain nil after ClosePreviewResources, got %+v", coord.CurrentPreview)
	}
}
