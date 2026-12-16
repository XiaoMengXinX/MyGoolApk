package app

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/diaglog"
)

// frostTransparencySetting chooses how clearly the frosted bars show what is
// behind them. The bars follow the slider as it moves; the choice is saved
// when it is let go.
func (a *App) frostTransparencySetting(cx *core.Scope) core.Node {
	value := func() float64 { return float64(frostTransparency(cx)) }
	slider := m3Slider(cx, "透明度", value, func() bool { return false },
		frostMinTransparency, frostMaxTransparency, frostTransparencyStep,
		func(v float64) { a.frostTransparency.Set(float32(v)) },
		func(v float64) {
			if t := float32(v); a.local.FrostTransparency != t {
				a.local.FrostTransparency = t
				a.saveLocalState()
				diaglog.Infof("appearance: frost_transparency=%.2f", t)
			}
		})
	slider.TestID = "frost-transparency"
	slider.ValueText = func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) }
	return column(core.Style{Padding: core.Edges{Top: 4, Right: 16, Bottom: 12, Left: 16}, Gap: 4}, "",
		row(core.Style{AlignItems: core.AlignCenter}, "",
			label("透明度", textBody, 400, "text-on-surface"), spacer,
			labelFunc(func() string { return fmt.Sprintf("%.0f%%", value()*100) }, textSecondary, 400, "text-on-surface-variant")),
		slider)
}
