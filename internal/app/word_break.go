package app

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
)

// The platforms' word breakers split Chinese into words with their
// dictionaries: Apple's CFStringTokenizer, on the spot (systemWordRanges),
// and Android's ICU BreakIterator in WordBreakView, which answers through
// an event. Elsewhere the picker offers single characters.
const wordBreakComponent = "word-break"

func WordBreakComponent() nsgo.Option {
	return nsgo.Component(wordBreakComponent, func(*core.NativeContext) core.NativeComponent { return wordBreakView{} })
}

type wordBreakView struct{}

func (wordBreakView) View() any           { return "com.lemonfish.mygoolapk.WordBreakView" }
func (wordBreakView) SetProp(string, any) {}
func (wordBreakView) Command(string, any) {}
func (wordBreakView) Close()              {}

// systemWordRanges is set where the platform splits words on the spot: the
// UTF-16 ranges of the words of text.
var systemWordRanges func(text string) [][2]int

// androidWordBreaker splits text in WordBreakView and hands the ranges on.
func androidWordBreaker(text string, done func([][2]int)) core.Node {
	return core.Native{
		Component: wordBreakComponent, Style: core.Style{Position: core.Absolute, Width: core.Pt(0), Height: core.Pt(0)},
		Props: map[string]any{"text": text},
		OnEvent: func(name string, payload any) {
			args, ok := payload.([]any)
			if name != "onWords" || !ok || len(args) != 1 {
				return
			}
			raw, _ := args[0].(string)
			done(parseWordRanges(raw))
		},
	}
}

func parseWordRanges(raw string) [][2]int {
	var out [][2]int
	for _, part := range strings.Split(raw, ";") {
		a, b, ok := strings.Cut(part, ",")
		start, err1 := strconv.Atoi(a)
		end, err2 := strconv.Atoi(b)
		if ok && err1 == nil && err2 == nil && start < end {
			out = append(out, [2]int{start, end})
		}
	}
	return out
}

// wordEnds turns UTF-16 word ranges into rune indexes: the rune each word
// starts at, to the rune after its end.
func wordEnds(text string, ranges [][2]int) map[int]int {
	if len(ranges) == 0 {
		return nil
	}
	// runeAt maps a UTF-16 offset to the rune it starts.
	runeAt := map[int]int{}
	unit := 0
	for i, r := range []rune(text) {
		runeAt[unit] = i
		unit += len(utf16.Encode([]rune{r}))
	}
	runeAt[unit] = len([]rune(text))
	ends := map[int]int{}
	for _, r := range ranges {
		start, ok1 := runeAt[r[0]]
		end, ok2 := runeAt[r[1]]
		if ok1 && ok2 {
			ends[start] = end
		}
	}
	return ends
}
