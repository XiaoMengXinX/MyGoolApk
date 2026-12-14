package app

import (
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

// entryLine is a row of a server list: one entry across the list, or a band
// of a staggered grid, whose columns are filled shortest first.
type entryLine struct {
	key string
	// index is the entry's place among the list's entries.
	index int
	entry *backend.PageEntry
	// kind is the posts' kind of a band, columns its posts top to bottom.
	kind    backend.PostKind
	columns [][]bandTile
}

// bandTile is a post of a band and the width over the height of its
// picture, which its column adjusts a little to even the band.
type bandTile struct {
	entry backend.PageEntry
	ratio float32
}

// Staggered grids lay second-hand posts in cards two to a row on a phone,
// pictures three, as the official client's waterfall lists do.
const (
	staggerPad     core.Points = 8
	staggerGap     core.Points = 8
	pictureGap     core.Points = 4
	tradeMinWidth  core.Points = 180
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
	gap, least, minCols := staggerGap, tradeMinWidth, 2
	if kind == backend.PostPicture {
		gap, least, minCols = pictureGap, pictureMinWide, 3
	}
	inner := width - 2*staggerPad
	cols := max(minCols, int((inner+gap)/(least+gap)))
	return cols, (inner - gap*core.Points(cols-1)) / core.Points(cols)
}

// entryLines lays entries out for a list width wide: a staggered grid's
// posts in bands, everything else one to a row. Until the list is complete
// the posts after the last even band wait for the next page, so a band once
// shown keeps its posts and its pictures stay put as pages come.
func entryLines(entries []backend.PageEntry, width core.Points, complete bool) []entryLine {
	kind, staggered := staggerKind(entries)
	lines := make([]entryLine, 0, len(entries))
	if !staggered || width <= 0 {
		for i := range entries {
			lines = append(lines, entryLine{key: entryKey(entries[i]), index: i, entry: &entries[i]})
		}
		return lines
	}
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
			key:  "band:" + entryKey(first) + ":" + strconv.Itoa(count) + ":" + strconv.Itoa(cols),
			kind: kind, columns: band,
		})
		band, heights, pictures, count = nil, nil, nil, 0
	}
	for i, e := range entries {
		if e.Kind != backend.EntryFeed || e.Feed == nil {
			flush(true)
			lines = append(lines, entryLine{key: entryKey(e), index: i, entry: &entries[i]})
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
	lines := core.Points(min(2, max(1, int(math.Ceil(float64(textWidth(f.Title, zoomed(textBody))/(wide-2*tradeInset)))))))
	return wide/core.Points(ratio) + staggerGap + 2*tradeInset + 3*tradeGap +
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
			f := *t.entry.Feed
			if line.kind == backend.PostPicture {
				tiles[i] = a.pictureTile(cx, f, t.ratio)
			} else {
				tiles[i] = a.tradeTile(cx, f, t.ratio)
			}
		}
		cols[c] = column(core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), MinWidth: core.Pt(0), Gap: gap}, "", tiles...)
	}
	return row(core.Style{Gap: gap, Padding: core.Edges{Left: staggerPad, Right: staggerPad, Bottom: gap}, AlignItems: core.AlignStart},
		"bg-surface-container-low", cols...)
}

// pictureTile is a picture post as only its picture.
func (a *App) pictureTile(cx *core.Scope, f backend.Feed, ratio float32) core.Node {
	im, _ := staggerImage(f)
	url := thumbURL(im, thumbSmall)
	return tap(f.Title, func() { a.openFeed(f) },
		core.Style{AspectRatio: ratio, CornerRadius: 8, Overflow: core.Hidden}, "bg-surface-container-high",
		a.pic(cx, func() string { return url }, core.Cover, "", fillAbs))
}

// tradeTile is a second-hand post as a card: its picture, what it sells and
// for how much, and who sells it from where.
func (a *App) tradeTile(cx *core.Scope, f backend.Feed, ratio float32) core.Node {
	im, _ := staggerImage(f)
	url := thumbURL(im, thumbSmall)
	title := f.Title
	if title == "" {
		title = f.Content
	}
	priceRow := []core.Node{core.Text{Content: f.Price, MaxLines: 1, Class: "text-error",
		Style: textStyle(textTitle, 600).Merge(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)})}}
	if f.TradeSource != "" {
		priceRow = append(priceRow, core.View{Style: core.Style{FlexGrow: 1}},
			label(f.TradeSource, textCaption, 400, "text-on-surface-variant"))
	}
	seller := joinNonEmpty([]string{formatTimeNow(f.PublishedAt), f.TradePlace}, " ")
	author := func() backend.Author { return f.Author }
	body := column(core.Style{Padding: core.All(tradeInset), Gap: tradeGap}, "",
		core.Text{Content: title, MaxLines: 2, Class: "text-on-surface", Style: textStyle(textBody, 500)},
		row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", priceRow...),
		core.View{Class: "bg-outline-variant", Style: core.Style{Height: core.Pt(0.5)}},
		row(core.Style{Gap: 8, AlignItems: core.AlignCenter, Height: core.Pt(tradeSeller)}, "",
			a.avatar(cx, author, 28),
			column(core.Style{FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, "",
				core.Text{Content: displayName(f.Author.Name), MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)},
				core.Text{Content: seller, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textCaption, 400)})))
	return tap(title, func() { a.openFeed(f) }, core.Style{CornerRadius: 12, Overflow: core.Hidden}, "bg-background",
		core.View{Class: "bg-surface-container-high", Style: core.Style{AspectRatio: ratio},
			Children: []core.Node{a.pic(cx, func() string { return url }, core.Cover, "", fillAbs)}},
		body)
}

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
