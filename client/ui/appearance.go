package ui

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	mygoui "github.com/egoist/mygo/ui"
)

// colors are one palette in one appearance, those of the old web page.
type colors struct{ bg, surface, text, muted, border, hairline, primary, onPrimary, soft, conflict, danger string }

// paletteColors has the light and the dark colors of each palette. Kalium has the brand colors of
// kaliumsoft, and the conflict and danger colors of mint.
var paletteColors = map[string][2]colors{
	"mint": {
		{"#f6f8fa", "#ffffff", "#17202b", "#5b6878", "#d5dde6", "#e4e9ef", "#1d7a5f", "#ffffff", "#e3f3ec", "#a23e2b", "#b3261e"},
		{"#0b1017", "#111a25", "#e8edf5", "#91a0b3", "#2a3749", "#1e2a3a", "#92d8bd", "#10251e", "#16302a", "#f0b5a5", "#ffb4a8"},
	},
	"kalium": {
		{"#efe4fc", "#ffffff", "#17122b", "#544e6b", "#cdb9e6", "#e0cdf7", "#2233a6", "#ffffff", "#e0cdf7", "#a23e2b", "#b3261e"},
		{"#17122b", "#221b3d", "#efe4fc", "#b8afd1", "#453b66", "#372d5a", "#c9a4f4", "#17122b", "#2b2348", "#f0b5a5", "#ffb4a8"},
	},
}

func windowTheme(c colors, dark bool) *mygoui.Theme {
	t := mygoui.LightTheme()
	if dark {
		t = mygoui.DarkTheme()
	}
	t = t.WithAccent(style.Hex(c.primary))
	t.AccentText = style.Hex(c.onPrimary)
	t.Background, t.Surface = style.Hex(c.bg), style.Hex(c.surface)
	t.SurfaceHover, t.SurfacePressed = style.Hex(c.soft), style.Hex(c.hairline)
	t.Text, t.TextMuted = style.Hex(c.text), style.Hex(c.muted)
	t.Border = style.Hex(c.border)
	t.Warning, t.Danger = style.Hex(c.conflict), style.Hex(c.danger)
	return t
}

// applyAppearance shows the window in the chosen palette, and in the appearance of the theme:
// "system" follows the desktop.
func applyAppearance(c *mygoui.Context, theme, palette string) {
	p, ok := paletteColors[palette]
	if !ok {
		p = paletteColors["mint"]
	}
	light, dark := windowTheme(p[0], false), windowTheme(p[1], true)
	c.SetThemes(light, dark) // follows the desktop until a theme is set
	switch theme {
	case "light":
		c.SetTheme(light)
	case "dark":
		c.SetTheme(dark)
	}
}

// appearanceChoices are the Theme and Palette settings.
func appearanceChoices(m *model) {
	row := func(title string, value *mygoui.Signal[string], choices [][2]string, save func(string) error, read func() (string, error)) {
		mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12), style.Align(style.Center)).Children(func() {
			mygoui.Text(title)
			mygoui.RadioGroup(func() {
				mygoui.Row().Style(style.Direction(style.Horizontal), style.Gap(12)).Children(func() {
					for _, c := range choices {
						mygoui.Radio(value, c[0], c[1]).OnChange(func() {
							if err := save(value.Get()); err != nil {
								mygo.Dialog.Error(title, err.Error())
								saved, _ := read()
								value.Set(saved)
							}
							applyAppearance(mygoui.Current(), m.theme.Get(), m.palette.Get())
						})
					}
				})
			}).Label(title)
		})
	}
	row("Theme", m.theme, [][2]string{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}}, service.SetTheme, service.Theme)
	row("Palette", m.palette, [][2]string{{"mint", "Mint"}, {"kalium", "Kalium"}}, service.SetPalette, service.Palette)
}
