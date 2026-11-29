package main

import (
	"strconv"
	"strings"
)

type theme struct {
	Name   string
	Neon   bool
	Tokens map[string]string
	Shape  map[string]float64
}

const defaultTheme = "graphite"

var themes = []theme{{
	Name: "graphite",
	Tokens: map[string]string{
		"bg": "#111317", "ink": "#e6e8ec", "inkDim": "#a0a6b1", "inkFaint": "#6c7380",
		"panel": "#1a1d23", "panelAlt": "#16191e", "panelInset": "#0e1013",
		"edge": "#2b3039", "edgeSoft": "#242830", "titlebar": "#16191e",
		"control": "#232730", "controlEdge": "#363c48", "accent": "#5b8cff", "crit": "#f0525c",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name: "deep",
	Tokens: map[string]string{
		"bg": "#070b10", "ink": "#c7d5e2", "inkDim": "#6b8296", "inkFaint": "#3d4f5f",
		"panel": "#0d141c", "panelAlt": "#131d28", "panelInset": "#080e15",
		"edge": "#1c2836", "edgeSoft": "#141d27", "titlebar": "#101922",
		"control": "#172734", "controlEdge": "#41627d", "accent": "#4da8a0", "crit": "#e2494f",
	},
	Shape: map[string]float64{"radius.control": 6, "radius.popover": 8, "radius.panel": 9},
}, {
	Name: "lamp",
	Tokens: map[string]string{
		"bg": "#0a0703", "ink": "#e8d7bc", "inkDim": "#96795a", "inkFaint": "#5d4a36",
		"panel": "#150f07", "panelAlt": "#1d150a", "panelInset": "#100b05",
		"edge": "#332614", "edgeSoft": "#241b0f", "titlebar": "#1b1409",
		"control": "#251b0f", "controlEdge": "#614826", "accent": "#8aa551", "crit": "#e55c2e",
	},
	Shape: map[string]float64{"radius.control": 9, "radius.popover": 11, "radius.panel": 12},
}, {
	Name: "harbour",
	Tokens: map[string]string{
		"bg": "#04070c", "ink": "#cfe0f0", "inkDim": "#6f90ad", "inkFaint": "#42607d",
		"panel": "#08121e", "panelAlt": "#0c1928", "panelInset": "#050d16",
		"edge": "#173350", "edgeSoft": "#0f2338", "titlebar": "#0a1826",
		"control": "#132a42", "controlEdge": "#3272a6", "accent": "#4a9cc4", "crit": "#b85cff",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name: "ash",
	Tokens: map[string]string{
		"bg": "#0a0908", "ink": "#d4cec7", "inkDim": "#8c847b", "inkFaint": "#575049",
		"panel": "#14120f", "panelAlt": "#1b1815", "panelInset": "#0f0d0b",
		"edge": "#2b2721", "edgeSoft": "#1e1b17", "titlebar": "#181512",
		"control": "#232019", "controlEdge": "#5a5146", "accent": "#6d988a", "crit": "#cd5349",
	},
	Shape: map[string]float64{"radius.control": 1, "radius.popover": 2, "radius.panel": 2},
}, {
	Name: "atrium",
	Tokens: map[string]string{
		"bg": "#eef1f5", "ink": "#151d27", "inkDim": "#4d6076", "inkFaint": "#8496aa",
		"panel": "#ffffff", "panelAlt": "#f4f7fa", "panelInset": "#f7f9fc",
		"edge": "#c6d2e0", "edgeSoft": "#dee6ef", "titlebar": "#ffffff",
		"control": "#ffffff", "controlEdge": "#a8bacd", "accent": "#d97210", "crit": "#c9202b",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name: "dune",
	Tokens: map[string]string{
		"bg": "#f7f3ec", "ink": "#1f1a13", "inkDim": "#6b6152", "inkFaint": "#9d9384",
		"panel": "#fffdf8", "panelAlt": "#f6f1e7", "panelInset": "#fbf8f2",
		"edge": "#d8cfbd", "edgeSoft": "#e8e1d3", "titlebar": "#fffdf8",
		"control": "#fffdf8", "controlEdge": "#bfb29a", "accent": "#1c6560", "crit": "#ba322d",
	},
	Shape: map[string]float64{"radius.control": 7, "radius.popover": 9, "radius.panel": 10},
}, {
	Name: "beacon",
	Tokens: map[string]string{
		"bg": "#edf3fb", "ink": "#0b1a2d", "inkDim": "#3a5d88", "inkFaint": "#7e9cc2",
		"panel": "#ffffff", "panelAlt": "#f1f7fd", "panelInset": "#f6f9fe",
		"edge": "#a9c6e6", "edgeSoft": "#cfe0f4", "titlebar": "#ffffff",
		"control": "#ffffff", "controlEdge": "#5f95d0", "accent": "#f0820a", "crit": "#db1624",
	},
	Shape: map[string]float64{"radius.control": 3, "radius.popover": 4, "radius.panel": 5},
}, {
	// cyan
	Name: "KERNEL",
	Neon: true,
	Tokens: map[string]string{
		"bg": "#02070c", "ink": "#5fd8ff", "inkDim": "#37a5cd", "inkFaint": "#206682",
		"panel": "#06131d", "panelAlt": "#051019", "panelInset": "#040d14",
		"edge": "#1d5573", "edgeSoft": "#16405a", "titlebar": "#0a1e2c",
		"control": "#0c2434", "controlEdge": "#2a6b8f", "accent": "#00d0ff", "crit": "#ff3355",
	},
}, {
	// green
	Name: "DAEMON",
	Neon: true,
	Tokens: map[string]string{
		"bg": "#020604", "ink": "#3dff7c", "inkDim": "#1fce58", "inkFaint": "#12813a",
		"panel": "#06140c", "panelAlt": "#051009", "panelInset": "#030b06",
		"edge": "#14532d", "edgeSoft": "#0e3b20", "titlebar": "#082015",
		"control": "#0a2418", "controlEdge": "#1f6b3e", "accent": "#00ff66", "crit": "#ff3355",
	},
}, {
	// amber
	Name: "WARDEN",
	Neon: true,
	Tokens: map[string]string{
		"bg": "#0a0602", "ink": "#ffc24d", "inkDim": "#cd9430", "inkFaint": "#82601f",
		"panel": "#1a1206", "panelAlt": "#140e05", "panelInset": "#0f0a03",
		"edge": "#5c4415", "edgeSoft": "#443310", "titlebar": "#241906",
		"control": "#2a1e08", "controlEdge": "#7a5a1c", "accent": "#ffaa00", "crit": "#ff3355",
	},
}, {
	// magenta
	Name: "ORACLE",
	Neon: true,
	Tokens: map[string]string{
		"bg": "#080208", "ink": "#ff5fd2", "inkDim": "#c93da0", "inkFaint": "#7c2664",
		"panel": "#1a0714", "panelAlt": "#140510", "panelInset": "#0e040b",
		"edge": "#5c1e4a", "edgeSoft": "#43163a", "titlebar": "#240a1c",
		"control": "#2b0c21", "controlEdge": "#8a2c6b", "accent": "#ff2fbf", "crit": "#ff3355",
	},
}, {
	// cyberpunk two-tone: pink towers over a cyan circuit floor (accent2)
	Name: "GHOST",
	Neon: true,
	Tokens: map[string]string{
		"bg": "#0a0512", "ink": "#5fe6ff", "inkDim": "#37b3d4", "inkFaint": "#236e86",
		"panel": "#150a20", "panelAlt": "#0f0718", "panelInset": "#0a0512",
		"edge": "#6d2b9e", "edgeSoft": "#451c68", "titlebar": "#1a0b26",
		"control": "#221033", "controlEdge": "#9b3fd0", "accent": "#ff2e97", "accent2": "#12e2ff",
		"crit": "#ff3355",
	},
}}

var neonShape = map[string]float64{"radius.control": 0, "radius.popover": 0, "radius.panel": 0}

var baseMetrics = map[string]float64{
	"control.height":     28,
	"control.padX":       12,
	"row.height":         26,
	"table.headerHeight": 28,
	"table.cellPadX":     10,
	"checkbox.size":      14,
	"slider.thumb":       7,
	"slider.track":       3,
	"dialog.titleHeight": 40,
	"space.pad":          8,
	"space.gap":          8,
	"focus.ring":         2,
}

func themeByName(name string) (theme, bool) {
	for _, t := range themes {
		if strings.EqualFold(t.Name, name) {
			return t, true
		}
	}
	return theme{}, false
}

func metricsFor(t theme) map[string]float64 {
	shape := t.Shape
	if t.Neon {
		shape = neonShape
	}
	m := make(map[string]float64, len(baseMetrics)+len(shape))
	for k, v := range baseMetrics {
		m[k] = v
	}
	for k, v := range shape {
		m[k] = v
	}
	return m
}

func panelRadius(t theme) float64 { return metricsFor(t)["radius.panel"] }

// accentRGB feeds the Gibson shader: u_c* tints the towers, u_c*2 the circuit
// floor. accent2 defaults to accent, so a theme with one accent tints both.
func accentRGB(name string) map[string]float64 {
	t, _ := themeByName(name)
	ch := func(hex string, i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		return float64(v) / 255.0
	}
	a, a2 := t.Tokens["accent"], t.Tokens["accent2"]
	if a2 == "" {
		a2 = a
	}
	return map[string]float64{
		"u_cr": ch(a, 1), "u_cg": ch(a, 3), "u_cb": ch(a, 5),
		"u_cr2": ch(a2, 1), "u_cg2": ch(a2, 3), "u_cb2": ch(a2, 5),
	}
}
