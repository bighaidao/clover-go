package icon

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mygo_ui "github.com/egoist/mygo/ui"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}
	return buf.Bytes()
}

// makeMinimalPNGHeader builds a valid PNG signature + IHDR chunk with arbitrary
// width/height so image.DecodeConfig parses the dimensions without allocating
// any pixel data on disk.
func makeMinimalPNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	// PNG signature
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	// IHDR chunk (length 13)
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // color type RGBA
	var lenBytes [4]byte
	binary.BigEndian.PutUint32(lenBytes[:], 13)
	buf.Write(lenBytes[:])
	buf.WriteString("IHDR")
	buf.Write(ihdr[:])
	crc := crc32.NewIEEE()
	crc.Write([]byte("IHDR"))
	crc.Write(ihdr[:])
	var crcBytes [4]byte
	binary.BigEndian.PutUint32(crcBytes[:], crc.Sum32())
	buf.Write(crcBytes[:])
	return buf.Bytes()
}

func TestComputeCacheKey(t *testing.T) {
	k1 := computeCacheKey("/test/path", 12345, 6789, 64)
	k2 := computeCacheKey("/test/path", 12345, 6789, 64)
	k3 := computeCacheKey("/test/path", 12345, 6789, 128)

	if k1 != k2 {
		t.Errorf("cache keys should be deterministic")
	}
	if k1 == k3 {
		t.Errorf("different sizes should produce different keys")
	}
}

func TestImageThumbGeneration(t *testing.T) {
	tempDir := t.TempDir()
	imgPath := filepath.Join(tempDir, "sample.png")
	if err := os.WriteFile(imgPath, makeTestPNG(t, 100, 50), 0644); err != nil {
		t.Fatalf("write test image: %v", err)
	}

	// Generate thumbnail scaled down to max 32px
	thumbData, err := generateImageThumb(imgPath, 32)
	if err != nil {
		t.Fatalf("generateImageThumb failed: %v", err)
	}

	decoded, _, err := image.Decode(bytes.NewReader(thumbData))
	if err != nil {
		t.Fatalf("decode thumb failed: %v", err)
	}

	if decoded.Bounds().Dx() > 32 || decoded.Bounds().Dy() > 32 {
		t.Errorf("thumbnail dimensions exceeded: %v", decoded.Bounds())
	}
}

func TestOversizedImageRejection(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Pixel count exceeds 64 MP cap (10000 x 10000 = 100 MP)
	hugeDimPath := filepath.Join(tempDir, "huge_dims.png")
	if err := os.WriteFile(hugeDimPath, makeMinimalPNGHeader(10000, 10000), 0644); err != nil {
		t.Fatalf("write huge dims header: %v", err)
	}
	if _, err := generateImageThumb(hugeDimPath, 128); err == nil {
		t.Fatalf("expected error for 100MP image, got nil")
	} else if !strings.Contains(err.Error(), "dimensions too large") {
		t.Errorf("unexpected error message for huge dimensions: %v", err)
	}

	// 2. File size exceeds 50 MB cap (sparse file via Truncate)
	hugeFilePath := filepath.Join(tempDir, "huge_file.png")
	f, err := os.Create(hugeFilePath)
	if err != nil {
		t.Fatalf("create huge file: %v", err)
	}
	if err := f.Truncate(maxDecodeFileSize + 1); err != nil {
		f.Close()
		t.Fatalf("truncate huge file: %v", err)
	}
	f.Close()

	if _, err := generateImageThumb(hugeFilePath, 128); err == nil {
		t.Fatalf("expected error for >50MB file, got nil")
	} else if !strings.Contains(err.Error(), "file too large") {
		t.Errorf("unexpected error message for huge file: %v", err)
	}
}

func TestPipelineLRU(t *testing.T) {
	tempDir := t.TempDir()
	pipeline := NewPipeline(tempDir)
	defer pipeline.Close()

	// Initial query misses
	bmp := pipeline.GetOrQueue("/fake/path.txt", 100, 200, 32, nil)
	if bmp != nil {
		t.Errorf("expected initial LRU miss (nil)")
	}

	time.Sleep(50 * time.Millisecond)
}

func TestStructKeyLRUHitAndZeroAllocs(t *testing.T) {
	p := newPipelineWithoutWorkers(t.TempDir())
	bmp := mygo_ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 32)))
	key := iconKey{path: "/tmp/photo.png", mtime: 1700000000, size: 4096, px: 64}

	p.mu.Lock()
	p.putLRU(key, bmp)
	p.mu.Unlock()

	got := p.GetOrQueue(key.path, key.mtime, key.size, key.px, nil)
	if got != bmp {
		t.Fatalf("expected LRU hit to return cached bitmap, got %v", got)
	}

	// Different px must miss.
	if miss := p.GetOrQueue(key.path, key.mtime, key.size, 128, nil); miss != nil {
		t.Fatalf("expected miss for different px, got %v", miss)
	}

	// Verify zero heap allocations on LRU cache hit.
	allocs := testing.AllocsPerRun(100, func() {
		if b := p.GetOrQueue(key.path, key.mtime, key.size, key.px, nil); b != bmp {
			t.Fatalf("unexpected miss during alloc check")
		}
	})
	if allocs != 0 {
		t.Errorf("expected 0 allocs on LRU hit, got %.1f", allocs)
	}
}

func TestLRUByteBudgetEviction(t *testing.T) {
	p := newPipelineWithoutWorkers(t.TempDir())
	// Each 64x64 RGBA bitmap is 64 * 64 * 4 = 16,384 bytes.
	// Budget allows at most 2 entries (32,768 bytes).
	p.maxLRUBytes = 32768
	p.maxLRUItems = 100

	k1 := iconKey{path: "/a.png", mtime: 1, size: 1, px: 64}
	k2 := iconKey{path: "/b.png", mtime: 1, size: 1, px: 64}
	k3 := iconKey{path: "/c.png", mtime: 1, size: 1, px: 64}

	b1 := mygo_ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	b2 := mygo_ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	b3 := mygo_ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))

	p.mu.Lock()
	p.putLRU(k1, b1)
	p.putLRU(k2, b2)
	if p.lruList.Len() != 2 || p.lruBytes != 32768 {
		t.Fatalf("expected 2 items / 32768 bytes, got %d / %d", p.lruList.Len(), p.lruBytes)
	}

	// Touch k1 so k2 becomes the oldest.
	p.lruList.MoveToFront(p.lru[k1])

	// Insert k3 -> should evict k2 to stay within 32768 bytes.
	p.putLRU(k3, b3)
	_, hasK1 := p.lru[k1]
	_, hasK2 := p.lru[k2]
	_, hasK3 := p.lru[k3]
	totalBytes := p.lruBytes
	totalLen := p.lruList.Len()
	p.mu.Unlock()

	if totalLen != 2 {
		t.Errorf("expected 2 items after eviction, got %d", totalLen)
	}
	if totalBytes > p.maxLRUBytes {
		t.Errorf("expected lruBytes <= %d, got %d", p.maxLRUBytes, totalBytes)
	}
	if !hasK1 || hasK2 || !hasK3 {
		t.Errorf("expected k2 evicted and k1,k3 retained; got k1=%v k2=%v k3=%v", hasK1, hasK2, hasK3)
	}
}

func TestDiskCacheReadHitWithoutRewriting(t *testing.T) {
	cacheDir := t.TempDir()
	p := newPipelineWithoutWorkers(cacheDir)
	p.runOnMain = func(fn func()) { fn() }

	// Point key to a non-existent original image so generateImageThumb would fail if called.
	key := iconKey{
		path:  filepath.Join(t.TempDir(), "missing_source.png"),
		mtime: 1700000123,
		size:  2048,
		px:    64,
	}
	cacheFile := p.diskCachePath(key)
	pngBytes := makeTestPNG(t, 32, 32)
	if err := os.WriteFile(cacheFile, pngBytes, 0644); err != nil {
		t.Fatalf("seed disk cache: %v", err)
	}

	// Set an older mtime on the cache file so any redundant os.WriteFile is immediately detectable.
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(cacheFile, past, past); err != nil {
		t.Fatalf("chtimes cache file: %v", err)
	}

	p.mu.Lock()
	p.inFlight[key] = true
	p.mu.Unlock()

	bmp := p.processLocal(iconTask{key: key})
	if bmp == nil {
		t.Fatalf("expected processLocal to hit disk cache and return decoded bitmap")
	}

	info, err := os.Stat(cacheFile)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if !info.ModTime().Equal(past) {
		t.Errorf("disk cache file was rewritten on cache hit: mtime changed from %v to %v", past, info.ModTime())
	}

	// Verify bitmap was placed into in-memory LRU.
	if got := p.GetOrQueue(key.path, key.mtime, key.size, key.px, nil); got != bmp {
		t.Errorf("expected cached bitmap in memory LRU after disk cache hit")
	}
}

func TestSubBatchFileIconAndCoalescedOnReady(t *testing.T) {
	p := newPipelineWithoutWorkers(t.TempDir())
	pngBytes := makeTestPNG(t, 16, 16)

	var mainCalls int
	var fileIconCallsPerMain []int
	var currentMainFileIcons int
	var onReadyCount atomic.Int32

	p.runOnMain = func(fn func()) {
		mainCalls++
		currentMainFileIcons = 0
		fn()
		if currentMainFileIcons > 0 {
			fileIconCallsPerMain = append(fileIconCallsPerMain, currentMainFileIcons)
		}
	}
	p.fileIcon = func(path string, px int) ([]byte, error) {
		currentMainFileIcons++
		return pngBytes, nil
	}

	const totalTasks = 30
	batch := make([]iconTask, totalTasks)
	for i := 0; i < totalTasks; i++ {
		k := iconKey{path: filepath.Join("/fake", "file"+string(rune('a'+i%26))+".txt"), mtime: int64(i), size: 100, px: 32}
		p.mu.Lock()
		p.inFlight[k] = true
		p.mu.Unlock()
		batch[i] = iconTask{
			key: k,
			onReady: func() {
				onReadyCount.Add(1)
			},
		}
	}

	p.processBatch(batch)

	// Expect 30 tasks chunked into [12, 12, 6].
	expectedChunks := []int{12, 12, 6}
	if len(fileIconCallsPerMain) != len(expectedChunks) {
		t.Fatalf("expected %d FileIcon chunks (%v), got %d (%v)", len(expectedChunks), expectedChunks, len(fileIconCallsPerMain), fileIconCallsPerMain)
	}
	for i, want := range expectedChunks {
		if fileIconCallsPerMain[i] != want {
			t.Errorf("chunk %d: expected %d FileIcon calls, got %d", i, want, fileIconCallsPerMain[i])
		}
	}

	// Expect onReady coalesced to once per chunk (3 total, not 30).
	if got := onReadyCount.Load(); got != int32(len(expectedChunks)) {
		t.Errorf("expected onReady coalesced to %d calls, got %d", len(expectedChunks), got)
	}
}
