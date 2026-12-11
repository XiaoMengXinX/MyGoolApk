package app

import (
	"math"
	"runtime"

	"github.com/nsgo-dev/nsgo/core"
)

// The type scale keeps four sizes, and comments take commentSize between the
// two body sizes; weight and color carry the rest of the hierarchy. They are
// the Material 3 title-large, body-large, body-medium and body-small roles.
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
	case commentSize:
		return 22
	case textSecondary:
		return 20
	default:
		return 16
	}
}

// feedLineHeight is the line of a post's text, which reads at length: as
// airy as the official client's.
const feedLineHeight core.Points = 27

// Comments are a size between the post's text and the secondary size, as the
// official client's: 15 against its post text's 16 and nested replies' 14,
// with lines about 27dp apart and nested reply rows about 29dp, with the row
// gap.
const (
	commentSize       core.Points = 15
	commentLineHeight core.Points = 27
	threadLineHeight  core.Points = 22
)

// textZoom is the in-app text size over the one the system sets. The tree
// is built again when it changes (textScaled), so styles read it as they are
// made.
var textZoom float32 = 1

// zoomed is a text length at the in-app text size.
func zoomed(p core.Points) core.Points { return p * core.Points(textZoom) }

// effectiveTextScale is the combined in-app and system text scale rendered on
// screen (zoomed(1) * env.FontScale()). Native controls that bypass core.Text
// multiply their base font sizes by this factor to stay matched with core.Text.
func effectiveTextScale(cx *core.Scope) core.Points {
	scale := cx.Env().FontScale()
	if scale <= 0 {
		scale = 1
	}
	return zoomed(1) * core.Points(scale)
}

// scaledPillHeight returns a capsule height that keeps at least minH at normal
// text sizes and grows with the effective text scale so larger text fits cleanly.
func scaledPillHeight(cx *core.Scope, lineH, minH, padY core.Points) core.Points {
	return max(minH, core.Points(math.Ceil(float64(lineH*effectiveTextScale(cx))))+padY)
}

// text styles a run of text of size and weight.
func textStyle(size core.Points, weight core.FontWeight) core.Style {
	return core.Style{FontSize: zoomed(size), LineHeight: zoomed(lineHeight(size)), FontWeight: weight}
}

func postHeadingStyle(level int) core.Style {
	size, height := textBody, feedLineHeight
	switch level {
	case 1:
		size, height = 28, 36
	case 2:
		size, height = 25, 32
	case 3:
		size, height = textTitle, lineHeight(textTitle)
	}
	return core.Style{FontSize: zoomed(size), LineHeight: zoomed(height), FontWeight: 600}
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

// emojiLift is how far an inline emoji in text of size rises from where
// VerticalAlignMiddle puts its middle, half the x-height above the baseline,
// to the middle of the ideographs, as measured: PingFang draws them 0.06 em
// higher on iOS and macOS, Noto Sans CJK 0.09 em on Android, Microsoft YaHei
// 0.08 em on Windows. Other fonts, as a vendor's, may differ a little.
func emojiLift(size core.Points) core.Points {
	switch runtime.GOOS {
	case "ios", "darwin":
		return 0.06 * zoomed(size)
	case "android":
		return 0.09 * zoomed(size)
	case "windows":
		return 0.08 * zoomed(size)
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
		p.Selection = role("primary-container")
		p.Focus = p.Accent
		p.Scrollbar = role("outline")
		p.SetColor("accent-container", role("primary-container"))
		p.Danger = role("error")
	}
	// The stars of ratings are gold, as the official client's.
	t.Light.SetColor("star", core.RGB(0xF5A623))
	t.Dark.SetColor("star", core.RGB(0xFFC94D))
	return t
}
