package domain

import (
	"testing"
	"time"
)

func TestNaturalCompare(t *testing.T) {
	tests := []struct {
		s1       string
		s2       string
		expected int // <0, 0, >0
	}{
		{"file1", "file2", -1},
		{"file2", "file10", -1},
		{"file02", "file10", -1},
		{"file02", "file2", 0},
		{"file000", "file0", 0},
		{"file10", "file2", 1},
		{"item", "item", 0},
		{"A", "a", 0},
		{"a", "b", -1},
		{"b", "a", 1},
		{"version-1.9", "version-1.10", -1},
		{"", "", 0},
		{"", "a", -1},
		{"a", "", 1},
		{"abc", "abcd", -1},
		{"abcd", "abc", 1},
		{"第2章", "第10章", -1},
		{"第10章", "第2章", 1},
		{"文档A_1", "文档a_1", 0},
		{"Äpfel2", "äpfel10", -1},
		{"café10", "CAFÉ2", 1},
		{"img_001_v2.png", "img_1_v10.png", -1},
		{"123456789012345678901", "123456789012345678902", -1},
	}

	for _, tt := range tests {
		got := NaturalCompare(tt.s1, tt.s2)
		if (tt.expected < 0 && got >= 0) || (tt.expected > 0 && got <= 0) || (tt.expected == 0 && got != 0) {
			t.Errorf("NaturalCompare(%q, %q) = %d, expected sign %d", tt.s1, tt.s2, got, tt.expected)
		}
		// Verify antisymmetry: NaturalCompare(s2, s1) == -NaturalCompare(s1, s2).
		rev := NaturalCompare(tt.s2, tt.s1)
		if (got < 0 && rev <= 0) || (got > 0 && rev >= 0) || (got == 0 && rev != 0) {
			t.Errorf("antisymmetry failed: NaturalCompare(%q, %q)=%d, reverse=%d", tt.s1, tt.s2, got, rev)
		}
	}
}

func TestNaturalCompare_ZeroAllocs(t *testing.T) {
	pairs := [][2]string{
		{"file2.txt", "file10.txt"},
		{"version-1.9.2", "version-1.10.0"},
		{"第2章_报告.pdf", "第10章_报告.pdf"},
		{"Äpfel_002", "äpfel_10"},
	}
	allocs := testing.AllocsPerRun(1000, func() {
		for _, p := range pairs {
			_ = NaturalCompare(p[0], p[1])
		}
	})
	if allocs != 0 {
		t.Fatalf("NaturalCompare allocated %.2f allocs/run, want 0", allocs)
	}
}

func BenchmarkNaturalCompare(b *testing.B) {
	pairs := [][2]string{
		{"IMG_0042.JPG", "IMG_0105.JPG"},
		{"version-1.9.12-beta", "version-1.10.2-beta"},
		{"第2章_项目报告_2026.pdf", "第10章_项目报告_2026.pdf"},
		{"Report_Final_A.docx", "report_final_b.docx"},
	}
	b.ReportAllocs()
	b.ResetTimer()
	sink := 0
	for i := 0; i < b.N; i++ {
		p := pairs[i&3]
		sink += NaturalCompare(p[0], p[1])
	}
	if sink == 1<<62 {
		b.Fatal("unreachable")
	}
}

func TestSortFiles_NameAndDirsFirst(t *testing.T) {
	items := []FileInfo{
		{Name: "file-b.txt", IsDir: false},
		{Name: "dir-b", IsDir: true},
		{Name: "file-a.txt", IsDir: false},
		{Name: "dir-a", IsDir: true},
	}

	SortFiles(items, SortOptions{Field: SortByName, Direction: SortAsc})

	expected := []string{"dir-a", "dir-b", "file-a.txt", "file-b.txt"}
	for i, name := range expected {
		if items[i].Name != name {
			t.Errorf("Index %d: got %s, want %s", i, items[i].Name, name)
		}
	}
}

func TestSortFiles_ModTimeMixed(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	items := []FileInfo{
		{Name: "old_dir", IsDir: true, ModTime: t1},
		{Name: "newest_file", IsDir: false, ModTime: t3},
		{Name: "mid_dir", IsDir: true, ModTime: t2},
	}

	// ModTime desc (newest first). Finder mixes folders and files here!
	SortFiles(items, SortOptions{Field: SortByModTime, Direction: SortDesc})

	expected := []string{"newest_file", "mid_dir", "old_dir"}
	for i, name := range expected {
		if items[i].Name != name {
			t.Errorf("ModTime Desc: index %d got %s, want %s", i, items[i].Name, name)
		}
	}
}

func TestSortFiles_CreateTimeMixed(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	items := []FileInfo{
		{Name: "old_dir", IsDir: true, CreateTime: t1},
		{Name: "newest_file", IsDir: false, CreateTime: t3},
		{Name: "mid_dir", IsDir: true, CreateTime: t2},
	}

	// CreateTime desc (newest first). Finder mixes folders and files here!
	SortFiles(items, SortOptions{Field: SortByCreateTime, Direction: SortDesc})

	expected := []string{"newest_file", "mid_dir", "old_dir"}
	for i, name := range expected {
		if items[i].Name != name {
			t.Errorf("CreateTime Desc: index %d got %s, want %s", i, items[i].Name, name)
		}
	}
}

func TestSortFiles_CreateTimeZeroFallsBackToModTime(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)

	// Archive VFS entries carry no CreateTime; they must not be treated as
	// the oldest possible time but fall back to their ModTime.
	items := []FileInfo{
		{Name: "vfs_oldest", ModTime: t1}, // CreateTime zero
		{Name: "newest", CreateTime: t3},
		{Name: "mid", CreateTime: t2},
	}

	SortFiles(items, SortOptions{Field: SortByCreateTime, Direction: SortAsc})

	expected := []string{"vfs_oldest", "mid", "newest"}
	for i, name := range expected {
		if items[i].Name != name {
			t.Errorf("CreateTime Asc fallback: index %d got %s, want %s", i, items[i].Name, name)
		}
	}
}

func TestSortFiles_Size(t *testing.T) {
	items := []FileInfo{
		{Name: "big_file.iso", IsDir: false, Size: 1000},
		{Name: "small_dir", IsDir: true, Size: 0},
		{Name: "small_file.txt", IsDir: false, Size: 10},
	}

	// Folders first, then size asc
	SortFiles(items, SortOptions{Field: SortBySize, Direction: SortAsc})

	if items[0].Name != "small_dir" {
		t.Errorf("expected small_dir first, got %s", items[0].Name)
	}
	if items[1].Name != "small_file.txt" {
		t.Errorf("expected small_file.txt second, got %s", items[1].Name)
	}
	if items[2].Name != "big_file.iso" {
		t.Errorf("expected big_file.iso third, got %s", items[2].Name)
	}
}
