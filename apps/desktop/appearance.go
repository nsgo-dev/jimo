package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// Every color the app draws itself, light then dark. Styles name them as theme
// colors, so an open window follows the appearance without being rebuilt.
var shades = map[string][2]core.Color{}

func shade(name string, light, dark core.Color) core.Color {
	name = "jimo-" + name
	shades[name] = [2]core.Color{light, dark}
	return core.ThemeColor(name)
}

var (
	paper     = shade("paper", core.RGB(0xffffff), core.RGB(0x1b1a19))
	surface   = shade("surface", core.RGB(0xf6f5f4), core.RGB(0x252422))
	line      = shade("line", core.RGB(0xe5e3df), core.RGB(0x3a3835))
	ink       = shade("ink", core.RGB(0x1a1a1a), core.RGB(0xf3f1ed))
	body      = shade("body", core.RGB(0x37352f), core.RGB(0xd8d5cf))
	muted     = shade("muted", core.RGB(0x787671), core.RGB(0xa09c94))
	accent    = shade("accent", core.RGB(0x5645d4), core.RGB(0xada1ff))
	lavender  = shade("lavender", core.RGB(0xe6e0f5), core.RGB(0x342e4d))
	linkBlue  = shade("link", core.RGB(0x0075de), core.RGB(0x74b4ff))
	selection = shade("selection", core.RGBA(0x5645d4, 0.16), core.RGBA(0xada1ff, 0.30))
	warning   = shade("warning", core.RGB(0xfff6e5), core.RGB(0x3b2d17))
	warningOn = shade("warning-on", core.RGB(0x834313), core.RGB(0xf3bf85))
	stale     = shade("stale", core.RGB(0x994516), core.RGB(0xf3bf85))
)

// The editor colors code by class, which cannot name the colors above.
var (
	codeComment  = codeShade("code-comment", 0x647164, 0x9aa79a)
	codeKeyword  = codeShade("code-keyword", 0x7836a8, 0xcf9df2)
	codeString   = codeShade("code-string", 0x146843, 0x86cfa5)
	codeNumber   = codeShade("code-number", 0xa1420b, 0xf0a878)
	codeName     = codeShade("code-name", 0x1e54a0, 0x8dbcf5)
	codeVariable = codeShade("code-variable", 0x9c3358, 0xf098b6)
)

func codeShade(name string, light, dark uint32) string {
	shade(name, core.RGB(light), core.RGB(dark))
	return fmt.Sprintf("text-[#%06x] dark:text-[#%06x]", light, dark)
}

// Pages are paper in either appearance, and so is what is marked on them.
var (
	sheet    = core.RGB(0xffffff)
	pageMark = core.RGBA(0x5645d4, 0.26)
)

// useTheme adds the app's colors to NSGo's theme, whose accent follows the
// system's. Light controls keep NSGo's colors; dark ones sit on the app's page.
func useTheme(cx *core.Scope) {
	cx.Effect(func() {
		cx.Env().AccentColor()
		cx.Untrack(func() {
			cx.SetTheme(nil)
			t := cx.Theme().Clone()
			for name, c := range shades {
				t.Light.SetColor(name, c[0])
				t.Dark.SetColor(name, c[1])
			}
			dark := func(name string) core.Color { return shades["jimo-"+name][1] }
			t.Dark.Background, t.Dark.Surface = dark("paper"), dark("surface")
			t.Dark.Text, t.Dark.TextMuted = dark("ink"), dark("muted")
			cx.SetTheme(t)
		})
	})
}

const appearanceKey = "appearance"

var appearances = map[string]core.Appearance{"": core.AppearanceSystem, "light": core.AppearanceLight, "dark": core.AppearanceDark}

func (d *desk) loadAppearance() {
	saved, _ := d.cx.Storage().GetItem(appearanceKey)
	if _, ok := appearances[saved]; !ok {
		saved = ""
	}
	d.appearance = core.NewSignal(d.cx, saved)
	d.cx.SetAppearance(appearances[saved])
}

func (w *workspace) setAppearance(name string) {
	w.desk.appearance.Set(name)
	w.cx.SetAppearance(appearances[name])
	if name == "" {
		w.cx.Storage().RemoveItem(appearanceKey)
	} else if err := w.cx.Storage().SetItem(appearanceKey, name); err != nil {
		w.message(err.Error())
	}
}

type appearanceChoice struct{ name, label string }

func (w *workspace) appearanceChoices() []appearanceChoice {
	m := w.msg()
	return []appearanceChoice{{"", m.AppearanceSystem()}, {"light", m.AppearanceLight()}, {"dark", m.AppearanceDark()}}
}

// It changes no document, so a dialog need not block it.
func (w *workspace) appearanceMenu() desktop.MenuItem {
	item := desktop.MenuItem{Label: w.msg().Appearance()}
	for _, c := range w.appearanceChoices() {
		item.Items = append(item.Items, desktop.MenuItem{Label: c.label, Checkable: true, Checked: w.desk.appearance.Get() == c.name, OnSelect: func() { w.setAppearance(c.name) }})
	}
	return item
}

func (w *workspace) appearanceSubmenu() core.Node {
	var items []core.Node
	for _, c := range w.appearanceChoices() {
		items = append(items, ui.MenuItem{TestID: "appearance-" + c.name, Text: c.label, Checked: func() bool { return w.desk.appearance.Get() == c.name }, OnSelect: func() { w.setAppearance(c.name) }})
	}
	return ui.Submenu{Text: w.msg().Appearance(), TestID: "appearance-menu", Icon: lucide.SunMoon, Children: items}
}
