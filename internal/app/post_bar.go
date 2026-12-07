package app

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const iosPostActionsComponent = "ios-post-actions"

func IOSPostActionsComponent() nsgo.Option {
	return nsgo.Component(iosPostActionsComponent, newIOSPostActions)
}

type postBarAction struct {
	glyph, selectedGlyph *symbol
	name, selectedName   string
	selected             func() bool
	count                func() int
	press                func()
}

func (a postBarAction) appearance(normalInk string) (*symbol, string, string) {
	if a.selected != nil && a.selected() {
		return a.selectedGlyph, a.selectedName, "text-primary"
	}
	return a.glyph, a.name, normalInk
}

func (d *detail) postBarActions(cx *core.Scope) [4]postBarAction {
	feed := d.feed.Get
	return [4]postBarAction{
		{glyph: &symbols.FavoriteOutline, selectedGlyph: &symbols.Favorite, name: "点赞", selectedName: "取消点赞",
			selected: core.NewMemo(cx, func() bool { return feed().Liked }).Get,
			count:    func() int { return feed().Stats.Likes }, press: d.toggleLike},
		{glyph: &symbols.Comment, name: "跳到评论区", count: func() int {
			f := feed()
			if f.Kind == backend.PostQuestion {
				return f.Answers
			}
			return f.Stats.Comments
		}, press: func() {
			if d.jumpToComments != nil {
				d.jumpToComments()
			}
		}},
		{glyph: &symbols.BookmarkOutline, selectedGlyph: &symbols.Bookmark, name: "收藏", selectedName: "收藏",
			selected: core.NewMemo(cx, func() bool { return feed().Favorited || d.a.locallySaved(feed().ID) }).Get,
			count:    func() int { return feed().Stats.Favorites }, press: d.openFavorite},
		{glyph: &symbols.Share, name: "转发", count: func() int { return feed().Stats.Forwards }, press: d.share.open},
	}
}

type iosPostActionSpec struct {
	label  string
	button nativeMenuButtonSpec
}

func nativePostActions(cx *core.Scope, style core.Style, actions [4]postBarAction) core.Node {
	// The buttons share one interactive glass surface. Their labels and
	// symbols are UIKit content within it.
	style.Width = core.Pt(4*44 + 3*2 + 2*8)
	return core.Native{Component: iosPostActionsComponent, Style: style,
		PropsFunc: func() map[string]any {
			var specs [4]iosPostActionSpec
			for i, act := range actions {
				glyph, name, ink := act.appearance("text-on-surface")
				specs[i] = iosPostActionSpec{label: name, button: nativeMenuButtonSpec{
					Style: "plain", Stacked: true, Icon: postBarSymbol(glyph),
					Title: formatCount(act.count()), FontSize: float64(11 * effectiveTextScale(cx)),
					Ink: nativeGlassInk(cx, ink),
				}}
			}
			return map[string]any{"actions": specs}
		},
		OnEvent: func(name string, data any) {
			if name == "press" {
				actions[data.(int)].press()
			}
		},
	}
}

func postBarSymbol(glyph *symbol) string {
	switch glyph {
	case &symbols.Favorite:
		return "heart.fill"
	case &symbols.FavoriteOutline:
		return "heart"
	case &symbols.Comment:
		return "bubble"
	case &symbols.Bookmark:
		return "bookmark.fill"
	case &symbols.BookmarkOutline:
		return "bookmark"
	default:
		return menuSymbol(glyph)
	}
}
