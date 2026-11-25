package ui

import (
	"math"
	"testing"
	"time"

	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/egoist/mygo/ui"
)

func TestColumnMinTotalWidth(t *testing.T) {
	coord := createTestCoordinator(t)
	coord.HideColCreateTime = false
	coord.HideColModTime = false
	coord.HideColSize = false
	coord.HideColKind = false
	coord.ColWidthCreateTime = 132
	coord.ColWidthModTime = 132
	coord.ColWidthSize = 82
	coord.ColWidthKind = 100
	coord.NameColManual = false
	coord.ColWidthName = 220

	// 16 (horizontal padding) + 160 (default name min) + 132 + 132 + 82 + 100 + 4*8 (inter-column gutters)
	wantAuto := float32(16 + 160 + 132 + 132 + 82 + 100 + 4*8)
	if got := columnMinTotalWidth(coord); got != wantAuto {
		t.Fatalf("auto columnMinTotalWidth = %v, want %v", got, wantAuto)
	}

	// Enlarged manual Name width must be reflected in total scroll width.
	coord.NameColManual = true
	coord.ColWidthName = 420
	wantManual := float32(16 + 420 + 132 + 132 + 82 + 100 + 4*8)
	if got := columnMinTotalWidth(coord); got != wantManual {
		t.Fatalf("manual columnMinTotalWidth = %v, want %v", got, wantManual)
	}

	// Hiding all metadata columns leaves 0 inter-column gutters.
	coord.NameColManual = false
	coord.HideColCreateTime = true
	coord.HideColModTime = true
	coord.HideColSize = true
	coord.HideColKind = true
	wantOnlyName := float32(16 + 160)
	if got := columnMinTotalWidth(coord); got != wantOnlyName {
		t.Fatalf("only-name columnMinTotalWidth = %v, want %v", got, wantOnlyName)
	}
}

func TestFileListLayout_ResponsiveGeometry(t *testing.T) {
	now := time.Now()
	createT := now.AddDate(-1, -2, -3).Truncate(time.Minute)
	modT := now.AddDate(0, -1, -5).Truncate(time.Minute)
	sample := domain.FileInfo{
		Name:       "CloverGo-Installer-v2.0.dmg",
		Path:       "/tmp/CloverGo-Installer-v2.0.dmg",
		Size:       38700000, // ~36.9 MB
		CreateTime: createT,
		ModTime:    modT,
		Kind:       "DMG 磁盘映像",
	}

	createStr := domain.FormatModTime(sample.CreateTime, now)
	modStr := domain.FormatModTime(sample.ModTime, now)
	sizeStr := domain.FormatSize(sample.Size)

	widths := []struct {
		name          string
		viewportW     int
		nameManual    bool
		colWidthName  float32
		expectNoVoid  bool
		expectHScroll bool
	}{
		{name: "narrow_pane_inside_840px_window", viewportW: 480, nameManual: false, colWidthName: 220, expectNoVoid: false, expectHScroll: true},
		{name: "narrow_840px_manual_wide_name", viewportW: 840, nameManual: true, colWidthName: 520, expectNoVoid: false, expectHScroll: true},
		{name: "narrow_840px_auto", viewportW: 840, nameManual: false, colWidthName: 220, expectNoVoid: true, expectHScroll: false},
		{name: "medium_1140px_auto", viewportW: 1140, nameManual: false, colWidthName: 220, expectNoVoid: true, expectHScroll: false},
		{name: "wide_1600px_auto", viewportW: 1600, nameManual: false, colWidthName: 220, expectNoVoid: true, expectHScroll: false},
		{name: "wide_1600px_manual_small_name_no_void", viewportW: 1600, nameManual: true, colWidthName: 220, expectNoVoid: true, expectHScroll: false},
	}

	for _, tc := range widths {
		t.Run(tc.name, func(t *testing.T) {
			coord := createTestCoordinator(t)
			coord.HideColCreateTime = false
			coord.HideColModTime = false
			coord.HideColSize = false
			coord.HideColKind = false
			coord.ColWidthCreateTime = 132
			coord.ColWidthModTime = 132
			coord.ColWidthSize = 82
			coord.ColWidthKind = 100
			coord.NameColManual = tc.nameManual
			coord.ColWidthName = tc.colWidthName

			pane := coord.Tabs.ActiveTab().ActivePane()
			pane.DisplayEntries = []domain.FileInfo{sample}

			tt := ui.NewTester(func(c *ui.Context) {
				FileListViewForPane(c, coord, pane)
			}, tc.viewportW, 500)
			tt.Frame()

			createRect, ok := tt.Find(createStr)
			if !ok {
				t.Fatalf("missing create time cell %q", createStr)
			}
			modRect, ok := tt.Find(modStr)
			if !ok {
				t.Fatalf("missing mod time cell %q", modStr)
			}
			sizeRect, ok := tt.Find(sizeStr)
			if !ok {
				t.Fatalf("missing size cell %q", sizeStr)
			}
			kindRect, ok := tt.Find(sample.Kind)
			if !ok {
				t.Fatalf("missing kind cell %q", sample.Kind)
			}

			// 1. Metadata cells must never overlap and must preserve >= 8px gutter separation.
			if createRect.X+createRect.W > modRect.X {
				t.Errorf("createTime (%+v) overlaps modTime (%+v)", createRect, modRect)
			}
			if modRect.X+modRect.W > sizeRect.X {
				t.Errorf("modTime (%+v) overlaps size (%+v)", modRect, sizeRect)
			}
			if sizeRect.X+sizeRect.W > kindRect.X {
				t.Errorf("size (%+v) overlaps kind (%+v)", sizeRect, kindRect)
			}

			// 2. Fixed metadata columns must not shrink below their configured width.
			// Note: tt.Find clips rects to the visible viewport when horizontally scrolled,
			// so verify column stride via X deltas (width + 8px gutter) across all viewports,
			// and exact visible widths when unclipped.
			if got := modRect.X - createRect.X; math.Abs(float64(got-(coord.ColWidthCreateTime+8))) > 1.0 {
				t.Errorf("createTime stride = %.1f, want %.1f", got, coord.ColWidthCreateTime+8)
			}
			if got := sizeRect.X - modRect.X; math.Abs(float64(got-(coord.ColWidthModTime+8))) > 1.0 {
				t.Errorf("modTime stride = %.1f, want %.1f", got, coord.ColWidthModTime+8)
			}
			if got := kindRect.X - sizeRect.X; math.Abs(float64(got-(coord.ColWidthSize+8))) > 1.0 {
				t.Errorf("size stride = %.1f, want %.1f", got, coord.ColWidthSize+8)
			}

			// 3. When viewport is wider than minTotalW, rightmost column sits flush at right edge (no empty void)
			// and all metadata widths are fully visible unclipped.
			if tc.expectNoVoid {
				if math.Abs(float64(modRect.W-coord.ColWidthModTime)) > 1.0 {
					t.Errorf("modTime width = %.1f, want %.1f (no shrink)", modRect.W, coord.ColWidthModTime)
				}
				if math.Abs(float64(sizeRect.W-coord.ColWidthSize)) > 1.0 {
					t.Errorf("size width = %.1f, want %.1f (no shrink)", sizeRect.W, coord.ColWidthSize)
				}
				if math.Abs(float64(kindRect.W-coord.ColWidthKind)) > 1.0 {
					t.Errorf("kind width = %.1f, want %.1f (no shrink)", kindRect.W, coord.ColWidthKind)
				}
				kindRight := kindRect.X + kindRect.W
				wantRight := float32(tc.viewportW) - 8 // row Padding(0, 8)
				if math.Abs(float64(kindRight-wantRight)) > 2.0 {
					t.Errorf("right-side void detected: kind.Right=%.1f, want ~%.1f (viewport=%d)", kindRight, wantRight, tc.viewportW)
				}
				// Verify header "大小" is right-aligned inside the Size column (its right edge matches sizeRect.Right - 4px padding).
				if sizeHdr, ok := tt.Find("大小"); ok {
					hdrRight := sizeHdr.X + sizeHdr.W
					cellInnerRight := sizeRect.X + sizeRect.W - 4
					if math.Abs(float64(hdrRight-cellInnerRight)) > 2.0 {
						t.Errorf("大小 header not right-aligned with size cell: hdrRight=%.1f, cellInnerRight=%.1f", hdrRight, cellInnerRight)
					}
				}
			}

			// 4. When viewport is narrower than minTotalW, row extends cleanly to minTotalW for horizontal scroll.
			if tc.expectHScroll {
				minTotalW := columnMinTotalWidth(coord)
				wantKindX := minTotalW - 8 - coord.ColWidthKind
				if math.Abs(float64(kindRect.X-wantKindX)) > 2.0 {
					t.Errorf("horizontal scroll layout mismatch: kind.X=%.1f, want ~%.1f (minTotalW=%.1f)", kindRect.X, wantKindX, minTotalW)
				}
			}
		})
	}
}

func TestFileListLayout_NameDividerDragNoSnapJump(t *testing.T) {
	coord := createTestCoordinator(t)
	coord.HideColCreateTime = false
	coord.HideColModTime = false
	coord.HideColSize = false
	coord.HideColKind = false
	coord.ColWidthCreateTime = 132
	coord.ColWidthModTime = 132
	coord.ColWidthSize = 82
	coord.ColWidthKind = 100
	coord.NameColManual = false
	coord.ColWidthName = 220 // stale default

	pane := coord.Tabs.ActiveTab().ActivePane()
	pane.Sort.Field = domain.SortByName
	pane.Sort.Direction = domain.SortAsc
	pane.DisplayEntries = []domain.FileInfo{
		{Name: "README.md", Path: "/tmp/README.md", Size: 2048, ModTime: time.Now(), Kind: "Markdown 文档"},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		FileListViewForPane(c, coord, pane)
	}, 1200, 500)
	// Two frames ensure LayoutBounds() on the Name header is populated.
	tt.Frame()
	tt.Frame()

	createHdr, ok := tt.Find("创建时间")
	if !ok {
		t.Fatalf("missing 创建时间 header; texts=%v", tt.Texts())
	}
	// The 8px divider between 名称 and 创建时间 sits immediately to the left of 创建时间 header button.
	// Note: 创建时间 button has Padding(2, 4), so the text starts 4px inside the button,
	// meaning the divider center is ~8px left of the text rect's X.
	divX := createHdr.X - 8
	divY := createHdr.Y + createHdr.H/2

	// Expected actual Name column width at 1200px viewport:
	// 1200 - 16(pad) - (132+132+82+100) - 4*8(dividers) = 706px.
	tt.Press(divX, divY)
	tt.Move(divX+24, divY)
	tt.Release(divX+24, divY)

	if !coord.NameColManual {
		t.Fatalf("expected NameColManual=true after dragging name divider")
	}
	// Must NOT snap-jump down near 220+24=244; it should stay near 706+24=730.
	if coord.ColWidthName < 650 {
		t.Fatalf("Name column snap-jumped to %.1f (expected ~730 seeded from actual rendered width)", coord.ColWidthName)
	}
}
