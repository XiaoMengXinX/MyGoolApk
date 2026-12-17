package app

import (
	"context"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestNewsPicturesHaveVisibleFrames(t *testing.T) {
	// Two pictures show as one beside the headline; a row needs three.
	for count, want := range map[int]int{1: 1, 2: 1, 3: 3, 5: 3} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			entry := backend.PageEntry{Kind: backend.EntryNews, Title: "新闻标题", Feed: &backend.Feed{Images: make([]backend.Image, count)}}
			app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
				a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
				return core.View{TestID: "news", Children: []core.Node{a.newsCard(cx, func() backend.PageEntry { return entry })}}
			}, nsgotest.Size(400, 800))
			var pictures []*nsgotest.View
			var visit func(*nsgotest.View)
			visit = func(v *nsgotest.View) {
				if v.Kind == nsgotest.KindImage {
					pictures = append(pictures, v)
				}
				for _, child := range v.Children {
					visit(child)
				}
			}
			visit(app.Find("news"))
			if len(pictures) != want {
				t.Fatalf("got %d pictures, want %d", len(pictures), want)
			}
			for _, picture := range pictures {
				if picture.Frame.Size.Width <= 0 || picture.Frame.Size.Height <= 0 {
					t.Errorf("picture has an empty frame: %+v", picture.Frame)
				}
				if w, h := picture.Frame.Size.Width, picture.Frame.Size.Height; w < h*1.3 || w > h*1.4 {
					t.Errorf("picture frame is not 4:3: %+v", picture.Frame)
				}
			}
		})
	}
}

type newsPage struct{ *fakeBackend }

func (b newsPage) PageEntries(ctx context.Context, q backend.PageQuery) (backend.PageEntriesResult, error) {
	if q.URL != backend.HeadlineURL {
		return b.fakeBackend.PageEntries(ctx, q)
	}
	banner := &backend.Card{Kind: backend.CardBanner, Ratio: 3, Items: []backend.CardItem{{Title: "新闻横幅"}}}
	r := backend.PageEntriesResult{Entries: []backend.PageEntry{{ID: "banner", Kind: backend.EntryCard, Card: banner}}}
	for i, n := range []int{2, 1, 0, 3, 1, 2} {
		id := strconv.Itoa(i + 1)
		r.Entries = append(r.Entries, backend.PageEntry{ID: id, Kind: backend.EntryNews, Title: "新闻" + id,
			Feed: &backend.Feed{ID: id, Images: make([]backend.Image, n)}})
	}
	return r, nil
}

func TestWideNewsAdaptsToPane(t *testing.T) {
	b := newsPage{newFakeBackend()}
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := writeLocalState(cx.DataDir(), localState{WideLayout: true}); err != nil {
			t.Fatal(err)
		}
		return Root(func(string, string, backend.DeviceProfile) (backend.Backend, error) { return b, nil })(cx)
	}, nsgotest.Size(1302, 960), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	for _, w := range []core.Points{1302, 420, 1302} {
		app.Resize(w, 960)
		settle(app)
		banner := app.Find("role:button 新闻横幅").WindowFrame()
		a := app.Find("text:新闻1").WindowFrame()
		b := app.Find("text:新闻2").WindowFrame()
		if w == 420 {
			if a.Origin.Y < banner.Origin.Y+banner.Size.Height || b.Origin.Y < a.Origin.Y+100 {
				t.Errorf("narrow news overlaps: %v %v %v", banner, a, b)
			}
		} else if banner.Size.Width > 460 || a.Origin.X < banner.Origin.X+banner.Size.Width || b.Origin.X < a.Origin.X+300 {
			t.Errorf("news did not use three columns: %v %v %v", banner, a, b)
		}
	}
}

func TestDesktopCardGridsWrap(t *testing.T) {
	items := make([]backend.CardItem, 8)
	for i := range items {
		items[i].Title = "专题" + strconv.Itoa(i+1)
	}
	var enabled *core.Signal[bool]
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		enabled = core.NewSignal(cx, true)
		multiColumn.Provide(cx, enabled.Get)
		a := &App{cx: cx, images: newImageStore(t.TempDir(), "")}
		return a.imageGridCard(cx, &backend.Card{Items: items})
	}, nsgotest.Size(1200, 900))
	for _, w := range []core.Points{1200, 400, 1200} {
		app.Resize(w, 900)
		settle(app)
		first := app.Find("role:button 专题1").WindowFrame()
		third := app.Find("role:button 专题3").WindowFrame()
		if (first.Origin.Y == third.Origin.Y) != (w == 1200) || first.Size.Width > 310 || first.Size.Width == 0 {
			t.Errorf("grid at %v: %v %v", w, first, third)
		}
	}
	app.Post(func() { enabled.Set(false) })
	settle(app)
	if app.Find("role:button 专题3").WindowFrame().Origin.Y <= app.Find("role:button 专题1").WindowFrame().Origin.Y {
		t.Error("disabling the wide layout should restore the two-column grid")
	}
}
