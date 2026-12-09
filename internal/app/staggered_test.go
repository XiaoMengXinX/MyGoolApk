package app

import (
	"slices"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func staggerPosts(kind backend.PostKind, n int) []backend.PageEntry {
	entries := make([]backend.PageEntry, n)
	for i := range entries {
		h := 600 + 300*(i%4)
		entries[i] = backend.PageEntry{Kind: backend.EntryFeed, ID: strconv.Itoa(i), Feed: &backend.Feed{
			ID: strconv.Itoa(i), Kind: kind, Title: "二手手机",
			Images: []backend.Image{{URL: "https://image.coolapk.com/a.jpg", Width: 900, Height: h}},
		}}
	}
	return entries
}

func TestEntryLinesStaggerTradesAndPictures(t *testing.T) {
	head := backend.PageEntry{Kind: backend.EntryCard, ID: "head", Card: &backend.Card{Kind: backend.CardNote}}
	for _, c := range []struct {
		kind backend.PostKind
		cols int
	}{{backend.PostTrade, 2}, {backend.PostPicture, 3}} {
		entries := append([]backend.PageEntry{head}, staggerPosts(c.kind, 30)...)
		lines := entryLines(entries, 412, true)
		if lines[0].entry == nil || lines[0].entry.ID != "head" {
			t.Fatalf("kind %v: the card before the posts left its own row: %+v", c.kind, lines[0])
		}
		seen := 0
		for _, line := range lines[1:] {
			if line.entry != nil || len(line.columns) != c.cols {
				t.Fatalf("kind %v: line = %+v, want a band of %d columns", c.kind, line, c.cols)
			}
			// A band holds the posts that come next, whichever column each is in.
			for id := seen; ; id++ {
				if !inBand(line, strconv.Itoa(id)) {
					break
				}
				seen++
			}
		}
		if seen != 30 {
			t.Fatalf("kind %v: bands hold %d posts, want 30", c.kind, seen)
		}
	}
}

func inBand(line entryLine, id string) bool {
	for _, col := range line.columns {
		for _, t := range col {
			if t.entry.ID == id {
				return true
			}
		}
	}
	return false
}

func TestEntryLinesEvenEachBand(t *testing.T) {
	const width = 412
	for _, kind := range []backend.PostKind{backend.PostPicture, backend.PostTrade} {
		_, wide := staggerColumns(kind, width)
		lines := entryLines(staggerPosts(kind, 40), width, true)
		// The list's last band ends as its columns do.
		for _, line := range lines[:len(lines)-1] {
			var heights []float64
			for _, col := range line.columns {
				h := 0.0
				for _, tile := range col {
					_, natural := staggerImage(*tile.entry.Feed)
					if change := tile.ratio / natural; change < 0.8 || change > 1.25 {
						t.Fatalf("kind %v: band %s reshapes a picture by %.2f", kind, line.key, change)
					}
					h += float64(staggerHeight(*tile.entry.Feed, wide) - wide/core.Points(natural) + wide/core.Points(tile.ratio))
				}
				heights = append(heights, h)
			}
			// A band that never evened out may keep a step of a few points.
			if lo, hi := slices.Min(heights), slices.Max(heights); hi-lo > 12 {
				t.Fatalf("kind %v: band %s columns end at %v", kind, line.key, heights)
			}
		}
	}
}

func TestEntryLinesHoldTheUnevenTailUntilComplete(t *testing.T) {
	entries := staggerPosts(backend.PostPicture, 31)
	held, complete := entryLines(entries, 412, false), entryLines(entries, 412, true)
	count := func(lines []entryLine) int {
		n := 0
		for _, line := range lines {
			for _, col := range line.columns {
				n += len(col)
			}
		}
		return n
	}
	if count(complete) != 31 || count(held) > 31 || count(held) == 0 {
		t.Fatalf("held %d, complete %d of 31 posts", count(held), count(complete))
	}
	for i, line := range held {
		if line.key != complete[i].key {
			t.Fatalf("band %d changed when the list completed: %q -> %q", i, line.key, complete[i].key)
		}
	}
}

func TestEntryLinesKeepMixedListsOneToARow(t *testing.T) {
	entries := append(staggerPosts(backend.PostTrade, 3), staggerPosts(backend.PostText, 1)...)
	lines := entryLines(entries, 412, true)
	if len(lines) != len(entries) {
		t.Fatalf("got %d lines for %d entries", len(lines), len(entries))
	}
	for i, line := range lines {
		if line.entry == nil || line.index != i {
			t.Fatalf("line %d = %+v", i, line)
		}
	}
}
