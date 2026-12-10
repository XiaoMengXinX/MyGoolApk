package app

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

// wordPick is the word picker's 动态: its text, and where its keywords go.
type wordPick struct {
	text   string
	places blockPlaces
}

// wordToken is a piece of a post's text the picker offers: a word as the
// platform's word breaker finds it, else a Chinese character or a run of
// Latin letters and digits, or a #topic#. before is the text between it and
// the token ahead of it.
type wordToken struct {
	text, before string
	topic        bool
}

// wordTokens splits text into the tokens the picker offers, by ends, the
// rune each word starts at to the rune after it (wordEnds). Emoji codes in
// brackets, punctuation and spaces fall between tokens.
func wordTokens(text string, ends map[int]int) []wordToken {
	var tokens []wordToken
	var before strings.Builder
	runes := []rune(text)
	emit := func(t string, topic bool) {
		tokens = append(tokens, wordToken{text: t, before: before.String(), topic: topic})
		before.Reset()
	}
	// closing finds the rune that ends an opening one within limit runes.
	closing := func(at int, end rune, limit int) int {
		for j := at + 1; j < len(runes) && j <= at+limit; j++ {
			if runes[j] == end {
				return j
			}
		}
		return -1
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '#':
			if j := closing(i, '#', 30); j > i+1 {
				emit(string(runes[i+1:j]), true)
				i = j
				continue
			}
		case r == '[':
			if j := closing(i, ']', 10); j > 0 {
				before.WriteString(string(runes[i : j+1]))
				i = j
				continue
			}
		case ends[i] > i:
			emit(string(runes[i:ends[i]]), false)
			i = ends[i] - 1
			continue
		case r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			j := i
			for j < len(runes) && runes[j] < utf8.RuneSelf && (unicode.IsLetter(runes[j]) || unicode.IsDigit(runes[j])) {
				j++
			}
			emit(string(runes[i:j]), false)
			i = j - 1
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			emit(string(r), false)
			continue
		}
		before.WriteRune(r)
	}
	return tokens
}

// pickedWords joins the chosen tokens into keywords: neighbours with only
// spaces between them make one word; a topic stands alone.
func pickedWords(tokens []wordToken, chosen map[int]bool) []string {
	var words []string
	var word strings.Builder
	last := -2
	flush := func() {
		if w := strings.TrimSpace(word.String()); w != "" && !slices.Contains(words, w) {
			words = append(words, w)
		}
		word.Reset()
	}
	for i, t := range tokens {
		if !chosen[i] {
			continue
		}
		joins := last == i-1 && !t.topic && !tokens[last].topic && strings.TrimSpace(t.before) == ""
		if !joins {
			flush()
		} else {
			word.WriteString(t.before)
		}
		word.WriteString(t.text)
		last = i
	}
	flush()
	return words
}

func (a *App) openWordPick(text string, places blockPlaces) {
	if len(wordTokens(text, nil)) == 0 {
		a.openKeywordSheet(nil, places)
		return
	}
	diaglog.Infof("blocks: opened word picker")
	a.blocks.words.Set(&wordPick{text: text, places: places})
}

// tokenAt is the token whose chip holds p, or the nearest chip on p's line;
// -1 off every line.
func tokenAt(frames []core.Bounds, p core.Point) int {
	best, gap := -1, core.Points(0)
	for i, f := range frames {
		if p.Y < f.Origin.Y || p.Y > f.Origin.Y+f.Size.Height {
			continue
		}
		d := core.Points(0)
		switch {
		case p.X < f.Origin.X:
			d = f.Origin.X - p.X
		case p.X > f.Origin.X+f.Size.Width:
			d = p.X - f.Origin.X - f.Size.Width
		}
		if best < 0 || d < gap {
			best, gap = i, d
		}
	}
	return best
}

// wordSheet blocks keywords picked from a 动态's text.
func (a *App) wordSheet() core.Node {
	b := &a.blocks
	return core.Func(func(cx *core.Scope) core.Node {
		chosen := core.NewSignalFunc(cx, map[int]bool{}, nil)
		words := core.NewSignalFunc[[]wordToken](cx, nil, nil)
		places := core.NewSignal(cx, placeLocalHome)
		saving := core.NewSignal(cx, false)
		open := func() bool { return b.words.Get() != nil }
		cx.Effect(func() {
			pick := b.words.Get()
			if pick == nil {
				return
			}
			core.Untracked(cx, func() struct{} {
				chosen.Set(map[int]bool{})
				// Android's breaker answers through WordBreakView, below.
				switch {
				case systemWordRanges != nil:
					words.Set(wordTokens(pick.text, wordEnds(pick.text, systemWordRanges(pick.text))))
				case cx.Env().OS() == core.OSAndroid:
					words.Set(nil)
				default:
					words.Set(wordTokens(pick.text, nil))
				}
				places.Set(pick.places)
				saving.Set(false)
				return struct{}{}
			})
		})
		close := func() {
			if !saving.GetUntracked() && b.words.GetUntracked() != nil {
				diaglog.Infof("blocks: closed word picker")
				b.words.Set(nil)
			}
		}
		picked := func() []string { return pickedWords(words.Get(), chosen.Get()) }
		valid := func() []backend.BlockRule {
			var rules []backend.BlockRule
			for _, w := range picked() {
				r := backend.BlockRule{Kind: backend.RuleKeyword, ID: w}
				if r.Valid() {
					rules = append(rules, r)
				}
			}
			return rules
		}
		save := func() {
			rules := core.Untracked(cx, valid)
			saving.Set(true)
			a.applyBlocks(rules, places.GetUntracked(), func(err error) {
				saving.Set(false)
				if err != nil {
					a.notice("屏蔽失败：" + err.Error())
					return
				}
				b.words.Set(nil)
				a.notice("已屏蔽关键词")
			})
		}
		breaker := core.Dynamic(func(cx *core.Scope) core.Node {
			pick := b.words.Get()
			if pick == nil || systemWordRanges != nil || cx.Env().OS() != core.OSAndroid {
				return nil
			}
			return androidWordBreaker(pick.text, func(ranges [][2]int) {
				words.Set(wordTokens(pick.text, wordEnds(pick.text, ranges)))
			})
		})
		// A horizontal drag over the chips selects, or clears, the run it
		// passes, from the state of the chip it starts on; a vertical one
		// scrolls them.
		var frames []core.Bounds
		var base map[int]bool
		from, selecting := -1, false
		pan := func(ev core.PanEvent) {
			at := tokenAt(frames, ev.Position)
			switch ev.Phase {
			case core.GestureBegan:
				from = at
				if from < 0 {
					return
				}
				base = chosen.GetUntracked()
				selecting = !base[from]
			case core.GestureChanged:
				if from < 0 || at < 0 {
					return
				}
				next := map[int]bool{}
				for k, v := range base {
					next[k] = v
				}
				for i := min(from, at); i <= max(from, at); i++ {
					next[i] = selecting
				}
				chosen.Set(next)
			}
		}
		tokens := core.Dynamic(func(cx *core.Scope) core.Node {
			list := words.Get()
			if list == nil {
				return column(core.Style{Height: core.Pt(96), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "", spinner())
			}
			frames = make([]core.Bounds, len(list))
			// On glass the chips are tinted, translucent tiles, as the channel
			// grid's are, over the sheet's material.
			chipRadius, offClass, onClass, onText := core.Points(8), "bg-surface-container-high", "bg-primary-container", "text-on-primary-container"
			if isGlassUI(cx) {
				chipRadius, offClass, onClass, onText = 12, "bg-on-surface/8", "bg-primary/20", "text-primary"
			}
			chips := make([]core.Node, len(list))
			for i, t := range list {
				on := func() bool { return chosen.Get()[i] }
				text := t.text
				if t.topic {
					text = "#" + text + "#"
				}
				chip := tap(text, func() {
					next := map[int]bool{}
					for k, v := range chosen.GetUntracked() {
						next[k] = v
					}
					next[i] = !next[i]
					chosen.Set(next)
				}, core.Style{Padding: core.Symmetric(6, 8), CornerRadius: chipRadius, BorderCurve: core.BorderCurveContinuous,
					MinWidth: core.Pt(32), AlignItems: core.AlignCenter}, "",
					core.Text{Content: text, Style: textStyle(textBody, 400), ClassFunc: func() string {
						if on() {
							return onText
						}
						return "text-on-surface"
					}})
				chip.ClassFunc = func() string {
					if on() {
						return onClass
					}
					return offClass
				}
				chip.Role, chip.Checked = core.RoleCheckbox, on
				chip.OnLayout = func(b core.Bounds) { frames[i] = b }
				chips[i] = chip
			}
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: chips,
				OnPan: pan, PanActivation: core.PanActivation{ActiveOffsetX: 8, FailOffsetY: 8}}
		})
		result := func() string {
			ws := picked()
			if len(ws) == 0 {
				return "点选或横向滑过字词，相邻的会连成一个关键词"
			}
			var bad []string
			for _, w := range ws {
				if !backend.ValidBlockKeyword(w) {
					bad = append(bad, w)
				}
			}
			out := "将屏蔽：" + strings.Join(ws, "、")
			if len(bad) > 0 {
				out += "。关键词需要2-15字，「" + strings.Join(bad, "」「") + "」不会屏蔽"
			}
			return out
		}
		return a.bottomSheet(open, close,
			label("选词屏蔽", textTitle, 500, "text-on-surface"),
			core.Text{ContentFunc: result, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)},
			sheetScroll(core.Scroll{Style: core.Style{MaxHeight: core.Pt(280)}, Children: []core.Node{tokens}}),
			breaker,
			column(core.Style{Gap: 8}, "", label("生效范围", textSecondary, 500, "text-on-surface-variant"),
				a.blockPlaceChoices(places, func() blockPlaces { return placeLocalHome | placeLocalGlobal | placeCloudHome }, false, saving.Get)),
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
				textButtonWithDisabled("取消", close, saving.Get),
				filledButton("屏蔽", func() bool { return !saving.Get() && places.Get() != 0 && len(valid()) > 0 }, save)),
		)
	})
}
