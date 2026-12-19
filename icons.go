package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// downloadSVG is the drop zone glyph (stroke-based, recolored by ui.Icon).
const downloadSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M5 21h14"/></svg>`

// settingsSVG is the settings gear glyph.
const settingsSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.01a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51h.01a1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.01a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>`

// refreshSVG is the scan glyph.
const refreshSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/></svg>`

// folderSVG is the "open directory" glyph.
const folderSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z"/></svg>`

// trashSVG is the uninstall glyph.
const trashSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>`

// playSVG is the launch glyph.
const playSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 4 14 8-14 8V4z"/></svg>`

// fallbackAppSVG shows when an AppImage carried no usable icon.
const fallbackAppSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="16" height="16" rx="3"/><path d="M10 9.5v5l4.5-2.5-4.5-2.5z"/></svg>`

var (
	glyphDownload = ui.MustParseSVG([]byte(downloadSVG))
	glyphSettings = ui.MustParseSVG([]byte(settingsSVG))
	glyphRefresh  = ui.MustParseSVG([]byte(refreshSVG))
	glyphFolder   = ui.MustParseSVG([]byte(folderSVG))
	glyphTrash    = ui.MustParseSVG([]byte(trashSVG))
	glyphPlay     = ui.MustParseSVG([]byte(playSVG))
	glyphApp      = ui.MustParseSVG([]byte(fallbackAppSVG))
)

// iconVisual is a decoded app icon: at most one of the two is set.
type iconVisual struct {
	bitmap *ui.Bitmap
	svg    *ui.SVG
}

// decodeIcon loads an icon file for display. Errors leave the caller to
// show the fallback glyph.
func decodeIcon(path string) iconVisual {
	if path == "" {
		return iconVisual{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return iconVisual{}
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		svg, err := ui.ParseSVG(data)
		if err != nil {
			return iconVisual{}
		}
		return iconVisual{svg: svg}
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return iconVisual{}
	}
	return iconVisual{bitmap: bmp}
}

// iconCacheKey keeps cached decodings fresh when an update overwrites the
// icon file in place.
func iconCacheKey(path string) string {
	if path == "" {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		return path + "|gone"
	}
	return fmt.Sprintf("%s|%d", path, st.ModTime().UnixNano())
}
