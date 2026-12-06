package app

import "github.com/egoist/mygo/ui"

// Icons are Lucide-style SVG paths embedded in the binary. MyGo paints them
// in the current text color, so the same icon works in every theme.
func icons() map[string]*ui.SVG {
	return map[string]*ui.SVG{
		"plus":           svgIcon(`<path d="M12 5v14M5 12h14"/>`),
		"search":         svgIcon(`<circle cx="11" cy="11" r="7"/><path d="m16.5 16.5 4 4"/>`),
		"settings":       svgIcon(`<circle cx="12" cy="12" r="3"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3M4.9 4.9 7 7M17 17l2.1 2.1M19.1 4.9 17 7M7 17l-2.1 2.1"/>`),
		"plugins":        svgIcon(`<rect x="4" y="4" width="6" height="6" rx="1"/><rect x="14" y="4" width="6" height="6" rx="1"/><rect x="4" y="14" width="6" height="6" rx="1"/><rect x="14" y="14" width="6" height="6" rx="1"/>`),
		"chart":          svgIcon(`<path d="M4 20V10M10 20V4M16 20v-7M22 20V7"/>`),
		"folder":         svgIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`),
		"refresh":        svgIcon(`<path d="M20 12a8 8 0 1 1-2.34-5.66"/><path d="M20 4v5h-5"/>`),
		"send":           svgIcon(`<path d="M22 2 11 13"/><path d="M22 2l-7 20-4-9-9-4z"/>`),
		"stop":           svgIcon(`<rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" stroke="none"/>`),
		"trash":          svgIcon(`<path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14"/>`),
		"pin":            svgIcon(`<path d="M12 17v5M5 9l7-7 7 7-2 2-1 6H8l-1-6z"/>`),
		"archive":        svgIcon(`<rect x="3" y="4" width="18" height="4" rx="1"/><path d="M5 8v12h14V8M10 12h4"/>`),
		"fork":           svgIcon(`<circle cx="6" cy="6" r="2"/><circle cx="6" cy="18" r="2"/><circle cx="18" cy="12" r="2"/><path d="M6 8v8M8 6h4a4 4 0 0 1 4 4v1"/>`),
		"copy":           svgIcon(`<rect x="9" y="9" width="11" height="11" rx="2"/><rect x="4" y="4" width="11" height="11" rx="2"/>`),
		"check":          svgIcon(`<path d="M20 6 9 17l-5-5"/>`),
		"x":              svgIcon(`<path d="M18 6 6 18M6 6l12 12"/>`),
		"close":          svgIcon(`<path d="M18 6 6 18M6 6l12 12"/>`),
		"minimize":       svgIcon(`<path d="M5 12h14"/>`),
		"maximize":       svgIcon(`<rect x="5" y="5" width="14" height="14" rx="1"/>`),
		"sidebar":        svgIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`),
		"panel-right":    svgIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M15 4v16"/>`),
		"maximize2":      svgIcon(`<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>`),
		"minimize2":      svgIcon(`<path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7"/>`),
		"globe":          svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a15 15 0 0 1 0 18M12 3a15 15 0 0 0 0 18"/>`),
		"git-diff":       svgIcon(`<circle cx="6" cy="6" r="2"/><circle cx="18" cy="18" r="2"/><path d="M6 8v8M8 6h6a4 4 0 0 1 4 4v6M4 12h4M16 14h4"/>`),
		"list-collapse":  svgIcon(`<path d="M4 6h16M4 12h8M4 18h8M17 15l-3 3 3 3M14 21h6"/>`),
		"crosshair":      svgIcon(`<circle cx="12" cy="12" r="8"/><path d="M12 2v4M12 18v4M2 12h4M18 12h4"/>`),
		"message-square": svgIcon(`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>`),
		"chevron-right":  svgIcon(`<path d="m9 6 6 6-6 6"/>`),
		"chevron-left":   svgIcon(`<path d="m15 6-6 6 6 6"/>`),
		"circle":         svgIcon(`<circle cx="12" cy="12" r="8"/>`),
		"plus-square":    svgIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M12 8v8M8 12h8"/>`),
		"laptop":         svgIcon(`<rect x="4" y="5" width="16" height="11" rx="1.5"/><path d="M2 20h20"/>`),
		"brain":          svgIcon(`<path d="M9.5 4.5a3 3 0 0 0-5 2.2A3 3 0 0 0 3 12a3 3 0 0 0 1.5 5.2 3 3 0 0 0 5 2.2z"/><path d="M14.5 4.5a3 3 0 0 1 5 2.2A3 3 0 0 1 21 12a3 3 0 0 1-1.5 5.2 3 3 0 0 1-5 2.2z"/><path d="M12 4v16"/>`),
		"wand":           svgIcon(`<path d="m15 4 5 5M4 20 17 7l3 3L7 23z"/><path d="M6 3v4M4 5h4M19 17v4M17 19h4"/>`),
		"package":        svgIcon(`<path d="m12 3 8 4.5v9L12 21l-8-4.5v-9z"/><path d="m4 7.5 8 4.5 8-4.5M12 12v9"/>`),
		"plug":           svgIcon(`<path d="M9 3v6M15 3v6M7 9h10v3a5 5 0 0 1-5 5 5 5 0 0 1-5-5z"/><path d="M12 17v4"/>`),
		"monitor":        svgIcon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`),
		"component":      svgIcon(`<path d="m12 3 8 5v8l-8 5-8-5V8z"/><path d="m4 8 8 5 8-5M12 13v8"/>`),
		"cpu":            svgIcon(`<rect x="7" y="7" width="10" height="10" rx="1.5"/><path d="M9 3v4M15 3v4M9 17v4M15 17v4M3 9h4M3 15h4M17 9h4M17 15h4"/>`),
		"compose":        svgIcon(`<path d="M12 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-7"/><path d="M18.5 2.5a2.1 2.1 0 0 1 3 3L12 15l-4 1 1-4z"/>`),
		"hand":           svgIcon(`<path d="M8 12V6a1.5 1.5 0 0 1 3 0v5M11 11V4.5a1.5 1.5 0 0 1 3 0V11M14 11V6a1.5 1.5 0 0 1 3 0v7M17 10a1.5 1.5 0 0 1 3 0v5a7 7 0 0 1-7 7h-1a7 7 0 0 1-6-3.5L3 13a1.6 1.6 0 0 1 2.8-1.6L8 15"/>`),
		"shield-check":   svgIcon(`<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="m8.5 12 2.5 2.5 4.5-5"/>`),
		"shield-alert":   svgIcon(`<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="M12 8v4M12 15h.01"/>`),
		"shield":         svgIcon(`<path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/>`),
		"up":             svgIcon(`<path d="M12 19V5M6 11l6-6 6 6"/>`),
		"filter":         svgIcon(`<path d="M4 6h16M7 12h10M10 18h4"/>`),
		"more":           svgIcon(`<circle cx="5" cy="12" r="1.2" fill="currentColor" stroke="none"/><circle cx="12" cy="12" r="1.2" fill="currentColor" stroke="none"/><circle cx="19" cy="12" r="1.2" fill="currentColor" stroke="none"/>`),
		"terminal":       svgIcon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3M13 15h4"/>`),
		"help":           svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.5 2.5 0 1 1 4 2c-.9.7-1.5 1.2-1.5 2.5M12 17h.01"/>`),
		"message":        svgIcon(`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>`),
		"sparkles":       svgIcon(`<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z"/><path d="M19 16l.8 2.2L22 19l-2.2.8L19 22l-.8-2.2L16 19l2.2-.8z"/>`),
		"chevron":        svgIcon(`<path d="m6 9 6 6 6-6"/>`),
		"arrow":          svgIcon(`<path d="M5 12h14M13 6l6 6-6 6"/>`),
		"clock":          svgIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`),
		"warning":        svgIcon(`<path d="M12 3 2 21h20z"/><path d="M12 9v5M12 17h.01"/>`),
		"pencil":         svgIcon(`<path d="M12 20h9"/><path d="M16.5 3.5a2.1 2.1 0 0 1 3 3L7 19l-4 1 1-4z"/>`),
		"file":           svgIcon(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/>`),
		"play":           svgIcon(`<path d="m7 4 13 8-13 8z" fill="currentColor" stroke="none"/>`),
		"git":            svgIcon(`<circle cx="6" cy="6" r="2"/><circle cx="6" cy="18" r="2"/><circle cx="18" cy="6" r="2"/><path d="M6 8v8M8 6h6a4 4 0 0 1 4 4v1"/>`),
		"external":       svgIcon(`<path d="M14 3h7v7M21 3l-9 9"/><path d="M19 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h6"/>`),
		"star":           svgIcon(`<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3 6.4 20.2l1.1-6.2L3 9.6l6.2-.9z"/>`),
		"star-filled":    svgIcon(`<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2L12 17.3 6.4 20.2l1.1-6.2L3 9.6l6.2-.9z" fill="currentColor" stroke="none"/>`),
		"log-in":         svgIcon(`<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4"/><path d="m10 17 5-5-5-5"/><path d="M15 12H3"/>`),
		"calendar-check": svgIcon(`<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M8 3v4M16 3v4M3 11h18"/><path d="m9 16 2 2 4-4"/>`),
	}
}

func svgIcon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

func icon(name string) *ui.SVG {
	all := icons()
	if s, ok := all[name]; ok {
		return s
	}
	return all["sparkles"]
}
