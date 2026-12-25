package app

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// A server list row holds a single entry, related sections, or a band of tiles.
type entryLine struct {
	key string
	// index is the entry's place among the list's entries.
	index    int
	entry    *backend.PageEntry
	sections []backend.PageEntry
	topGap   core.Points
	kind     backend.PostKind
	columns  [][]bandTile
	virtual  bool
	estimate core.Points // mean height of the cards in a virtualized band
}

// A tile keeps its entry and the aspect ratio used to lay out its image.
type bandTile struct {
	entry *backend.PageEntry
	ratio float32
}

// Staggered grids lay second-hand posts in cards two to a row on a phone,
// pictures three, as the official client's waterfall lists do.
const (
	staggerPad     core.Points = 8
	staggerGap     core.Points = 8
	pictureGap     core.Points = 4
	tileMinWidth   core.Points = 180
	pictureMinWide core.Points = 120
	// A band ends once its columns are within a third of a column's width
	// of each other, or at bandMax posts, so a page always shows most of its
	// posts; its columns' pictures then adjust a little to even it.
	bandEven = 1.0 / 3
)

const bandMax = 12

// staggerKind is the kind of post a list shows in a staggered grid: every
// post in it a second-hand post, or every one a picture. Other lists keep
// one entry to a row.
func staggerKind(entries []backend.PageEntry) (backend.PostKind, bool) {
	kind, posts := backend.PostText, 0
	for _, e := range entries {
		if e.Kind != backend.EntryFeed || e.Feed == nil {
			continue
		}
		k := e.Feed.Kind
		if k != backend.PostTrade && k != backend.PostPicture || posts > 0 && k != kind {
			return 0, false
		}
		kind = k
		posts++
	}
	return kind, posts >= 2
}

// staggerColumns is how many columns of kind fit width, and how wide each is.
func staggerColumns(kind backend.PostKind, width core.Points) (int, core.Points) {
	gap, least, minCols := staggerGap, tileMinWidth, 2
	if kind == backend.PostPicture {
		gap, least, minCols = pictureGap, pictureMinWide, 3
	}
	inner := width - 2*staggerPad
	cols := max(minCols, int((inner+gap)/(least+gap)))
	return cols, (inner - gap*core.Points(cols-1)) / core.Points(cols)
}

func singleEntryLines(entries []backend.PageEntry) []entryLine {
	lines := make([]entryLine, len(entries))
	for i := range entries {
		lines[i] = entryLine{key: entryKey(entries[i]), index: i, entry: &entries[i]}
	}
	return lines
}

// entryLines lays entries out for a list width wide: a staggered grid's
// posts in bands, posts in cardCols columns of cards when that is more than
// one, everything else one to a row. Wide grids keep filling the shortest
// column across page boundaries.
func entryLines(entries []backend.PageEntry, width core.Points, complete bool, cardCols int) []entryLine {
	kind, staggered := staggerKind(entries)
	if staggered && cardCols > 1 {
		cols := int((width - 2*cardInset + staggerGap) / (tileMinWidth + staggerGap))
		return columnLines(entries, width, cols, kind)
	}
	if !staggered && cardCols > 1 && width > 0 {
		return columnLines(entries, width, cardCols, backend.PostText)
	}
	if !staggered || width <= 0 {
		return singleEntryLines(entries)
	}
	lines := make([]entryLine, 0, len(entries))
	cols, colWide := staggerColumns(kind, width)
	var band [][]bandTile
	var heights, pictures []core.Points // each column's height, and its pictures'
	count := 0
	// flush ends the band, evened unless it ends the list, whose columns
	// may end apart as the official client's do.
	flush := func(even bool) {
		if count == 0 {
			return
		}
		// The columns meet at their mean height: each column's pictures
		// grow or shrink by the same share of their heights, a few percent
		// each, so no one picture is cropped far from its shape.
		mean := core.Points(0)
		for _, h := range heights {
			mean += h
		}
		mean /= core.Points(len(heights))
		for c, h := range heights {
			if !even || pictures[c] <= 0 {
				continue
			}
			// A band that never evened out keeps a small step rather
			// than crop its pictures out of shape.
			scale := min(max(1+(mean-h)/pictures[c], 0.85), 1.18)
			for i := range band[c] {
				band[c][i].ratio /= float32(scale)
			}
		}
		first := band[0][0].entry
		lines = append(lines, entryLine{
			key:  "band:" + entryKey(*first) + ":" + strconv.Itoa(count) + ":" + strconv.Itoa(cols),
			kind: kind, columns: band,
		})
		band, heights, pictures, count = nil, nil, nil, 0
	}
	for i := range entries {
		e := &entries[i]
		if e.Kind != backend.EntryFeed || e.Feed == nil {
			flush(true)
			lines = append(lines, entryLine{key: entryKey(*e), index: i, entry: e})
			continue
		}
		if band == nil {
			band, heights, pictures = make([][]bandTile, cols), make([]core.Points, cols), make([]core.Points, cols)
		}
		shortest := 0
		for c := range heights {
			if heights[c] < heights[shortest] {
				shortest = c
			}
		}
		_, ratio := staggerImage(*e.Feed)
		band[shortest] = append(band[shortest], bandTile{entry: e, ratio: ratio})
		pictures[shortest] += colWide / core.Points(ratio)
		heights[shortest] += staggerHeight(*e.Feed, colWide)
		count++
		if count >= bandMax || count >= 2*cols && spread(heights) <= colWide*bandEven {
			flush(true)
		}
	}
	if complete {
		flush(false)
	}
	return lines
}

func spread(heights []core.Points) core.Points {
	lo, hi := heights[0], heights[0]
	for _, h := range heights {
		lo, hi = min(lo, h), max(hi, h)
	}
	return hi - lo
}

// staggerImage is the picture a staggered post shows, and the width over the
// height it shows at.
func staggerImage(f backend.Feed) (backend.Image, float32) {
	var im backend.Image
	switch {
	case f.Cover != nil:
		im = *f.Cover
	case len(f.Images) > 0:
		im = f.Images[0]
	default:
		for _, b := range f.Blocks {
			if b.Kind == backend.BlockImage {
				im = b.Image
				break
			}
		}
	}
	if f.Kind == backend.PostPicture {
		return im, mediaRatio(im, 3.0/4, 9.0/20, 4.0/3)
	}
	return im, mediaRatio(im, 1, 3.0/4, 4.0/3)
}

// staggerHeight is about how tall a post's tile is at width wide, with the
// gap under it; the bands only need it close enough to even out.
func staggerHeight(f backend.Feed, wide core.Points) core.Points {
	_, ratio := staggerImage(f)
	if f.Kind == backend.PostPicture {
		return wide/core.Points(ratio) + pictureGap
	}
	return wide/core.Points(ratio) + staggerGap + tradeBodyHeight(&f, wide)
}

func tradeBodyHeight(f *backend.Feed, wide core.Points) core.Points {
	title := cmp.Or(f.Title, f.Content)
	lines := core.Points(1)
	if strings.ContainsRune(title, '\n') || textWidth(title, zoomed(textBody)) > wide-2*tradeInset {
		lines = 2
	}
	return 2*tradeInset + 3*tradeGap +
		lines*zoomed(lineHeight(textBody)) + zoomed(lineHeight(textTitle)) + 0.5 + tradeSeller
}

// textWidth is about how wide text is at size: a CJK character a square,
// others about half one.
func textWidth(text string, size core.Points) core.Points {
	var w core.Points
	for _, r := range text {
		if r >= utf8.RuneSelf {
			w += size
		} else {
			w += size * 0.55
		}
	}
	return w
}

const (
	tradeInset  core.Points = 10
	tradeGap    core.Points = 6
	tradeSeller core.Points = 32
)

// Appending a page copies the entries, preserving each unchanged feed.
func sameBand(a, b entryLine) bool {
	return a.kind == b.kind && slices.EqualFunc(a.columns, b.columns, func(x, y []bandTile) bool {
		return slices.EqualFunc(x, y, func(i, j bandTile) bool {
			return i.entry.Feed == j.entry.Feed && i.ratio == j.ratio
		})
	})
}

// staggerBand shows a band of a staggered grid.
func (a *App) staggerBand(cx *core.Scope, line entryLine) core.Node {
	gap := staggerGap
	if line.kind == backend.PostPicture {
		gap = pictureGap
	}
	cols := make([]core.Node, len(line.columns))
	for c, posts := range line.columns {
		tiles := make([]core.Node, len(posts))
		for i, t := range posts {
			tiles[i] = a.staggerTile(cx, line.kind, func() bandTile { return t })
		}
		cols[c] = column(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: gap}, "", tiles...)
	}
	return row(core.Style{Gap: gap, Padding: core.Edges{Left: staggerPad, Right: staggerPad, Bottom: gap}, AlignItems: core.AlignStart},
		"bg-surface-container-low", cols...)
}

func (a *App) staggerTile(cx *core.Scope, kind backend.PostKind, get func() bandTile) core.Node {
	url := func() string {
		im, _ := staggerImage(*get().entry.Feed)
		return thumbURL(im, thumbSmall)
	}
	picture := a.pic(cx, url, core.Cover, "", fillAbs)
	aspect := func() core.Style { return core.Style{AspectRatio: get().ratio} }
	open := func() { a.openFeed(*get().entry.Feed) }
	if kind == backend.PostTrade {
		feed := func() *backend.Feed { return get().entry.Feed }
		title := func() string {
			f := feed()
			return cmp.Or(f.Title, f.Content)
		}
		button := tap("", open, core.Style{CornerRadius: 12}, "bg-background",
			core.View{Class: "bg-surface-container-high", StyleFunc: aspect, Children: []core.Node{picture}},
			a.tradeBody(cx, feed, title))
		button.LabelFunc = title
		return button
	}
	button := thumbnailButton("", open, core.Style{CornerRadius: 8, Overflow: core.Hidden}, "bg-surface-container-high", picture)
	button.LabelFunc = func() string { return get().entry.Feed.Title }
	button.StyleFunc = aspect
	return button
}

func (a *App) tradeBody(cx *core.Scope, get func() *backend.Feed, title func() string) core.Node {
	seller := func() string {
		f := get()
		return joinNonEmpty([]string{formatTimeNow(f.PublishedAt), f.TradePlace}, " ")
	}
	author := func() backend.Author { return get().Author }
	caption := func(text func() string) core.Text {
		return core.Text{ContentFunc: text, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)}
	}
	return column(core.Style{Padding: core.All(tradeInset), Gap: tradeGap}, "",
		core.Text{ContentFunc: title, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textBody, 500)},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
			core.Text{ContentFunc: func() string { return get().Price }, MaxLines: 1, Class: "text-error",
				Style: textStyle(textTitle, 600).Merge(fill)},
			caption(func() string { return get().TradeSource })),
		core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(0.5)}},
		row(core.Style{Gap: 8, AlignItems: core.AlignCenter, Height: core.Pt(tradeSeller)}, "",
			a.avatar(cx, author, 28),
			column(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, "",
				caption(func() string { return displayName(author().Name) }), caption(seller))))
}

// Posts lay out in columns of cards in a wide layout, each at least
// cardMinWidth wide, at most cardMaxCols of them.
const (
	cardInset    core.Points = 12
	cardMinWidth core.Points = 360
	cardMaxCols              = 4
	// A page is spread across several columns. Start the next request
	// while the shortest column still has three screens of cards.
	cardLoadThreshold = 3
)

// cardColumns is how many columns of post cards a list width wide holds in
// the wide layout; one keeps the list a single column.
func cardColumns(width core.Points) int {
	inner := width - 2*cardInset
	return min(cardMaxCols, max(1, int((inner+staggerGap)/(cardMinWidth+staggerGap))))
}

// A channel can put its shortcuts on either side of the banner in the response.
func bannerAndLinks(a, b *backend.Card) bool {
	if b.Kind == backend.CardBanner {
		a, b = b, a
	}
	if a.Kind != backend.CardBanner || bannerRatio(a) >= bannerStrip {
		return false
	}
	switch b.Kind {
	case backend.CardIcons:
		return b.Title == "" && len(b.Items) <= 10
	case backend.CardPairs:
		return len(b.Items) <= 8
	}
	return false
}

// sectionCount groups adjacent channel modules in server order. A product
// heading that continues into another card stays with its own content.
func sectionCount(entries []backend.PageEntry, cols int) int {
	if len(entries) < 2 {
		return 1
	}
	a, b := entries[0].Card, entries[1].Card
	if b == nil {
		return 1
	}
	if cols >= 3 && bannerAndLinks(a, b) {
		return 2
	}
	switch a.Kind {
	case backend.CardBanner:
		// The tutorial channel supplies its introduction both as a decorative
		// image and as text. Keep the text alongside the category selector.
		if a.Continues && a.Title == "" && a.URL == "" && len(a.Items) == 1 && a.Items[0].URL == "" &&
			b.Kind == backend.CardNote && b.Title == "" && b.Subtitle == "" && len(b.Note) > 0 && len(entries) >= 3 {
			if c := entries[2].Card; c != nil && c.Kind == backend.CardSelector {
				return 3
			}
		}
		if b.Kind == backend.CardMiniLinks {
			if len(entries) > 2 {
				if c := entries[2].Card; c != nil && c.Kind == backend.CardIcons && len(c.Items) == 4 {
					return 3
				}
			}
			return 2
		}
	case backend.CardTitle:
		if b.Kind == backend.CardBanner && len(b.Items) == 1 && a.URL != "" {
			return 2
		}
	case backend.CardTimeline:
		if b.Kind == backend.CardTimeline {
			return 2
		}
	case backend.CardRanking:
		switch b.Kind {
		case backend.CardTimeline, backend.CardLogos, backend.CardRanking, backend.CardIcons, backend.CardTopicStrip:
			return 2
		}
	case backend.CardProductList:
		if a.Continues {
			break
		}
		if len(a.Items) == 3 && b.Kind == backend.CardIcons && len(b.Items) == 4 {
			return 2
		}
		n := 1
		for n < min(cols, 3, len(entries)) {
			c := entries[n].Card
			if c == nil || c.Kind != backend.CardProductList || c.Continues {
				break
			}
			n++
		}
		return n
	}
	return 1
}

// A single module keeps the same frame as a row of related modules.
// Cards marked as continuing share their background with the next row.
func channelPanel(c *backend.Card) bool {
	if c.Continues {
		return false
	}
	switch c.Kind {
	case backend.CardRanking, backend.CardTimeline, backend.CardProductList, backend.CardProductHighlights,
		backend.CardTopicStrip, backend.CardTiles, backend.CardEntries, backend.CardLogos:
		return true
	case backend.CardIcons:
		return c.Title != ""
	}
	return false
}

func hasChannelBanner(sections []backend.PageEntry) bool {
	return len(sections) > 1 && (sections[0].Card.Kind == backend.CardBanner || sections[1].Card.Kind == backend.CardBanner)
}

// Panels, feeds and standard full-width cards supply their own bottom gap.
func channelTopGap(lines []entryLine) core.Points {
	if len(lines) == 0 {
		return staggerGap
	}
	prev := lines[len(lines)-1]
	if hasChannelBanner(prev.sections) {
		return staggerGap
	}
	if prev.entry != nil {
		c := prev.entry.Card
		if c == nil || c.Continues || c.Kind == backend.CardSelector || c.Kind == backend.CardTabs || c.Kind == backend.CardTitle {
			return staggerGap
		}
	}
	return 0
}

// Each continuous run shares one set of columns, including the horizontal
// recommendations between posts. Section headers and controls span the list.
func columnLines(entries []backend.PageEntry, width core.Points, cols int, kind backend.PostKind) []entryLine {
	var lines []entryLine
	colWide := (width - 2*cardInset - staggerGap*core.Points(cols-1)) / core.Points(cols)
	var heights []core.Points
	var run *entryLine
	var total core.Points
	var count int
	for i := 0; i < len(entries); i++ {
		e := &entries[i]
		if kind == backend.PostText && e.Card != nil {
			if n := sectionCount(entries[i:], cols); n > 1 || channelPanel(e.Card) {
				run = nil
				sections := entries[i : i+n]
				key := "sections"
				for _, section := range sections {
					key += ":" + strconv.Itoa(int(section.Card.Kind)) + ":" + entryKey(section)
				}
				lines = append(lines, entryLine{key: key, index: i, sections: sections, topGap: channelTopGap(lines)})
				i += n - 1
				continue
			}
		}
		var h core.Points
		tile := bandTile{entry: e}
		switch {
		case kind == backend.PostText && e.Kind == backend.EntryNews && e.Feed != nil:
			h = newsHeight(e, colWide)
		case kind == backend.PostText && e.Kind == backend.EntryCard && e.Card != nil &&
			e.Card.Kind == backend.CardBanner && len(e.Card.Items) == 1 && i+1 < len(entries) && entries[i+1].Kind == backend.EntryNews:
			// A news masthead belongs with the stories it introduces.
			h = 16 + (colWide-16)/core.Points(bannerRatio(e.Card))
		case e.Kind == backend.EntryFeed && e.Feed != nil:
			if kind != backend.PostText {
				_, tile.ratio = staggerImage(*e.Feed)
				h = colWide / core.Points(tile.ratio)
				if kind == backend.PostTrade {
					h += tradeBodyHeight(e.Feed, colWide)
				}
			} else {
				h = cardHeight(e.Feed, colWide)
				if e.LikeActivity != nil {
					h += 44 + 0.5
				}
			}
		case kind == backend.PostText && run != nil && e.Kind == backend.EntryCard && e.Card != nil &&
			(e.Card.Kind == backend.CardEditorial || e.Card.Kind == backend.CardScroll):
			h = 44 + 173 // heading and horizontal strip
		default:
			run = nil
			lines = append(lines, entryLine{key: entryKey(*e), index: i, entry: e})
			continue
		}
		if run == nil {
			lines = append(lines, entryLine{key: "columns:" + strconv.Itoa(int(kind)) + ":" + entryKey(*e) + ":" + strconv.Itoa(cols),
				kind: kind, virtual: true, topGap: channelTopGap(lines), columns: make([][]bandTile, cols)})
			run = &lines[len(lines)-1]
			heights = make([]core.Points, cols)
			total, count = 0, 0
		}
		shortest := 0
		for c := range heights {
			if heights[c] < heights[shortest] {
				shortest = c
			}
		}
		run.columns[shortest] = append(run.columns[shortest], tile)
		heights[shortest] += h + staggerGap
		total += h
		count++
		run.estimate = total / core.Points(count)
	}
	return lines
}

func estimatedTextHeight(text string, width, size, line core.Points, most int) core.Points {
	if text == "" {
		return 0
	}
	n := 0
	for part := range strings.SplitSeq(text, "\n") {
		n += max(1, int(math.Ceil(float64(textWidth(part, zoomed(size))/width))))
		if n >= most {
			return core.Points(most) * zoomed(line)
		}
	}
	return core.Points(n) * zoomed(line)
}

// cardHeight is about how tall a post's card is at width wide, by the parts
// feedCard shows. The column lists measure their own rows at layout.
func cardHeight(f *backend.Feed, wide core.Points) core.Points {
	inner := wide - 32
	h := core.Points(16 + 40 + 12 + 56) // padding, author, gap, footer
	if f.Title != "" {
		h += estimatedTextHeight(f.Title, inner, textBody, lineHeight(textBody), 2) + 12
	}
	limit := 6
	switch f.Kind {
	case backend.PostArticle, backend.PostQuestion, backend.PostVote, backend.PostVideo:
		limit = 3
	case backend.PostAnswer:
		limit = 5
	}
	if f.Content != "" {
		h += estimatedTextHeight(f.Content, inner, textBody, feedLineHeight, limit) + 12
	}
	switch n := len(f.Images); {
	case f.Kind == backend.PostQuestion:
		h += zoomed(lineHeight(textCaption)) + 12
	case f.Kind == backend.PostArticle && f.Cover != nil:
		h += inner/articleCoverRatio + 12
	case f.Kind == backend.PostArticle && n > 0:
		h += inner/3 + 12
	case f.Video != nil || f.Cover != nil:
		h += inner*9/16 + 12
	case n == 1:
		frame := singleImageFrame(f.Images[0])
		h += frame.Width.Resolve(inner)/core.Points(frame.AspectRatio) + 12
	case n > 1:
		h += core.Points((n+postGridColumns-1)/postGridColumns)*inner/postGridColumns + 12
	}
	if f.PurchasePrice != nil {
		h += zoomed(lineHeight(textSecondary)) + 12
	}
	if f.Kind == backend.PostRating {
		h += 32 + 12
	}
	if f.Kind != backend.PostArticle && f.Kind != backend.PostQuestion && f.Cover == nil {
		if f.Link != nil {
			h += 48 + 12
		}
		if vote := f.Vote; vote != nil {
			h += zoomed(lineHeight(textCaption)) + 12
			if vote.Versus {
				h += 64
			} else {
				h += core.Points(len(vote.Options)) * (44 + 8)
			}
		}
		if fw := f.Forward; fw != nil && f.Kind == backend.PostComment {
			h += 12 + 16 + zoomed(lineHeight(textSecondary)) + 2 + estimatedTextHeight(fw.Content, inner-24, textSecondary, lineHeight(textSecondary), 2)
		} else if fw != nil {
			h += 12 + 24 + zoomed(lineHeight(textSecondary)) + 8 + estimatedTextHeight(fw.Content, inner-24, textSecondary, lineHeight(textSecondary), 4)
			if n := len(fw.Images); n > 0 {
				h += 8 + core.Points((n+2)/3)*(inner-24)/3
			}
		}
	}
	if r := f.HotReply; r != nil {
		h += estimatedTextHeight(r.Author.Name+"："+r.Content, inner, textSecondary, threadLineHeight, 3) + 20 + 12
	}
	return h
}

// Build the initial cells of a neighboring desktop tab a card per frame.
// Once the tab is selected, or its viewport is ready, build cells directly.
type cardPreload struct {
	shown   *core.Signal[int]
	pending int
	done    bool
}

func (p *cardPreload) start(cx *core.Scope, offscreen func() bool) {
	p.shown = core.NewSignal(cx, 0)
	var advance func(time.Time)
	advance = func(time.Time) {
		next := p.shown.GetUntracked() + 1
		if next >= p.pending || !offscreen() {
			p.done = true
			p.shown.Set(p.pending)
			return
		}
		p.shown.Set(next)
		cx.RequestAnimationFrame(advance)
	}
	cx.RequestAnimationFrame(advance)
}

func (p *cardPreload) card(cx *core.Scope, estimate core.Points, build func(*core.Scope) core.Node) core.Node {
	if p.shown == nil || p.done {
		return build(cx)
	}
	p.pending++
	slot := p.pending
	return core.Show{
		When: func() bool { return p.shown.Get() >= slot },
		Then: build,
		Else: func(*core.Scope) core.Node { return core.View{Style: core.Style{Height: core.Pt(estimate)}} },
	}
}

// The columns share the page's scroll view. Recycling a single card keeps
// scrolling independent of how many posts the server sent between sections.
func (a *App) cardBand(cx *core.Scope, line entryLine, getLine func() entryLine, l *pageList, loadMore func(), offscreen func() bool) core.Node {
	cols := make([]core.Node, len(line.columns))
	kind := line.kind
	posts := kind == backend.PostText
	var preload cardPreload
	// List can query RowType after the outer row has been parked during
	// resize. A memo owned by that row keeps its columns until it is reused.
	columns := core.NewMemoFunc(cx, func() [][]bandTile { return getLine().columns }, nil)
	for c := range cols {
		tiles := func() []bandTile { return columns.Get()[c] }
		cols[c] = core.List{
			Viewport: core.ListViewportParent, EstimatedSize: line.estimate, Gap: staggerGap,
			OnLoadMore: loadMore, LoadMoreThreshold: cardLoadThreshold,
			Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), MaxWidth: core.Pt(pageMaxWidth)},
			StyleFunc: func() core.Style {
				if posts && len(tiles()) == 0 {
					return core.Style{Display: core.DisplayNone}
				}
				return core.Style{}
			},
			Count: func() int { return len(tiles()) },
			Key:   func(i int) any { return entryKey(*tiles()[i].entry) },
			RowType: func(i int) any {
				e := tiles()[i].entry
				if posts && e.Kind == backend.EntryFeed {
					// Only grids taller than one row justify a separate pool per column.
					f := e.Feed
					return len(f.Images) > postGridColumns && f.Kind != backend.PostArticle &&
						f.Kind != backend.PostQuestion && f.Video == nil && f.Cover == nil
				}
				return e.Kind
			},
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				if !posts {
					tile := core.NewMemo(cx, func() bandTile { return tiles()[r.Index()] })
					return a.staggerTile(cx, kind, tile.Get)
				}
				return preload.card(cx, line.estimate, func(cx *core.Scope) core.Node {
					entry := core.NewMemo(cx, func() backend.PageEntry { return *tiles()[r.Index()].entry })
					var content core.Node
					switch r.Type() {
					case backend.EntryCard:
						content = a.cardViewWithStyle(cx, entry.Get, l, cardInColumn)
					case backend.EntryNews:
						content = a.newsRow(cx, entry.Get, false)
					default:
						content = a.feedEntryCard(cx, entry.Get, feedPlain)
					}
					return core.View{Style: core.Style{CornerRadius: 12, BorderCurve: cornerCurve, Overflow: core.Hidden},
						Children: []core.Node{content}}
				})
			},
		}
	}
	if posts && offscreen != nil && offscreen() {
		preload.start(cx, offscreen)
	}
	return channelRow(getLine, core.Style{AlignItems: core.AlignStart, JustifyContent: core.JustifyCenter}, cols)
}
