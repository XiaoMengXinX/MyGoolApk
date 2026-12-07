//go:build darwin || ios

package app

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// cfRange is CoreFoundation's CFRange.
type cfRange struct{ location, length int }

var appleWords struct {
	once            sync.Once
	ok              bool
	stringCreate    func(alloc uintptr, bytes unsafe.Pointer, n int, encoding uint32, external bool) uintptr
	stringLength    func(s uintptr) int
	localeCreate    func(alloc, identifier uintptr) uintptr
	tokenizerCreate func(alloc, s uintptr, r cfRange, options uint, locale uintptr) uintptr
	advance         func(tokenizer uintptr) uint
	currentRange    func(tokenizer uintptr) cfRange
	release         func(obj uintptr)
}

func init() { systemWordRanges = cfWordRanges }

const (
	cfStringEncodingUTF8 = 0x08000100
	cfTokenizerUnitWord  = 0
	cfTokenizerTokenNone = 0
)

func cfString(s string) uintptr {
	if s == "" {
		s = " "
	}
	b := []byte(s)
	return appleWords.stringCreate(0, unsafe.Pointer(&b[0]), len(b), cfStringEncodingUTF8, false)
}

// cfWordRanges splits text with CFStringTokenizer in Chinese, which
// segments Chinese with its dictionary, as NLTokenizer does.
func cfWordRanges(text string) [][2]int {
	w := &appleWords
	w.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_LOCAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&w.stringCreate, cf, "CFStringCreateWithBytes")
		purego.RegisterLibFunc(&w.stringLength, cf, "CFStringGetLength")
		purego.RegisterLibFunc(&w.localeCreate, cf, "CFLocaleCreate")
		purego.RegisterLibFunc(&w.tokenizerCreate, cf, "CFStringTokenizerCreate")
		purego.RegisterLibFunc(&w.advance, cf, "CFStringTokenizerAdvanceToNextToken")
		purego.RegisterLibFunc(&w.currentRange, cf, "CFStringTokenizerGetCurrentTokenRange")
		purego.RegisterLibFunc(&w.release, cf, "CFRelease")
		w.ok = true
	})
	if !w.ok || text == "" {
		return nil
	}
	s := cfString(text)
	defer w.release(s)
	id := cfString("zh_Hans")
	defer w.release(id)
	locale := w.localeCreate(0, id)
	defer w.release(locale)
	tokenizer := w.tokenizerCreate(0, s, cfRange{0, w.stringLength(s)}, cfTokenizerUnitWord, locale)
	defer w.release(tokenizer)
	var out [][2]int
	for w.advance(tokenizer) != cfTokenizerTokenNone {
		r := w.currentRange(tokenizer)
		out = append(out, [2]int{r.location, r.location + r.length})
	}
	return out
}
