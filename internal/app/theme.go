package app

import "github.com/nsgo-dev/nsgo/core"

// The type scale keeps four sizes; weight and color carry the rest of the
// hierarchy. They are the Material 3 title-large, body-large, body-medium
// and body-small roles.
const (
	textTitle     core.Points = 22
	textBody      core.Points = 16
	textSecondary core.Points = 14
	textCaption   core.Points = 12
)

// Line heights follow the Material 3 type scale for those sizes.
func lineHeight(size core.Points) core.Points {
	switch size {
	case textTitle:
		return 28
	case textBody:
		return 24
	case textSecondary:
		return 20
	default:
		return 16
	}
}

// feedLineHeight is the line of a post's text, which reads at length: as
// airy as the official client's.
const feedLineHeight core.Points = 27

// Comments read in short runs at the secondary size, spaced as the official
// client's: its comment lines are about 27dp apart and its nested reply rows
// about 29dp, with the row gap.
const (
	commentLineHeight core.Points = 26
	threadLineHeight  core.Points = 22
)

// textZoom is the in-app text size over the one the system sets. The tree
// is built again when it changes (textScaled), so styles read it as they are
// made.
var textZoom float32 = 1

// zoomed is a text length at the in-app text size.
func zoomed(p core.Points) core.Points { return p * core.Points(textZoom) }

// text styles a run of text of size and weight.
func textStyle(size core.Points, weight core.FontWeight) core.Style {
	return core.Style{FontSize: zoomed(size), LineHeight: zoomed(lineHeight(size)), FontWeight: weight}
}

// inkShift is how far above the middle of its line the characters of Chinese
// text of size show. A line is centered on its font's ascent and descent,
// and where an ideograph's ink lies between them is the font's design, which
// the platform's text metrics do not tell: PingFang, on Apple's systems,
// draws it above the baseline and leaves the room for descenders empty, by
// 0.0875 em as measured on an iPhone; Android's Noto Sans CJK centers it.
// Padding with the shift added above and taken off below centers the
// characters themselves.
func inkShift(cx *core.Scope, size core.Points) core.Points {
	switch cx.Env().OS() {
	case core.OSIOS, core.OSMacOS:
		return 0.0875 * zoomed(size)
	}
	return 0
}

// newTheme is the Material 3 theme of the app: its color roles are named
// colors of the palette, so classes such as "bg-surface-container-high" and
// "text-on-surface-variant" follow the light and dark appearance.
func newTheme() *core.Theme { return themeWith(nil) }

func themeWith(overrides []schemeRole) *core.Theme {
	t := core.DefaultTheme().Clone()
	for _, role := range schemeRoles {
		t.Light.SetColor(role.name, role.light)
		t.Dark.SetColor(role.name, role.dark)
	}
	for _, role := range overrides {
		t.Light.SetColor(role.name, role.light)
		t.Dark.SetColor(role.name, role.dark)
	}
	for _, p := range []*core.Palette{&t.Light, &t.Dark} {
		role := func(name string) core.Color { c, _ := p.Color(name); return c }
		p.Background = role("surface")
		p.Surface = role("surface-container") // the native navigation bar's
		p.SurfaceHover = role("surface-container-low")
		p.SurfacePressed = role("surface-container")
		p.Border = role("outline-variant")
		p.Text = role("on-surface")
		p.TextMuted = role("on-surface-variant")
		p.Accent = role("primary")
		p.AccentText = role("on-primary")
		p.AccentHover = p.AccentText.Faded(0.08).Over(p.Accent)
		p.AccentPressed = p.AccentText.Faded(0.12).Over(p.Accent)
		p.Selection = role("secondary-container")
		p.Focus = p.Accent
		p.Scrollbar = role("outline")
		p.SetColor("accent-container", role("secondary-container"))
		p.Danger = role("error")
	}
	// The stars of ratings are gold, as the official client's.
	t.Light.SetColor("star", core.RGB(0xF5A623))
	t.Dark.SetColor("star", core.RGB(0xFFC94D))
	return t
}

// textSizes are the in-app text sizes the appearance settings offer.
var textSizes = []struct {
	name  string
	scale float32
}{{"小", 0.9}, {"标准", 1}, {"大", 1.15}, {"特大", 1.3}}

// textScaled builds view at the chosen text size. A chosen size replaces the
// system's, which the framework applies on top, so the zoom divides it out.
// Text styles are set as the tree is built: a new size builds it again, the
// pages on the stack included.
func (a *App) textScaled(cx *core.Scope, view func(*core.Scope) core.Node) core.Node {
	env := cx.Env()
	return core.Dynamic(func(cx *core.Scope) core.Node {
		textZoom = 1
		if s := a.textScale.Get(); s > 0 {
			textZoom = s / env.FontScale()
		}
		return view(cx)
	})
}
