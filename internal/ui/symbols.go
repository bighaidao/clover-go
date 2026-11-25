package ui

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

var svgToSFSymbol = map[*ui.SVG]string{
	IcFolder:       "folder",
	IcFile:         "doc",
	IcChevronLeft:  "chevron.left",
	IcChevronRight: "chevron.right",
	IcChevronUp:    "chevron.up",
	IcPin:          "pin",
	IcClose:        "xmark",
	IcPlus:         "plus",
	IcMinus:        "minus",
	IcSearch:       "magnifyingglass",
	IcGrid:         "square.grid.2x2",
	IcList:         "list.bullet",
	IcBookmark:     "bookmark",
	IcHome:         "house",
	IcDesktop:      "menubar.dock.rectangle",
	IcDocument:     "doc.text",
	IcDownload:     "arrow.down.circle",
	IcApp:          "app.badge",
	IcDisk:         "internaldrive",
	IcEye:          "eye",
	IcSettings:     "gearshape",
	IcRefresh:      "arrow.clockwise",
	IcNewFolder:    "folder.badge.plus",
	IcTag:          "tag",
	IcTerminal:     "terminal",
	IcEdit:         "pencil",
	IcTrash:        "trash",
	IcCopy:         "doc.on.doc",
	IcSplit:        "sidebar.squares.leading",
	IcInfo:         "info.circle",
}

// RenderSymbol renders a native macOS SF Symbol with Medium weight and natural optical alignment,
// falling back to the provided SVG on non-macOS platforms or when a symbol is unavailable.
func RenderSymbol(c *ui.Context, name string, fallback *ui.SVG, size float32, color ui.Color) sfsymbols.SymbolElement {
	sym := sfsymbols.Symbol(c, name).
		Size(size).
		Weight(sfsymbols.Medium).
		Natural().
		Color(color)
	if fallback != nil {
		sym = sym.Fallback(fallback)
	}
	return sym
}

// RenderFilledSymbol renders a filled variant of a native macOS SF Symbol with SVG fallback.
func RenderFilledSymbol(c *ui.Context, name string, fallback *ui.SVG, size float32, color ui.Color) sfsymbols.SymbolElement {
	return RenderSymbol(c, name, fallback, size, color).Fill()
}

// SymbolForSVG renders the corresponding SF Symbol for a known Ic* SVG, or falls back to ui.Icon.
func SymbolForSVG(c *ui.Context, icon *ui.SVG, size float32, color ui.Color) {
	if name, ok := svgToSFSymbol[icon]; ok && name != "" {
		RenderSymbol(c, name, icon, size, color)
		return
	}
	ui.Icon(c, icon).Size(size, size).TextColor(color)
}
