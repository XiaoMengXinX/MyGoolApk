package app

import (
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestBannerLoopsInBothDirections(t *testing.T) {
	old := hoverable
	t.Cleanup(func() { hoverable = old })
	for _, name := range []string{"Desktop", "Touch"} {
		t.Run(name, func(t *testing.T) {
			hoverable = name == "Desktop"
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				cx.SetTheme(newTheme())
				a := &App{images: newImageStore(t.TempDir(), "")}
				return core.View{TestID: "banner", Children: []core.Node{a.bannerCard(cx, &backend.Card{Items: []backend.CardItem{
					{Title: "第一张轮播图"}, {Title: "第二张轮播图"}, {Title: "第三张轮播图"},
				}})}}
			}, nsgotest.Size(360, 400))
			const banner = "id:banner"
			check := func(want core.Points) {
				t.Helper()
				app.Settle()
				if got := app.Find(banner).Children[0].Children[0].Offset.X; got != want {
					t.Fatalf("banner offset = %g, want %g", got, want)
				}
			}
			check(360)
			if hoverable {
				app.Wheel(banner, core.Point{Y: -40}, core.Modifiers{})
				check(720)
				app.TouchpadScroll(banner, core.Point{}, core.Point{X: -100})
				check(1080)
				app.TouchpadScroll(banner, core.Point{}, core.Point{X: -100})
				check(360)
				app.TouchpadScroll(banner, core.Point{}, core.Point{X: 100})
				check(1080)
				// A swipe the whole way over the seam goes on to the original at once.
				for _, swipe := range []struct{ from, by, want core.Points }{{1080, -360, 360}, {360, 360, 1080}} {
					strip := app.Find(banner).Children[0].Children[0]
					before := len(strip.Scrolls)
					app.TouchpadScroll(banner, core.Point{}, core.Point{X: swipe.by / 2}, core.Point{X: swipe.by / 2})
					check(swipe.want)
					at := swipe.from
					for _, scroll := range strip.Scrolls[before:] {
						if scroll.Animated && absPoints(scroll.Point.X-at) > 361 {
							t.Errorf("swiping %v from %v swept from %v to %v", swipe.by, swipe.from, at, scroll.Point.X)
						}
						at = scroll.Point.X
					}
				}
			} else {
				app.Scroll(banner, 360)
				check(720)
				app.Scroll(banner, 360)
				check(1080)
				app.Scroll(banner, 360)
				check(360)
				app.Scroll(banner, -360)
				check(1080)
			}
			app.Resize(420, 400)
			check(1260)
		})
	}
}

func TestFullWidthRecommendationsFitTheirTitles(t *testing.T) {
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a := &App{images: newImageStore(t.TempDir(), "")}
		strip := func(title string) core.Node {
			return a.recommendationStrip(cx, &backend.Card{Kind: backend.CardScroll, Items: []backend.CardItem{{Title: title}}}, cardFullWidth)
		}
		return column(core.Style{}, "", strip("短标题"), strip("第一行\n第二行"))
	}, nsgotest.Size(390, 650))
	app.Settle()
	short := app.Find("role:button 短标题").WindowFrame()
	tall := app.Find("role:button 第一行\n第二行").WindowFrame()
	if short.Size.Height >= tall.Size.Height || tall.Origin.Y-short.Origin.Y > short.Size.Height+25 {
		t.Fatalf("strips should fit their text with 12pt padding: %v, %v", short, tall)
	}
}

func TestRecommendationStripReusesButtons(t *testing.T) {
	for _, kind := range []backend.CardKind{backend.CardEditorial, backend.CardScroll} {
		c := &backend.Card{Kind: kind}
		for i := range 20 {
			c.Items = append(c.Items, backend.CardItem{Title: "推荐" + strconv.Itoa(i)})
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			a := &App{images: newImageStore(t.TempDir(), "")}
			return core.View{TestID: "strip", Children: []core.Node{a.recommendationStrip(cx, c, cardInColumn)}}
		}, nsgotest.Size(384, 410))
		app.Settle()
		app.Find("role:button 推荐0")
		if len(app.QueryMounted("role:button 推荐19")) != 0 {
			t.Fatal("mounted the end of the strip before scrolling")
		}
		app.Scroll("id:strip", 5000)
		app.Settle()
		app.Find("role:button 推荐19")
	}
}

func TestCategoryTilesFollowChannelWidth(t *testing.T) {
	for _, count := range []int{7, 8} {
		c := &backend.Card{Kind: backend.CardTiles}
		for i := range count {
			c.Items = append(c.Items, backend.CardItem{Title: "分类" + strconv.Itoa(i+1)})
		}
		var enabled *core.Signal[bool]
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			enabled = core.NewSignal(cx, true)
			a := &App{cx: cx, images: newImageStore(t.TempDir(), ""), wideLayout: enabled}
			a.nav = a.newPageStack(cx)
			a.size = a.newSize(cx)
			return a.cardView(cx, func() backend.PageEntry { return backend.PageEntry{Kind: backend.EntryCard, Card: c} }, nil)
		}, nsgotest.Size(1222, 400))
		for _, w := range []core.Points{1222, 390, 840, 1600} {
			app.Resize(w, 400)
			settle(app)
			first := app.Find("role:button 分类1").WindowFrame()
			last := app.FindMounted("role:button 分类" + strconv.Itoa(count)).WindowFrame()
			end := last.Origin.X + last.Size.Width
			if w == 390 {
				if end <= w || first.Size.Width != first.Size.Height {
					t.Errorf("narrow strip no longer scrolls: %v %v", first, last)
				}
				continue
			}
			if first.Size.Height < 76 || first.Size.Height > 112 {
				t.Errorf("tile height at width %g: %v", w, first)
			}
			if first.Origin.Y != last.Origin.Y || absPoints(w-end-first.Origin.X) > 1 || absPoints(first.Size.Width-last.Size.Width) > 1 {
				t.Errorf("%d categories at %g: %v %v", count, w, first, last)
			}
		}
		app.Post(func() { enabled.Set(false) })
		settle(app)
		frame := app.Find("role:button 分类1").WindowFrame()
		if frame.Size.Width != frame.Size.Height {
			t.Errorf("original layout lost its square tiles: %v", frame)
		}
	}
}

func TestCategoryTilesBalanceShortAndWrappedRows(t *testing.T) {
	for _, count := range []int{1, 3, 8, 9, 17} {
		c := &backend.Card{Kind: backend.CardTiles}
		for i := range count {
			c.Items = append(c.Items, backend.CardItem{Title: "图片" + strconv.Itoa(i+10)})
		}
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			cx.SetTheme(newTheme())
			multiColumn.Provide(cx, func() bool { return true })
			a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
			return column(core.Style{Padding: core.Symmetric(0, cardInset)}, "", a.tilesCard(cx, c))
		}, nsgotest.Size(760, 640))
		for _, w := range []core.Points{760, 1600} {
			app.Resize(w, 640)
			settle(app)
			rows := map[core.Points]int{}
			for i := range count {
				f := app.Find("role:button 图片" + strconv.Itoa(i+10)).WindowFrame()
				rows[f.Origin.Y]++
				if f.Size.Width > 2*f.Size.Height+1 || f.Size.Width < 76 {
					t.Errorf("tile %d of %d at %g: %v", i, count, w, f)
				}
			}
			for _, n := range rows {
				if n == 1 && count > 1 || count <= 8 && n != count {
					t.Errorf("%d tiles at width %g: %v", count, w, rows)
					break
				}
			}
		}
	}
}

func TestChannelShortcutsAndNotesFollowLayout(t *testing.T) {
	var enabled *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		enabled = core.NewSignal(cx, true)
		multiColumn.Provide(cx, enabled.Get)
		a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
		card := func(c *backend.Card) core.Node {
			return a.cardView(cx, func() backend.PageEntry { return backend.PageEntry{Kind: backend.EntryCard, Card: c} }, nil)
		}
		return column(core.Style{}, "",
			card(&backend.Card{Kind: backend.CardTiles, Ratio: 2, Items: []backend.CardItem{{Title: "推广图"}}}),
			card(&backend.Card{Kind: backend.CardIcons, Items: []backend.CardItem{{Title: "品牌分类"}}}),
			card(&backend.Card{Kind: backend.CardIcons, Items: []backend.CardItem{{Title: "品牌专区", Subtitle: "专区说明"}}}),
			card(&backend.Card{Kind: backend.CardNote, Note: []backend.RichSpan{{Text: "交易须知"}}}))
	}, nsgotest.Size(1000, 500))
	for _, wide := range []bool{true, false} {
		app.Post(func() { enabled.Set(wide) })
		settle(app)
		banner := app.Find("role:button 推广图").WindowFrame()
		if banner.Size.Width != 104 || banner.Size.Height != 52 {
			t.Errorf("banner lost its ratio: %v", banner)
		}
		btn := app.Find("role:button 品牌分类").WindowFrame()
		if (btn.Size.Width > 500) != wide {
			t.Errorf("shortcut at wide=%t: %v", wide, btn)
		}
		app.Find("text:专区说明")
		want := textBody
		if wide {
			want = textSecondary
		}
		if got := app.Find("text:交易须知").TextStyle.Font.Size; core.Points(got) != want {
			t.Errorf("note size at wide=%t: %g", wide, got)
		}
	}
}

func TestPageLogName(t *testing.T) {
	for raw, want := range map[string]string{
		"V11_VERTICAL_TOPIC": "V11_VERTICAL_TOPIC",
		"/page?url=%2Fproduct%2FcategoryDetailList%3Ftype%3Dcategory%26id%3D1000": "/product/categoryDetailList",
		backend.HeadlineURL:         "头条",
		homeHotURL:                  "热榜 V9_HOME_TAB_RANKING",
		backend.DigitalHomeURL:      "数码 V10_DIGITAL_HOME",
		"/page?url=IOS_FIND_ERSHOU": "二手 IOS_FIND_ERSHOU",
		"/page?url=V11_FIND_COOLPIC&keywords=private": "V11_FIND_COOLPIC",
		backend.TradeListURL("123", "private"):        "/feed/ershouList",
		backend.CollectionURLPrefix + "private":       "collection",
		"/page?url=%23%2Fsearch%3Fkeywords%3Dprivate": "page",
		"https://example.org/private?token=secret":    "page",
	} {
		if got := pageLogName(raw); got != want {
			t.Errorf("pageLogName(%q) = %q, want %q", raw, got, want)
		}
	}
}
