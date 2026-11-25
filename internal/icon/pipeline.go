package icon

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	mygo_ui "github.com/egoist/mygo/ui"
)

const (
	defaultLRUCapacity   = 1024
	defaultMaxLRUBytes   = 64 << 20 // 64 MB
	maxLIFOQueueCapacity = 64
	numWorkers           = 6
	fileIconBatchSize    = 12
)

type iconKey struct {
	path  string
	mtime int64
	size  int64
	px    int
}

type iconTask struct {
	key     iconKey
	onReady func()
}

// Pipeline coordinates dual-layer (Memory LRU + Disk) icon and thumbnail loading.
type Pipeline struct {
	mu          sync.Mutex
	cacheDir    string
	lru         map[iconKey]*list.Element
	lruList     *list.List
	lruBytes    int64
	maxLRUBytes int64
	maxLRUItems int
	queue       []iconTask
	inFlight    map[iconKey]bool
	cond        *sync.Cond
	isClosing   bool

	// Injectable hooks for deterministic unit testing.
	runOnMain    func(fn func())
	fileIcon     func(path string, px int) ([]byte, error)
	decodeBitmap func(data []byte) (*mygo_ui.Bitmap, error)
}

type lruItem struct {
	key    iconKey
	bitmap *mygo_ui.Bitmap
	bytes  int64
}

// NewPipeline creates and starts the icon caching pipeline.
func NewPipeline(cacheDir string) *Pipeline {
	p := newPipelineWithoutWorkers(cacheDir)

	_ = os.MkdirAll(cacheDir, 0755)

	for i := 0; i < numWorkers; i++ {
		go p.workerLoop()
	}

	return p
}

func newPipelineWithoutWorkers(cacheDir string) *Pipeline {
	p := &Pipeline{
		cacheDir:     cacheDir,
		lru:          make(map[iconKey]*list.Element, defaultLRUCapacity),
		lruList:      list.New(),
		maxLRUBytes:  defaultMaxLRUBytes,
		maxLRUItems:  defaultLRUCapacity,
		queue:        make([]iconTask, 0, maxLIFOQueueCapacity),
		inFlight:     make(map[iconKey]bool),
		runOnMain:    mygo.RunOnMain,
		fileIcon:     mygo.Shell.FileIcon,
		decodeBitmap: mygo_ui.DecodeBitmap,
	}
	p.cond = sync.NewCond(&p.mu)
	return p
}

// GetOrQueue checks memory LRU cache, returning *ui.Bitmap if hit, or enqueuing a background task.
func (p *Pipeline) GetOrQueue(path string, mtime int64, size int64, px int, onReady func()) *mygo_ui.Bitmap {
	key := iconKey{path: path, mtime: mtime, size: size, px: px}

	p.mu.Lock()
	if elem, found := p.lru[key]; found {
		p.lruList.MoveToFront(elem)
		bmp := elem.Value.(lruItem).bitmap
		p.mu.Unlock()
		return bmp
	}

	if !p.inFlight[key] {
		p.pushLIFO(iconTask{
			key:     key,
			onReady: onReady,
		})
	}
	p.mu.Unlock()

	return nil
}

func (p *Pipeline) pushLIFO(task iconTask) {
	if len(p.queue) >= maxLIFOQueueCapacity {
		// Drop oldest item from front of queue to keep viewport-priority.
		// The dropped task must release its inFlight slot, otherwise its key
		// stays claimed forever and that icon is never retried.
		dropped := p.queue[0]
		p.queue = p.queue[1:]
		delete(p.inFlight, dropped.key)
	}
	p.queue = append(p.queue, task)
	p.inFlight[task.key] = true
	p.cond.Signal()
}

// workerLoop pops a batch per wakeup. Native AppKit icon extractions are
// chunked into small main-thread sub-batches (~12 items) to avoid stalling
// UI rendering while still amortizing cross-thread dispatch overhead.
func (p *Pipeline) workerLoop() {
	for {
		p.mu.Lock()
		for len(p.queue) == 0 && !p.isClosing {
			p.cond.Wait()
		}
		if p.isClosing {
			p.mu.Unlock()
			return
		}

		// Drain the whole queue as one batch (LIFO order preserved).
		batch := make([]iconTask, len(p.queue))
		copy(batch, p.queue)
		p.queue = p.queue[:0]
		p.mu.Unlock()

		p.processBatch(batch)
	}
}

// classifyTask reports whether the task can be generated purely in the
// worker goroutine（图片纯 Go 解码）; 其余（含 PDF/视频）需要主线程
// AppKit 原生图标。曾经 PDF/视频走 qlmanage -t 缩略图，因高频 GUI 子进程
// 弹窗问题已移除，统一回退原生图标。
func classifyTask(task iconTask) bool {
	ext := strings.ToLower(filepath.Ext(task.key.path))
	return isImageExtension(ext)
}

func (p *Pipeline) processBatch(batch []iconTask) {
	// 1. Pure-Go tasks run locally in this worker, fully parallel.
	var nativeTasks []iconTask
	var localReady []*mygo_ui.Bitmap
	var localOnReady func()
	for _, task := range batch {
		if classifyTask(task) {
			if bmp := p.processLocal(task); bmp != nil {
				localReady = append(localReady, bmp)
				if localOnReady == nil && task.onReady != nil {
					localOnReady = task.onReady
				}
			}
		} else {
			nativeTasks = append(nativeTasks, task)
		}
	}
	p.flushReady(localReady, localOnReady)
	if len(nativeTasks) == 0 {
		return
	}

	// 2. Native icon extraction: disk-cache hits skip the main thread
	// entirely; only real misses go through chunked main-thread round trips.
	var misses []iconTask
	var cacheReady []*mygo_ui.Bitmap
	var cacheOnReady func()
	for _, task := range nativeTasks {
		if p.cacheDir != "" {
			if data, err := os.ReadFile(p.diskCachePath(task.key)); err == nil && len(data) > 0 {
				if bmp := p.finalizeTask(task, data, true); bmp != nil {
					cacheReady = append(cacheReady, bmp)
					if cacheOnReady == nil && task.onReady != nil {
						cacheOnReady = task.onReady
					}
				}
				continue
			}
		}
		misses = append(misses, task)
	}
	p.flushReady(cacheReady, cacheOnReady)
	if len(misses) == 0 {
		return
	}

	// 3. Sub-batch main-thread FileIcon calls (~12 per RunOnMain) and coalesce
	// onReady invalidation per chunk so UI rendering stays responsive.
	for start := 0; start < len(misses); start += fileIconBatchSize {
		p.mu.Lock()
		closing := p.isClosing
		p.mu.Unlock()
		if closing {
			return
		}

		end := start + fileIconBatchSize
		if end > len(misses) {
			end = len(misses)
		}
		chunk := misses[start:end]

		done := make(chan struct{})
		icons := make([][]byte, len(chunk))
		p.runOnMain(func() {
			for i, task := range chunk {
				icons[i], _ = p.fileIcon(task.key.path, task.key.px)
			}
			close(done)
		})
		<-done

		var chunkReady []*mygo_ui.Bitmap
		var chunkOnReady func()
		for i, task := range chunk {
			if bmp := p.finalizeTask(task, icons[i], false); bmp != nil {
				chunkReady = append(chunkReady, bmp)
				if chunkOnReady == nil && task.onReady != nil {
					chunkOnReady = task.onReady
				}
			}
		}
		p.flushReady(chunkReady, chunkOnReady)
	}
}

// processLocal handles image thumbnails that need no AppKit.
func (p *Pipeline) processLocal(task iconTask) *mygo_ui.Bitmap {
	if p.cacheDir != "" {
		if data, err := os.ReadFile(p.diskCachePath(task.key)); err == nil && len(data) > 0 {
			return p.finalizeTask(task, data, true)
		}
	}
	if data, err := generateImageThumb(task.key.path, task.key.px); err == nil && len(data) > 0 {
		return p.finalizeTask(task, data, false)
	}
	p.releaseTask(task)
	return nil
}

// finalizeTask stores generated bytes: writes the disk cache (unless already
// loaded from disk) and decodes the bitmap into the memory LRU.
func (p *Pipeline) finalizeTask(task iconTask, data []byte, fromDiskCache bool) *mygo_ui.Bitmap {
	var bmp *mygo_ui.Bitmap
	if len(data) > 0 {
		if !fromDiskCache && p.cacheDir != "" {
			_ = os.WriteFile(p.diskCachePath(task.key), data, 0644)
		}
		bmp, _ = p.decodeBitmap(data)
	}

	p.mu.Lock()
	delete(p.inFlight, task.key)
	if bmp != nil {
		p.putLRU(task.key, bmp)
	}
	p.mu.Unlock()

	return bmp
}

// flushReady coalesces main-thread invalidation and pixel release for a batch of bitmaps.
func (p *Pipeline) flushReady(bmps []*mygo_ui.Bitmap, onReady func()) {
	if len(bmps) == 0 || onReady == nil {
		return
	}
	p.runOnMain(func() {
		onReady()
		for _, bmp := range bmps {
			bmp.ReleasePixels()
		}
	})
}

// releaseTask drops an inFlight claim when a task produced nothing.
func (p *Pipeline) releaseTask(task iconTask) {
	p.mu.Lock()
	delete(p.inFlight, task.key)
	p.mu.Unlock()
}

func (p *Pipeline) putLRU(key iconKey, bmp *mygo_ui.Bitmap) {
	itemBytes := estimateBitmapBytes(bmp, key.px)

	if elem, found := p.lru[key]; found {
		old := elem.Value.(lruItem)
		p.lruBytes -= old.bytes
		p.lruList.MoveToFront(elem)
		elem.Value = lruItem{key: key, bitmap: bmp, bytes: itemBytes}
		p.lruBytes += itemBytes
		p.evictLRU()
		return
	}

	elem := p.lruList.PushFront(lruItem{key: key, bitmap: bmp, bytes: itemBytes})
	p.lru[key] = elem
	p.lruBytes += itemBytes
	p.evictLRU()
}

func (p *Pipeline) evictLRU() {
	for p.lruList.Len() > 1 && (p.lruList.Len() > p.maxLRUItems || (p.maxLRUBytes > 0 && p.lruBytes > p.maxLRUBytes)) {
		oldest := p.lruList.Back()
		if oldest == nil {
			break
		}
		item := oldest.Value.(lruItem)
		p.lruList.Remove(oldest)
		delete(p.lru, item.key)
		p.lruBytes -= item.bytes
	}
}

func estimateBitmapBytes(bmp *mygo_ui.Bitmap, px int) int64 {
	if bmp != nil {
		w, h := bmp.Size()
		if w > 0 && h > 0 {
			return int64(w) * int64(h) * 4
		}
	}
	if px > 0 {
		return int64(px) * int64(px) * 4
	}
	return 0
}

func (p *Pipeline) diskCachePath(k iconKey) string {
	return filepath.Join(p.cacheDir, computeCacheKey(k.path, k.mtime, k.size, k.px)+".png")
}

func computeCacheKey(path string, mtime int64, size int64, px int) string {
	raw := fmt.Sprintf("%s:%d:%d:%d", path, mtime, size, px)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:16])
}

// Close terminates worker goroutines.
func (p *Pipeline) Close() {
	p.mu.Lock()
	p.isClosing = true
	p.cond.Broadcast()
	p.mu.Unlock()
}
