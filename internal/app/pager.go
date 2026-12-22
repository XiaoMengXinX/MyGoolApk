package app

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// pager loads one paginated list into signals. Pages are 1-based. A failed
// first page leaves err set while nothing is loaded; a failed refresh keeps
// the items and sets err, which the list shows as a banner. moreErr stops
// automatic paging until retryMore.
type pager[T any] struct {
	cx *core.Scope

	items      *core.Signal[[]T]
	loaded     *core.Signal[bool]
	hasMore    *core.Signal[bool]
	refreshing *core.Signal[bool]
	more       *core.Signal[bool]
	err        *core.Signal[string]
	moreErr    *core.Signal[string]

	// name says which list a log line is about: a server list's title and
	// route, else where in the source the list was made.
	name    string
	page    int
	loading bool
	gen     int
	cursor  backend.ListCursor
	// Some feeds refresh against the range already loaded.
	refreshWithCursor bool
	// start reads, on the graph's goroutine, what page asks for, and returns
	// the fetch of it, which runs on another.
	start   func(page int, cursor backend.ListCursor) func(ctx context.Context) (pageBatch[T], error)
	id      func(T) string
	list    core.Ref
	started bool
	reloads *reloader
	// blank counts the pages on end that brought nothing new.
	blank int
	// filter projects the raw rows using the current rules.
	filter func([]T) []T
	raw    []T
}

type pageBatch[T any] struct {
	items     []T
	hasMore   bool
	cursor    backend.ListCursor
	unchanged bool
	apply     func()
}

func newPager[T any](cx *core.Scope, fetch func(context.Context, int) ([]T, bool, error), id func(T) string) *pager[T] {
	return newCursorPager(cx, func(ctx context.Context, page int, _ backend.ListCursor) (pageBatch[T], error) {
		items, more, err := fetch(ctx, page)
		return pageBatch[T]{items: items, hasMore: more}, err
	}, id)
}

func newCursorPager[T any](cx *core.Scope, fetch func(context.Context, int, backend.ListCursor) (pageBatch[T], error), id func(T) string) *pager[T] {
	return newBatchPager(cx, func(page int, cursor backend.ListCursor) func(context.Context) (pageBatch[T], error) {
		return func(ctx context.Context) (pageBatch[T], error) { return fetch(ctx, page, cursor) }
	}, id)
}

// newQueryPager is a pager whose fetch depends on signals: query reads them
// as a page is asked for, on the graph's goroutine, and fetch gets what it read.
func newQueryPager[T, Q any](cx *core.Scope, query func() Q, fetch func(context.Context, Q, int, backend.ListCursor) (pageBatch[T], error), id func(T) string) *pager[T] {
	return newBatchPager(cx, func(page int, cursor backend.ListCursor) func(context.Context) (pageBatch[T], error) {
		q := query()
		return func(ctx context.Context) (pageBatch[T], error) { return fetch(ctx, q, page, cursor) }
	}, id)
}

func newBatchPager[T any](cx *core.Scope, start func(int, backend.ListCursor) func(context.Context) (pageBatch[T], error), id func(T) string) *pager[T] {
	p := &pager[T]{
		cx:         cx,
		name:       madeAt(),
		items:      core.NewSignalFunc(cx, []T(nil), nil),
		loaded:     core.NewSignal(cx, false),
		hasMore:    core.NewSignal(cx, false),
		refreshing: core.NewSignal(cx, false),
		more:       core.NewSignal(cx, false),
		err:        core.NewSignal(cx, ""),
		moreErr:    core.NewSignal(cx, ""),
		start:      start,
		id:         id,
	}
	p.reloads = newReloader(cx, func() {
		diaglog.Infof("list %s: retrying as the app is back online", p.name)
		p.retry()
	})
	return p
}

// ensure loads the first page the first time a list is shown.
func (p *pager[T]) ensure() {
	if !p.started {
		p.started = true
		p.load(false)
	}
}

func (p *pager[T]) reload() { p.load(false) }

func (p *pager[T]) refresh(reload func()) {
	if p.refreshing.GetUntracked() {
		return
	}
	p.refreshing.Set(true)
	if reload == nil {
		p.reload()
		return
	}
	reload()
}

// restart loads the first page again even while one is on the way, as after
// its source changed: the answer to the old one is dropped.
func (p *pager[T]) restart() {
	p.loading = false
	p.load(false)
}

func (p *pager[T]) retry() {
	p.err.Set("")
	p.load(false)
}

func (p *pager[T]) loadMore() {
	if p.loaded.GetUntracked() && p.hasMore.GetUntracked() && p.moreErr.GetUntracked() == "" {
		p.load(true)
	}
}

func (p *pager[T]) retryMore() {
	p.moreErr.Set("")
	p.loadMore()
}

// reset drops what was loaded, as a new source asks, and loads again.
func (p *pager[T]) reset() {
	p.gen++
	p.setItems(nil)
	p.page = 0
	p.cursor = backend.ListCursor{}
	p.loading, p.started = false, false
	p.more.Set(false)
	p.loaded.Set(false)
	p.hasMore.Set(false)
	p.refreshing.Set(false)
	p.err.Set("")
	p.moreErr.Set("")
	p.ensure()
}

func (p *pager[T]) load(more bool) {
	// A first page waits for none: it drops a next page still on the way,
	// whose answer the new generation ignores.
	if p.loading || (more && p.more.GetUntracked()) {
		return
	}
	p.more.Set(more)
	page := 1
	if more {
		page = p.page + 1
	} else {
		p.loading = true
		p.reloads.begin()
	}
	p.gen++
	gen := p.gen
	var cursor backend.ListCursor
	if more || p.refreshWithCursor {
		cursor = p.cursor
	}
	fetch := p.start(page, cursor)
	name := p.name
	diaglog.Debugf("list %s: load page %d", name, page)
	// A footer button is replaced by a spinner as soon as loading starts.
	// Tie the request to the pager's scope so that replacement can't cancel it.
	backgroundOn(p.cx, func(ctx context.Context) (pageBatch[T], error) {
		started := time.Now()
		batch, err := fetch(ctx)
		elapsed := time.Since(started)
		if ctx.Err() == context.Canceled && errors.Is(err, context.Canceled) {
			diaglog.Debugf("list %s: page %d canceled after %dms", name, page, elapsed.Milliseconds())
			return batch, err
		}
		diaglog.ObserveNamed("list", name, elapsed, err == nil)
		switch {
		case err != nil:
			diaglog.Warnf("list %s: page %d failed after %dms: %v", name, page, elapsed.Milliseconds(), err)
		case batch.unchanged:
			diaglog.Debugf("list %s: page %d unchanged in %dms", name, page, elapsed.Milliseconds())
		default:
			diaglog.Debugf("list %s: page %d brought %d items, more=%t, in %dms", name, page, len(batch.items), batch.hasMore, elapsed.Milliseconds())
		}
		return batch, err
	}, func(batch pageBatch[T], err error) {
		if gen != p.gen {
			return
		}
		p.loading = false
		p.more.Set(false)
		p.refreshing.Set(false)
		switch {
		case err != nil && more:
			p.moreErr.Set(err.Error())
		case err != nil && p.loaded.GetUntracked():
			p.err.Set("刷新失败：" + err.Error())
		case err != nil:
			p.err.Set(err.Error())
			p.reloads.failed(err)
		default:
			if batch.apply != nil {
				batch.apply()
			}
			p.err.Set("")
			p.moreErr.Set("")
			if batch.unchanged {
				return
			}
			items, hasMore := batch.items, batch.hasMore
			var base []T
			if more {
				base = p.sourceItems()
			}
			merged := mergeByID(base, items, p.id)
			before := len(p.items.GetUntracked())
			if !more {
				before = 0
			}
			p.setItems(merged)
			p.page = page
			p.cursor = batch.cursor
			p.hasMore.Set(hasMore)
			p.loaded.Set(true)
			// A page that adds no row leaves nothing to scroll to that would
			// ask for the next. Rows the list shows already mean the server
			// is repeating itself, and the list ends. A page with no rows,
			// as one a backend filtered empty, asks for the next itself, up
			// to five on end: a filtered list kept asking otherwise, with
			// its spinner turning for good.
			if !more {
				p.blank = 0
			}
			switch {
			case len(p.items.GetUntracked()) > before:
				p.blank = 0
			case hasMore && (len(items) == 0 || len(merged) > len(base)) && p.blank < 5:
				p.blank++
				p.load(true)
			case hasMore && len(merged) > len(base):
				// Keep the footer available after consecutive hidden pages.
				p.blank = 0
			default:
				p.hasMore.Set(false)
			}
		}
	})
}

// find returns the loaded item with key.
func (p *pager[T]) find(key string) (T, bool) {
	for _, it := range p.items.GetUntracked() {
		if p.id(it) == key {
			return it, true
		}
	}
	var zero T
	return zero, false
}

func (p *pager[T]) sourceItems() []T {
	if p.filter != nil {
		return p.raw
	}
	return p.items.GetUntracked()
}

func (p *pager[T]) setItems(items []T) {
	if p.filter != nil {
		p.raw = items
		items = p.filter(items)
	}
	p.items.Set(items)
}

func (p *pager[T]) refilter() {
	if p.filter == nil || !p.loaded.GetUntracked() {
		return
	}
	p.setItems(p.raw)
	if len(p.items.GetUntracked()) == 0 {
		p.loadMore()
	}
}

// update replaces the loaded item with key by fn of it.
func (p *pager[T]) update(key string, fn func(T) T) {
	items := p.sourceItems()
	for i, it := range items {
		if p.id(it) == key {
			items = slices.Clone(items)
			items[i] = fn(it)
			p.setItems(items)
			return
		}
	}
}

// mergeByID appends more to base, dropping items whose non-empty ID is
// already present: Coolapk pages overlap when new posts arrive.
func mergeByID[T any](base, more []T, id func(T) string) []T {
	seen := make(map[string]bool, len(base)+len(more))
	out := make([]T, 0, len(base)+len(more))
	for _, list := range [2][]T{base, more} {
		for _, item := range list {
			if key := id(item); key != "" {
				if seen[key] {
					continue
				}
				seen[key] = true
			}
			out = append(out, item)
		}
	}
	return out
}

// rowKind is what a list row shows.
type rowKind int

const (
	rowItem rowKind = iota
	rowLoading
	rowFailed
	rowEmpty
	rowFooter
)

const pagerLoadThreshold = 1.5 // viewports before the end

// itemRowType is the row type of an item row that listSpec.rowType sorted.
type itemRowType struct{ shape any }

// listSpec describes the rows around a pager's items.
type listSpec struct {
	// offscreen reports a neighboring desktop tab being prepared for a swipe.
	offscreen     func() bool
	estimatedSize core.Points
	empty         string
	emptyHint     string
	// emptyFor, when set, names the empty list in place of empty and emptyHint.
	emptyFor func() (title, hint string)
	// skeleton is the loading row; nil shows a spinner.
	skeleton func() core.Node
	// header is shown above the rows.
	header core.Node
	// footer is shown below the rows.
	footer core.Node
	// footerClass also colors the bottom inset and shared-header spacing.
	footerClass func() string
	// singlePage is a complete set of rows and has no paging controls.
	singlePage bool
	// quietPaging loads more automatically, reserving a footer only for retry.
	quietPaging bool
	// padding below the last row.
	bottom core.Points
	// pushed says the list is on a page pushed over the shell, which draws under
	// the system bars.
	pushed bool
	// onRefresh runs on a pull to refresh; nil reloads the pager.
	onRefresh func()
	noRefresh bool
	// refreshTop leaves room for a header over the list's viewport.
	refreshTop    func() core.Points
	hideIndicator bool
	// rowType sorts the item rows by the views they need, so a reused row
	// takes over one that already has them; nil keeps every item row in one
	// pool. It is given the row's item.
	rowType func(item any) any
	// onScroll hears the list scroll.
	onScroll    func(core.ScrollEvent)
	navBarReady func(hide bool) bool
	// offset follows the list's offset on the platform's main thread.
	offset core.AnimatedXY
	// pull, when set, follows how far a refreshable list is pulled past its top.
	pull *core.AnimatedValue
	// inverted puts the first row at the bottom, as a chat does.
	inverted bool
	// inSheet says the list is in a sheet, under no top bar of its own.
	inSheet bool
	// bleed is the sheet's side padding, which the list reaches across so
	// its scroll indicator runs along the sheet's edge, not over its rows.
	bleed       core.Points
	manualStart bool
	// width, when set, follows the list's width.
	width *core.Signal[core.Points]
}

// pagerList shows a pager as a virtual list with its loading, empty, error
// and paging states. item builds the content of a row: get reads the item
// the row shows now, so the content updates as the list reuses the row.
func pagerList[T any](cx *core.Scope, p *pager[T], spec listSpec, item func(cx *core.Scope, get func() T, row core.ListRow) core.Node) pagerListView {
	return pagerRows(cx, p, func(items []T) []T { return items }, p.id, spec, item)
}

// pagerRows is pagerList over the rows rows makes of the pager's items, as
// several items side by side; key names a row.
func pagerRows[T, R any](cx *core.Scope, p *pager[T], rows func([]T) []R, key func(R) string, spec listSpec, item func(cx *core.Scope, get func() R, row core.ListRow) core.Node) pagerListView {
	if !spec.manualStart {
		p.ensure()
	}
	// The rows are made again whenever the items change.
	shown := core.NewMemoFunc(cx, func() []R { return rows(p.items.Get()) }, nil)
	at := func(i int) (R, bool) {
		rs := shown.Get()
		if i < 0 || i >= len(rs) {
			var zero R
			return zero, false
		}
		return rs[i], true
	}
	count := func() int {
		if n := len(shown.Get()); n > 0 {
			if spec.singlePage || spec.inverted || (spec.quietPaging && p.moreErr.Get() == "") {
				return n
			}
			return n + 1
		}
		if !p.loaded.Get() && p.err.Get() == "" && spec.skeleton != nil {
			return 3 // placeholders about as tall as the rows to come
		}
		return 1
	}
	kind := func(i int) rowKind {
		if n := len(shown.Get()); n > 0 {
			if i < n {
				return rowItem
			}
			return rowFooter
		}
		switch {
		case !p.loaded.Get() && p.err.Get() != "":
			return rowFailed
		case !p.loaded.Get():
			return rowLoading
		}
		return rowEmpty
	}
	banner := core.Dynamic(func(cx *core.Scope) core.Node {
		if p.err.Get() == "" || (!p.loaded.Get() && len(shown.Get()) == 0) {
			return core.Group{}
		}
		return errorBanner(p.err.Get(), p.reload, func() { p.err.Set("") })
	})
	header := []core.Node{banner}
	hideGlassBar := !spec.inSheet && !spec.inverted && floatingTopInsetKey.Use(cx) != nil
	if hideGlassBar && spec.refreshTop == nil {
		header = append([]core.Node{glassTopSpacer(cx)}, header...)
		spec.refreshTop = func() core.Points { return floatingTopInset(cx) }
	}
	if spec.header != nil {
		header = append(header, spec.header)
	}
	footer := []core.Node{bottomSpace(spec.bottom, spec.pushed)}
	if spec.inverted {
		footer = append(footer, core.Show{
			When: func() bool { return len(shown.Get()) > 0 },
			Then: func(cx *core.Scope) core.Node { return pagerFooter(cx, p, true) },
		})
	}
	if spec.footer != nil {
		footer = append(footer, spec.footer)
	}
	var footerNode core.Node = core.Group(footer)
	if spec.footerClass != nil {
		footerNode = core.View{ClassFunc: spec.footerClass, Children: footer}
	}
	var loadMore func()
	if !spec.singlePage {
		loadMore = p.loadMore
	}
	var refresh func()
	// In chat the top edge loads older pages through OnLoadMore.
	if !spec.inverted && !spec.noRefresh {
		refresh = func() { p.refresh(spec.onRefresh) }
	}
	style, inset := fill, func(n core.Node) core.Node { return n }
	if b := spec.bleed; b > 0 {
		style = fill.Merge(core.Style{Margin: core.Edges{Left: -b, Right: -b}})
		inset = func(n core.Node) core.Node {
			return core.View{Style: core.Style{Padding: core.Edges{Left: b, Right: b}}, Children: []core.Node{n}}
		}
	}
	estimatedSize := spec.estimatedSize
	if estimatedSize == 0 {
		estimatedSize = 220
	}
	list := core.List{
		Ref:           &p.list,
		TestID:        "list",
		Count:         count,
		EstimatedSize: estimatedSize,
		Inverted:      spec.inverted,
		HideIndicator: hideGlassBar || spec.hideIndicator,
		Header:        inset(core.Group(header)),
		Footer:        inset(footerNode),
		Key: func(i int) any {
			k := kind(i)
			switch k {
			case rowItem:
				if it, ok := at(i); ok {
					if k := key(it); k != "" {
						return k
					}
				}
				return i
			case rowLoading:
				return "loading:" + strconv.Itoa(i)
			case rowFooter, rowEmpty:
				// A page can extend a grid's last row without adding a row.
				// A new footer key lets List check its load threshold again.
				return struct {
					kind  rowKind
					items int
				}{k, len(p.items.Get())}
			}
			return k
		},
		RowType: func(index int) any {
			k := kind(index)
			if k == rowItem && spec.rowType != nil {
				if it, ok := at(index); ok {
					return itemRowType{spec.rowType(it)}
				}
			}
			return k
		},
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			t := r.Type()
			if _, ok := t.(itemRowType); ok {
				t = rowItem
			}
			switch t {
			case rowItem:
				get := func() R { it, _ := at(r.Index()); return it }
				return inset(item(cx, get, r))
			case rowLoading:
				if spec.skeleton != nil {
					return inset(spec.skeleton())
				}
				return inset(column(core.Style{Padding: core.All(32), AlignItems: core.AlignCenter}, "", spinner()))
			case rowFooter:
				return inset(pagerFooter(cx, p, spec.inverted))
			case rowFailed:
				return inset(core.Dynamic(func(*core.Scope) core.Node {
					return statusBlock("加载失败", p.err.Get(), "重试", p.retry)
				}))
			}
			return inset(core.Dynamic(func(cx *core.Scope) core.Node {
				if !spec.singlePage && (p.hasMore.Get() || p.moreErr.Get() != "") {
					return pagerFooter(cx, p, spec.inverted)
				}
				title, hint := spec.empty, spec.emptyHint
				if spec.emptyFor != nil {
					title, hint = spec.emptyFor()
				}
				return statusBlock(title, hint, "刷新", p.reload)
			}))
		},
		OnScroll:          scrollReport(cx, spec),
		OffsetValues:      spec.offset,
		OnLoadMore:        loadMore,
		LoadMoreThreshold: pagerLoadThreshold,
		OnRefresh:         refresh,
		Refreshing:        p.refreshing.Get,
		Style:             style,
	}
	if spec.width != nil {
		list.OnLayout = func(b core.Bounds) {
			// Fractions of a point would lay the rows out again for nothing.
			if math.Abs(float64(b.Size.Width-spec.width.GetUntracked())) >= 1 {
				spec.width.Set(b.Size.Width)
			}
		}
	}
	view := pagerListView{list: list, refreshTop: spec.refreshTop, pull: spec.pull}
	if !spec.inSheet && !spec.inverted {
		if !spec.pushed {
			view.list.OnScrollDragStart, view.list.OnScroll, view.list.OnScrollEnd = navBarScroll(cx, list.Ref, list.OnScroll, spec.navBarReady)
		}
		view.scrollPage = scrollPage.Use(cx)
	}
	return view
}

// pagerFooter ends the list: a spinner while more is coming, a retry after
// a failed page, a note at the end.
func pagerFooter[T any](cx *core.Scope, p *pager[T], inverted bool) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		switch {
		case p.moreErr.Get() != "":
			return column(core.Style{Padding: core.All(16), Gap: 8, AlignItems: core.AlignCenter}, "",
				core.Text{Content: p.moreErr.Get(), Class: "text-on-surface-variant", MaxLines: 2, Style: textStyle(textCaption, 400)},
				textButton("重试", p.retryMore))
		case p.more.Get():
			return column(core.Style{Padding: core.All(16), AlignItems: core.AlignCenter}, "", spinner())
		case p.hasMore.Get():
			if inverted {
				return nil
			}
			return column(core.Style{Padding: core.All(8), AlignItems: core.AlignCenter}, "", textButton("加载更多", p.loadMore))
		}
		return column(core.Style{Padding: core.All(16), AlignItems: core.AlignCenter}, "", label("没有更多了", textCaption, 400, "text-on-surface-variant"))
	})
}

// scrolledUnder is set by a pushed page: whether its list has scrolled under
// its top bar, which then takes the on-scroll color of Material 3.
var scrolledUnder = core.NewKey[*core.Signal[bool]]("scrolled-under", nil)

// scrollReport is what a list does as it scrolls: what spec asks, and telling
// the page's top bar whether rows have gone under it.
func scrollReport(cx *core.Scope, spec listSpec) func(core.ScrollEvent) {
	under := scrolledUnder.Use(cx)
	if spec.inSheet || spec.inverted {
		return spec.onScroll
	}
	sampler := frameSampler.Use(cx)
	if under == nil && sampler == nil {
		return spec.onScroll
	}
	return func(e core.ScrollEvent) {
		if !e.Stale {
			if sampler != nil {
				sampler.noteActivity()
			}
			if under != nil {
				under.Set(e.Offset.Y > 0)
			}
		}
		if spec.onScroll != nil {
			spec.onScroll(e)
		}
	}
}

// madeAt names the code that made a pager: the first caller outside this
// file, as file:line.
func madeAt() string {
	pcs := make([]uintptr, 8)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for {
		f, more := frames.Next()
		if file := filepath.Base(f.File); file != "pager.go" || !more {
			return file + ":" + strconv.Itoa(f.Line)
		}
	}
}
