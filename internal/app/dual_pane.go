package app

import (
	"strings"

	"github.com/bighaidao/clover-go/internal/domain"
	"github.com/bighaidao/clover-go/internal/fs"
	"github.com/bighaidao/clover-go/internal/macos"
	"github.com/bighaidao/clover-go/internal/search"
)

// ToggleDualPane toggles dual pane mode on the active tab and loads the secondary pane.
func (c *Coordinator) ToggleDualPane() {
	tab := c.Tabs.ActiveTab()
	if tab == nil {
		return
	}
	tab.ToggleDualPane()
	if tab.IsDual && tab.RightPane != nil {
		// Newly created right panes start with the preferred default ordering.
		tab.RightPane.Sort = c.Tabs.DefaultSort
		c.LoadPane(tab.RightPane, nil)
	}
	c.Invalidate()
}

// SwitchActivePane changes the active pane focus between left and right.
func (c *Coordinator) SwitchActivePane() {
	tab := c.Tabs.ActiveTab()
	if tab == nil || !tab.IsDual {
		return
	}
	tab.SwitchActivePane()
	c.Invalidate()
}

// SetActivePaneExplicit sets the active pane index directly (0 = Left, 1 = Right).
func (c *Coordinator) SetActivePaneExplicit(tab *TabState, index int) {
	if tab == nil || !tab.IsDual {
		return
	}
	if index != tab.ActiveIdx && (index == 0 || index == 1) {
		tab.ActiveIdx = index
		c.Invalidate()
	}
}

// LoadPane asynchronously fetches, sorts, and filters directory entries for a specific pane off the main UI thread.
func (c *Coordinator) LoadPane(pane *PaneState, onDone func()) {
	if pane == nil {
		return
	}
	c.cancelPaneSearch(pane)
	pane.IsSearchMode = false
	pane.LoadGen++
	gen := pane.LoadGen
	pane.IsLoading = true
	path := pane.Path
	sortOpt := pane.Sort
	filterQuery := pane.FilterQuery
	filterTag := c.FilterTag
	showHidden := c.Prefs.Get().ShowHidden

	go func() {
		entries, _, err := fs.ReadDirPage(fs.ReadDirOptions{
			Path:       path,
			ShowHidden: showHidden,
		})

		var freeBytes uint64
		if _, free, vErr := fs.GetVolumeStats(path); vErr == nil {
			freeBytes = free
		}

		var displayEntries []domain.FileInfo
		if err == nil {
			domain.SortFiles(entries, sortOpt)
			displayEntries = filterEntries(entries, filterQuery, filterTag)
		}

		c.runOnMain(func() {
			if c.closed.Load() || gen != pane.LoadGen || pane.Path != path {
				return
			}
			pane.IsLoading = false
			pane.VolumeFreeBytes = freeBytes
			if err != nil {
				pane.LoadErr = err.Error()
				pane.Entries = nil
				pane.DisplayEntries = nil
				if onDone != nil {
					onDone()
				}
				c.Invalidate()
				return
			}
			pane.LoadErr = ""

			pane.Entries = entries
			pane.TableState.HoldPlace()
			if pane.Sort != sortOpt {
				domain.SortFiles(pane.Entries, pane.Sort)
				c.ApplyPaneFilter(pane)
			} else if pane.FilterQuery != filterQuery || c.FilterTag != filterTag {
				c.ApplyPaneFilter(pane)
			} else {
				pane.DisplayEntries = displayEntries
			}

			if onDone != nil {
				onDone()
			}
			c.Invalidate()
		})
	}()
}

// ApplyPaneFilter calculates DisplayEntries for a given pane based on its FilterQuery and the global FilterTag.
func (c *Coordinator) ApplyPaneFilter(pane *PaneState) {
	if pane == nil {
		return
	}
	pane.TableState.HoldPlace()
	pane.DisplayEntries = filterEntries(pane.Entries, pane.FilterQuery, c.FilterTag)
}

func filterEntries(entries []domain.FileInfo, filterQuery string, filterTag int) []domain.FileInfo {
	query := strings.TrimSpace(filterQuery)
	filtered := entries

	if query != "" {
		var qFiltered []domain.FileInfo
		for _, item := range filtered {
			if _, ok := search.ScoreItem(query, item.Name); ok {
				qFiltered = append(qFiltered, item)
			}
		}
		filtered = qFiltered
	}

	if filterTag > 0 {
		var tFiltered []domain.FileInfo
		for _, item := range filtered {
			if macos.ColorIndexFromTags(item.ColorTags) == filterTag {
				tFiltered = append(tFiltered, item)
			}
		}
		filtered = tFiltered
	}

	return filtered
}
