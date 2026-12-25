package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestTileNamesStayInTheirTilesInLargeText(t *testing.T) {
	for _, kind := range []backend.CardKind{backend.CardAvatars, backend.CardTopicStrip, backend.CardIcons, backend.CardLogos} {
		names := []string{"ColorOS17", "一加15", "人像摄影", "ExtraordinarilyLongName", "全部"}
		card := &backend.Card{Kind: kind, Inset: true}
		for _, name := range names {
			card.Items = append(card.Items, backend.CardItem{Title: name, URL: "#/" + name})
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			a := &App{cx: cx, size: core.NewMemo(cx, func() sizeClass { return compact }), images: newImageStore(t.TempDir(), "")}
			return a.cardView(cx, func() backend.PageEntry { return backend.PageEntry{Kind: backend.EntryCard, Card: card} }, nil)
		}, nsgotest.Size(360, 720), nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, FontScale: 1.45}))
		for _, name := range names {
			text := app.QueryMounted("text:" + name)[0]
			tile := app.QueryMounted("role:button " + name)[0]
			if a, b := text.WindowFrame(), tile.WindowFrame(); a.Origin.X < b.Origin.X-0.5 || a.Origin.X+a.Size.Width > b.Origin.X+b.Size.Width+0.5 {
				t.Errorf("card %v: %s spans %v outside its tile %v", kind, name, a, b)
			}
		}
	}
}

func TestSearchHintShrinksIntoItsBar(t *testing.T) {
	for _, tc := range []struct {
		hint    string
		shrinks bool
	}{{"酷安优惠券", false}, {"我的2026年度总结", true}} {
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			a := &App{cx: cx, searchKeyword: core.NewSignal(cx, tc.hint), hideHotSearches: core.NewSignal(cx, false)}
			return row(core.Style{Width: core.Pt(168), Height: core.Pt(40), AlignItems: core.AlignCenter}, "", a.searchHint(cx, textBody))
		}, nsgotest.Environment(core.Environment{OS: core.OSAndroid, Idiom: core.IdiomPhone, FontScale: 1.45}))
		app.Settle()
		text := app.Find("text:" + tc.hint).WindowFrame()
		full := lineHeight(textBody) * 1.45
		if shrunk := text.Size.Height < full-0.5; shrunk != tc.shrinks || absPoints(text.Origin.Y+text.Size.Height/2-20) > 0.5 {
			t.Errorf("%s: line at %v, full height %v", tc.hint, text, full)
		}
	}
}
