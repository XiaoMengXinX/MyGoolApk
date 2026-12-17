package app

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// richOptions styles one rich paragraph.
type richOptions struct {
	size              core.Points
	lineHeight        core.Points // of the size's own without one
	class             string      // text color
	maxLines          int
	selectable        bool
	preview           bool // a card opens as one target, including the text in its preview
	alignAuthorBadges bool
	openLink          func(backend.RichSpan) bool
	press             func()             // runs on a press outside the links, which the text would otherwise take
	lead              func() []core.Span // leads the text's first line, as a hot comment's likes do
	hold              func()             // runs on a long press
}

type inlineEmoji struct {
	image   core.Image
	ref     core.Ref
	visible *core.Signal[bool]
}

type previewEmoji struct {
	emoji  *inlineEmoji
	offset int
}

// CoreText can return a position for an attachment after the ellipsis.
// Check that it has a visible text range at the position where it was placed.
func (e previewEmoji) showAt(text *core.Ref, origin core.Point, pixel core.Points) bool {
	frame, ok := e.emoji.ref.Bounds()
	if !ok {
		return false
	}
	x := frame.Origin.X - origin.X
	y := frame.Origin.Y - origin.Y + frame.Size.Height/2
	for _, box := range text.TextRangeBoxes(e.offset, e.offset+1) {
		if x >= box.Origin.X-pixel && x <= box.Origin.X+pixel &&
			box.Size.Width+pixel >= frame.Size.Width &&
			y >= box.Origin.Y && y <= box.Origin.Y+box.Size.Height {
			return true
		}
	}
	return false
}

// richText renders what get reads as one paragraph, falling back to the
// plain content when a feed carried no markup. Topics, mentions and links
// take the primary color and open in the app or the system browser; emoji
// are pictures from the app's resources, a little taller than the text.
func (a *App) richText(cx *core.Scope, get func() ([]backend.RichSpan, string), o richOptions) core.Node {
	style := textStyle(o.size, 400)
	if o.lineHeight > 0 {
		style.LineHeight = zoomed(o.lineHeight)
	}
	// The text takes touches only within its own box: it does not clip its
	// content, and Android would hand it touches meant for what is before it.
	return core.View{Style: core.Style{Overflow: core.Hidden}, Children: []core.Node{a.richTextNode(cx, get, o, style)}}
}

func (a *App) richTextNode(cx *core.Scope, get func() ([]backend.RichSpan, string), o richOptions, style core.Style) core.Node {
	emoji := map[string][]*inlineEmoji{}
	var authorBadges []*inlineAuthorBadge
	var textRef *core.Ref
	var positioned []previewEmoji
	os := cx.Env().OS()
	if o.maxLines > 0 && (os == core.OSIOS || os == core.OSMacOS) {
		textRef = &core.Ref{}
	}
	var onTextLayout func([]core.TextLine)
	if o.alignAuthorBadges || textRef != nil {
		onTextLayout = func([]core.TextLine) {
			ratio := cx.Env().PixelRatio()
			if o.alignAuthorBadges {
				for _, badge := range authorBadges {
					badge.alignToPixel(ratio)
				}
			}
			if len(positioned) > 0 {
				frame, _ := textRef.Bounds()
				for _, p := range positioned {
					p.emoji.visible.Set(p.showAt(textRef, frame.Origin, 1/core.Points(ratio)))
				}
			}
		}
	}
	// Only a text with something to do on a long press hears one: a text
	// that listens takes the drags over it from the pages that swipe.
	// A hold is a touch's way to a menu; a desktop's is a secondary click.
	var hold func(core.PressEvent)
	if o.hold != nil && !hoverable {
		hold = func(core.PressEvent) { o.hold() }
	}
	var press func(core.PressEvent)
	if o.press != nil {
		press = func(core.PressEvent) { o.press() }
	}
	return core.Text{
		Class:        o.class,
		Style:        style,
		Ref:          textRef,
		MaxLines:     o.maxLines,
		Selectable:   selectable(o.selectable),
		OnPress:      press,
		OnLongPress:  hold,
		OnTextLayout: onTextLayout,
		SpansFunc: func() []core.Span {
			positioned = positioned[:0]
			used := map[string]int{}
			badgeCount := 0
			spans, fallback := get()
			if len(spans) == 0 {
				return []core.Span{{Content: fallback}}
			}
			out := make([]core.Span, 0, len(spans))
			offset := 0
			add := func(span core.Span) {
				out = append(out, span)
				if textRef != nil {
					if span.Attachment == nil {
						offset += textUnits(span.Content)
					} else {
						offset++ // The layout uses a single U+FFFC for each attachment.
					}
				}
			}
			if o.lead != nil {
				for _, span := range o.lead() {
					add(span)
				}
			}
			for _, sp := range spans {
				sp := sp
				switch sp.Kind {
				case backend.SpanAuthor:
					if badgeCount == len(authorBadges) {
						authorBadges = append(authorBadges, newInlineAuthorBadge(cx, o.size))
					}
					badge := authorBadges[badgeCount]
					badgeCount++
					add(core.Span{Content: "\u202f"})
					add(core.Span{Content: sp.Text, Attachment: &badge.view,
						Style: core.Style{VerticalAlign: core.VerticalAlignMiddle}})
				case backend.SpanEmoji:
					if sp.Name != "" {
						size := zoomed(o.size) * 1.25
						// The picture is the same view each time the spans are made
						// again, as it is the same pointer: new ones are laid out in
						// the corner of the text until its next layout.
						n := used[sp.Name]
						used[sp.Name]++
						if n >= len(emoji[sp.Name]) {
							e := &inlineEmoji{image: core.Image{
								Source: core.ImageSource{URI: "asset:emoji/" + sp.Name + ".png"},
								// Bundled and small, it shows at once rather than fading in.
								FadeDuration: time.Millisecond,
								Style: core.Style{Width: core.Pt(size), Height: core.Pt(size),
									Transform: core.Transform{TranslateY: -emojiLift(o.size), Scale: 1}},
							}}
							if textRef != nil {
								e.visible = core.NewSignal(cx, false)
								e.image.Ref = &e.ref
								e.image.StyleFunc = func() core.Style {
									if !e.visible.Get() {
										return core.Style{Visibility: core.VisibilityHidden}
									}
									return core.Style{}
								}
							}
							emoji[sp.Name] = append(emoji[sp.Name], e)
						}
						e := emoji[sp.Name][n]
						if textRef != nil {
							positioned = append(positioned, previewEmoji{emoji: e, offset: offset})
						}
						add(core.Span{Content: sp.Text, Attachment: &e.image,
							Style: core.Style{VerticalAlign: core.VerticalAlignMiddle}})
						continue
					}
					add(core.Span{Content: sp.Text})
				case backend.SpanTopic, backend.SpanUser, backend.SpanLink:
					if sp.Text == "" {
						continue
					}
					span := core.Span{Content: sp.Text}
					if !o.preview {
						span.Class = "text-primary"
					}
					if !o.preview && sp.URL != "" {
						span.OnPress = func(core.PressEvent) {
							if o.openLink == nil || !o.openLink(sp) {
								a.openRichSpan(cx, sp)
							}
						}
					}
					add(span)
				default:
					if sp.Text != "" {
						add(core.Span{Content: sp.Text})
					}
				}
			}
			return out
		},
	}
}

// plainRich is richText for a post's own text.
func (a *App) feedRich(cx *core.Scope, get func() backend.Feed, o richOptions) core.Node {
	return a.richText(cx, func() ([]backend.RichSpan, string) { f := get(); return f.Rich, f.Content }, o)
}

// mentionSpan is the clickable name of an account at the start of a
// nested reply.
func mentionSpan(u backend.Author) backend.RichSpan {
	if u.ID == "" {
		return backend.RichSpan{Kind: backend.SpanText, Text: displayName(u.Name)}
	}
	return backend.RichSpan{Kind: backend.SpanUser, Text: displayName(u.Name), URL: "/u/" + u.ID}
}

// resolveAppLink accepts native routes and pages on the Coolapk website.
func resolveAppLink(raw string) backend.LinkTarget {
	target := backend.ResolveLink(raw)
	if target.Kind != backend.LinkExternal {
		return target
	}
	if showsInApp(raw) {
		return backend.LinkTarget{URL: raw}
	}
	return backend.LinkTarget{}
}

func (a *App) openAppLink(target backend.LinkTarget) {
	// The viewer is over the pages, and would hide the one the link opens.
	a.closeViewer()
	if !a.openInApp(target) && target.URL != "" {
		a.openWebPage("", target.URL)
	}
}

// openRichSpan follows a topic, mention or link.
func (a *App) openRichSpan(cx *core.Scope, sp backend.RichSpan) { a.openURL(sp.URL) }

// openURL opens what a link leads to: in the app where it has a page, else
// in the browser.
func (a *App) openURL(raw string) {
	if target := backend.ResolveLink(raw); !a.openInApp(target) && target.URL != "" {
		a.openWeb(target.URL)
	}
}

// openInApp shows the page of a link that has one, and reports whether it did.
func (a *App) openInApp(target backend.LinkTarget) bool {
	switch target.Kind {
	case backend.LinkFeed:
		a.nav.Push(route{kind: routeFeed, id: target.Param, replyID: target.ReplyID})
	case backend.LinkUser:
		a.openUser(backend.Author{ID: target.Param})
	case backend.LinkTopic:
		a.openTopic(target.Param)
	case backend.LinkTopicWriter:
		a.openTopicWriter(target.Param)
	case backend.LinkProduct:
		a.openTarget(&backend.Target{ID: target.Param, Title: target.Title, Product: true})
	case backend.LinkPage:
		a.openList(target.Title, target.Param)
	case backend.LinkEvent:
		a.push(routeEvent, target.Param)
	case backend.LinkDrawing:
		a.openWebPage("抽奖详情", target.URL)
	case backend.LinkSearch:
		a.searchFor(target.Param)
	default:
		return false
	}
	return true
}

// feedTextNeedsMore reports whether a card clamps a message that goes on,
// counting a generous line of the body text.
func feedTextNeedsMore(content string, lines int) bool {
	return lines > 0 && utf8.RuneCountInString(content) > lines*24
}

func joinNonEmpty(parts []string, sep string) string {
	kept := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

func selectable(on bool) core.Selectable {
	if on {
		return core.SelectableOn
	}
	return core.SelectableAuto
}
