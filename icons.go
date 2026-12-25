package main

import "github.com/egoist/mygo/ui"

// icon makes a stroked 24×24 icon that takes the color of the text around it.
func icon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	iconDashboard  = icon(`<rect x="3" y="3" width="7.5" height="7.5" rx="2"/><rect x="13.5" y="3" width="7.5" height="7.5" rx="2"/><rect x="3" y="13.5" width="7.5" height="7.5" rx="2"/><rect x="13.5" y="13.5" width="7.5" height="7.5" rx="2"/>`)
	iconFolder     = icon(`<path d="M3.2 7.2A2.3 2.3 0 0 1 5.5 4.9h4.2l2.1 2.2h6.7a2.3 2.3 0 0 1 2.3 2.3v7.2a2.3 2.3 0 0 1-2.3 2.3h-13a2.3 2.3 0 0 1-2.3-2.3z"/>`)
	iconActivity   = icon(`<path d="M2.5 12h4.2l2.2-7.1 4.8 14.2 2.6-7.1h5.2"/>`)
	iconFolderOpen = icon(`<path d="M3.2 8V6.3a2 2 0 0 1 2-2h4.1l2.1 2.2h6.7a2 2 0 0 1 2 2V10"/><path d="M4 10h16.2l-2.1 8.2a1.6 1.6 0 0 1-1.6 1.2H4.9a1.7 1.7 0 0 1-1.7-1.6z"/>`)
	iconSearch     = icon(`<circle cx="10.8" cy="10.8" r="6.4"/><path d="m15.8 15.8 4.1 4.1"/>`)
	iconRefresh    = icon(`<path d="M20 7.5V3.8l-2.4 2.4A8.2 8.2 0 1 0 20.2 13"/><path d="M20 3.8h-4"/>`)
	iconClose      = icon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	iconCheck      = icon(`<path d="m4.5 12.5 5 5 10-11"/>`)
	iconCopy       = icon(`<rect x="8.2" y="8.2" width="11.6" height="11.6" rx="2.2"/><path d="M15.8 8.2V6.4a2.2 2.2 0 0 0-2.2-2.2H6.4a2.2 2.2 0 0 0-2.2 2.2v7.2a2.2 2.2 0 0 0 2.2 2.2h1.8"/>`)
	iconExternal   = icon(`<path d="M14 4h6v6M20 4l-8.6 8.6"/><path d="M18 14v4.2a1.8 1.8 0 0 1-1.8 1.8H5.8A1.8 1.8 0 0 1 4 18.2V7.8A1.8 1.8 0 0 1 5.8 6H10"/>`)
	iconLock       = icon(`<rect x="4.8" y="10.2" width="14.4" height="10.4" rx="2.7"/><path d="M8.2 10.2V7.6a3.8 3.8 0 0 1 7.6 0v2.6"/><path d="M12 14.5v2"/>`)
	iconTrash      = icon(`<path d="M4.2 6.6h15.6M9.2 6.6V4.4h5.6v2.2M6.4 6.6l.9 13.1a1.7 1.7 0 0 0 1.7 1.6h6a1.7 1.7 0 0 0 1.7-1.6l.9-13.1M9.8 10.5v6.6M14.2 10.5v6.6"/>`)
	iconAlert      = icon(`<path d="M10.3 4.3 2.9 17.2A2 2 0 0 0 4.6 20h14.8a2 2 0 0 0 1.7-2.8L13.7 4.3a2 2 0 0 0-3.4 0z"/><path d="M12 9v4.4M12 16.8h.01"/>`)
	iconQR         = icon(`<rect x="3.5" y="3.5" width="6.2" height="6.2" rx="1.2"/><rect x="14.3" y="3.5" width="6.2" height="6.2" rx="1.2"/><rect x="3.5" y="14.3" width="6.2" height="6.2" rx="1.2"/><path d="M14.3 14.3h2.8v2.8h-2.8zM17.8 17.8h2.7v2.7h-2.7zM14.3 20.5h1M20.5 14.3v1"/><path d="M6.6 6.6h.01M17.4 6.6h.01M6.6 17.4h.01" stroke-width="2.8"/>`)
	iconDownload   = icon(`<path d="M12 3.5v11.3M7.5 10.5l4.5 4.5 4.5-4.5M4.8 20h14.4"/>`)
	iconArrowRight = icon(`<path d="M5 12h13.5M12.8 6.3 18.5 12l-5.7 5.7"/>`)
	iconChevron    = icon(`<path d="m9 5.5 6.5 6.5L9 18.5"/>`)
	iconWifi       = icon(`<path d="M3.2 8.8a13.4 13.4 0 0 1 17.6 0M6.2 12.2a8.8 8.8 0 0 1 11.6 0M9.2 15.5a4.3 4.3 0 0 1 5.6 0"/><circle cx="12" cy="19" r="1" fill="currentColor" stroke="none"/>`)
	iconImage      = icon(`<rect x="3" y="4" width="18" height="16" rx="3"/><circle cx="8.2" cy="9.2" r="1.5"/><path d="m4.5 17 4.6-4.4 3.4 3.2 3-2.6 4 3.8"/>`)
	iconVideo      = icon(`<rect x="2.8" y="5.2" width="18.4" height="13.6" rx="3.2"/><path d="m10 9.1 5 2.9-5 2.9z" fill="currentColor" stroke="none"/>`)
	iconAudio      = icon(`<path d="M9 18V6.5l10-2.1v11"/><circle cx="6.2" cy="18" r="2.8"/><circle cx="16.2" cy="15.4" r="2.8"/>`)
	iconServer     = icon(`<rect x="4" y="4" width="16" height="7" rx="2"/><rect x="4" y="13" width="16" height="7" rx="2"/><path d="M8 7.5h.01M8 16.5h.01M11.5 7.5h5M11.5 16.5h5"/>`)
	iconCast       = icon(`<path d="M3.2 6.5A2.5 2.5 0 0 1 5.7 4h12.6a2.5 2.5 0 0 1 2.5 2.5v8.8a2.5 2.5 0 0 1-2.5 2.5h-4.8"/><path d="M3.5 14.5a6 6 0 0 1 6 6M3.5 18.2a2.3 2.3 0 0 1 2.3 2.3M3.5 21.4h.01"/>`)
	iconPDF        = icon(`<path d="M6.2 2.8h7.3l4.3 4.3v12.3a1.8 1.8 0 0 1-1.8 1.8H6.2a1.8 1.8 0 0 1-1.8-1.8V4.6a1.8 1.8 0 0 1 1.8-1.8z"/><path d="M13.5 2.8v4.5h4.3M7.6 16.8h1.8v-4.4h1.4a1.5 1.5 0 0 1 0 3H7.6M13 12.4h1.3a2.2 2.2 0 0 1 2.2 2.2 2.2 2.2 0 0 1-2.2 2.2H13z"/>`)
	iconDoc        = icon(`<path d="M6.2 2.8h7.3l4.3 4.3v12.3a1.8 1.8 0 0 1-1.8 1.8H6.2a1.8 1.8 0 0 1-1.8-1.8V4.6a1.8 1.8 0 0 1 1.8-1.8z"/><path d="M13.5 2.8v4.5h4.3M8 11.5h6M8 15h6M8 18.3h3.6"/>`)
	iconSheet      = icon(`<path d="M6.2 2.8h7.3l4.3 4.3v12.3a1.8 1.8 0 0 1-1.8 1.8H6.2a1.8 1.8 0 0 1-1.8-1.8V4.6a1.8 1.8 0 0 1 1.8-1.8z"/><path d="M13.5 2.8v4.5h4.3M7.1 11.6h8.4v7.6H7.1zM7.1 15.4h8.4M11.3 11.6v7.6"/>`)
	iconSlide      = icon(`<rect x="3" y="4" width="18" height="13" rx="2.5"/><path d="M12 17v3.5M8.4 20.5h7.2M8 13l2.5-2.7 2.1 1.8 3.3-3.5"/>`)
	iconArchive    = icon(`<path d="M4 7.2 5.2 4h13.6L20 7.2M4 7.2h16v11.6a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2zM9.5 4v4M14.5 4v4M10 13h4"/>`)
	iconCode       = icon(`<path d="m8.2 7.2-4.8 4.8 4.8 4.8M15.8 7.2l4.8 4.8-4.8 4.8M13.7 4.8l-3.4 14.4"/>`)
	iconText       = icon(`<path d="M6.2 2.8h7.3l4.3 4.3v12.3a1.8 1.8 0 0 1-1.8 1.8H6.2a1.8 1.8 0 0 1-1.8-1.8V4.6a1.8 1.8 0 0 1 1.8-1.8z"/><path d="M13.5 2.8v4.5h4.3M8 12h6M8 15.5h6M8 19h4"/>`)
	iconExec       = icon(`<rect x="4.2" y="4.2" width="15.6" height="15.6" rx="3.2"/><path d="M8.4 9.3 12 12l-3.6 2.7M13.4 15h2.8"/>`)
	iconFile       = icon(`<path d="M6.2 2.8h7.3l4.3 4.3v12.3a1.8 1.8 0 0 1-1.8 1.8H6.2a1.8 1.8 0 0 1-1.8-1.8V4.6a1.8 1.8 0 0 1 1.8-1.8z"/><path d="M13.5 2.8v4.5h4.3"/>`)
	iconSettings   = icon(`<circle cx="12" cy="12" r="3.1"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.87l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.7 1.7 0 0 0-1.87-.34 1.7 1.7 0 0 0-1.03 1.56V21a2 2 0 0 1-4 0v-.09A1.7 1.7 0 0 0 8.9 19.35a1.7 1.7 0 0 0-1.87.34l-.06.06a2 2 0 0 1-2.83-2.83l.07-.07A1.7 1.7 0 0 0 4.55 15a1.7 1.7 0 0 0-1.56-1.03H3a2 2 0 0 1 0-4h.09A1.7 1.7 0 0 0 4.65 8.9a1.7 1.7 0 0 0-.34-1.87l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.7 1.7 0 0 0 1.87.34H9A1.7 1.7 0 0 0 10.03 3V3a2 2 0 0 1 4 0v.09a1.7 1.7 0 0 0 1.03 1.56 1.7 1.7 0 0 0 1.87-.34l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.7 1.7 0 0 0-.34 1.87V9c.08.63.62 1.06 1.25 1.06H21a2 2 0 0 1 0 4h-.09c-.63 0-1.17.42-1.51 1.03z"/>`)
	iconInfo       = icon(`<circle cx="12" cy="12" r="8.6"/><path d="M12 10.7v5.1M12 7.7h.01"/>`)
	iconWindow     = icon(`<rect x="3" y="4.5" width="18" height="15" rx="2.6"/><path d="M3 8.8h18M6.2 6.7h.01M8.8 6.7h.01"/>`)
	iconMinimize   = icon(`<rect x="3.2" y="3.5" width="17.6" height="12.7" rx="2.5"/><path d="M12 7v5.3M9.7 10.1l2.3 2.3 2.3-2.3M4.2 19.7h15.6"/>`)
	iconPower      = icon(`<path d="M12 3.2v8.2"/><path d="M7.1 6.4a7.5 7.5 0 1 0 9.8 0"/>`)
)

// Filled playback glyphs stay legible at small sizes inside buttons.
var (
	iconPlay = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M8 5.2v13.6a.8.8 0 0 0 1.2.7l10.4-6.8a.8.8 0 0 0 0-1.4L9.2 4.5A.8.8 0 0 0 8 5.2z" fill="currentColor"/></svg>`))
	iconStop = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="5.8" y="5.8" width="12.4" height="12.4" rx="2.2" fill="currentColor"/></svg>`))
)

var kindIcons = map[string]*ui.SVG{
	"folder": iconFolder, "image": iconImage, "video": iconVideo, "audio": iconAudio,
	"pdf": iconPDF, "doc": iconDoc, "sheet": iconSheet, "slide": iconSlide,
	"archive": iconArchive, "code": iconCode, "text": iconText, "exe": iconExec, "file": iconFile,
}

// harborArt is the sun-and-tide illustration painted on the right of the hero
// card. It is part of the brand rather than an interface icon, so its colors
// are fixed.
var harborArt = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 440 190">
<defs>
  <radialGradient id="sun" cx=".35" cy=".3" r=".78">
    <stop offset="0" stop-color="#FFBC77"/>
    <stop offset=".58" stop-color="#F17C4E"/>
    <stop offset="1" stop-color="#CE4F34"/>
  </radialGradient>
  <linearGradient id="tide" x1="0" y1="0" x2="1" y2="0">
    <stop offset="0" stop-color="#D9F36A" stop-opacity="0"/>
    <stop offset=".42" stop-color="#D9F36A" stop-opacity=".9"/>
    <stop offset="1" stop-color="#F5EEDD" stop-opacity=".12"/>
  </linearGradient>
</defs>
<circle cx="292" cy="82" r="98" fill="none" stroke="#F4EFE2" stroke-opacity=".07" stroke-width="1"/>
<circle cx="292" cy="82" r="73" fill="none" stroke="#F4EFE2" stroke-opacity=".13" stroke-width="1"/>
<circle cx="292" cy="82" r="52" fill="url(#sun)"/>
<path d="M292 12v16M292 136v17M222 82h15M347 82h15" fill="none" stroke="#F4EFE2" stroke-opacity=".24" stroke-width="1.5" stroke-linecap="round"/>
<path d="M98 135 C 156 121, 200 105, 242 118 C 278 129, 302 143, 342 132 S 402 111, 462 125" fill="none" stroke="#F4EFE2" stroke-opacity=".24" stroke-width="1.8" stroke-linecap="round"/>
<path d="M112 126 C 172 104, 220 104, 262 120 S 324 147, 382 123 S 428 107, 462 114" fill="none" stroke="url(#tide)" stroke-width="2.1" stroke-linecap="round"/>
<path d="M152 158 C 206 144, 254 145, 296 155 S 370 169, 462 142" fill="none" stroke="#F4EFE2" stroke-opacity=".17" stroke-width="1.8" stroke-linecap="round"/>
<path d="M74 175 C 144 160, 205 164, 256 174 S 342 186, 462 158" fill="none" stroke="#F4EFE2" stroke-opacity=".09" stroke-width="1.8" stroke-linecap="round"/>
<g opacity=".92">
  <path d="M214 106v19" fill="none" stroke="#F4EFE2" stroke-width="1.5" stroke-linecap="round"/>
  <path d="M215 107l11 13h-11z" fill="#F4EFE2" fill-opacity=".88"/>
  <path d="M200 127h29l-5.4 7.4h-18.2z" fill="#F4EFE2"/>
  <path d="M235 131h12" fill="none" stroke="#F4EFE2" stroke-opacity=".6" stroke-width="1.6" stroke-linecap="round"/>
</g>
</svg>`))
