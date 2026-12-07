package app

import (
	"slices"
	"testing"

	"app/internal/backend"
)

func TestPickedWordsJoinNeighbours(t *testing.T) {
	tokens := wordTokens("#鸿蒙7# 小米17 Pro很好[doge]，iPhone 17", nil)
	var texts []string
	for _, tk := range tokens {
		texts = append(texts, tk.text)
	}
	want := []string{"鸿蒙7", "小", "米", "17", "Pro", "很", "好", "iPhone", "17"}
	if !slices.Equal(texts, want) {
		t.Fatalf("tokens = %q", texts)
	}
	pick := func(is ...int) []string {
		chosen := map[int]bool{}
		for _, i := range is {
			chosen[i] = true
		}
		return pickedWords(tokens, chosen)
	}
	if got := pick(1, 2, 3, 4); !slices.Equal(got, []string{"小米17 Pro"}) {
		t.Errorf("小米17 Pro = %q", got)
	}
	// The emoji code and the comma part 好 from iPhone; the topic stands alone.
	if got := pick(0, 1, 6, 7, 8); !slices.Equal(got, []string{"鸿蒙7", "小", "好", "iPhone 17"}) {
		t.Errorf("words = %q", got)
	}
}

// A word breaker's ranges, in UTF-16, make whole words of the text.
func TestWordTokensFollowTheWordBreaker(t *testing.T) {
	text := "😀小米手机很好用"
	// 😀 is two UTF-16 units; 小米|手机|很|好用.
	ends := wordEnds(text, [][2]int{{2, 4}, {4, 6}, {6, 7}, {7, 9}})
	var texts []string
	for _, tk := range wordTokens(text, ends) {
		texts = append(texts, tk.text)
	}
	if !slices.Equal(texts, []string{"小米", "手机", "很", "好用"}) {
		t.Errorf("tokens = %q", texts)
	}
}

// A post offers its node, the topics it cites, and its author.
func TestPostOffersItsCitedTopics(t *testing.T) {
	f := backend.Feed{Author: backend.Author{ID: "7", Name: "作者"}, Tags: []string{"鸿蒙7", "HyperOS4", "鸿蒙7"},
		Target: &backend.Target{FullID: "3000000001", Title: "鸿蒙7"}}
	var names []string
	for _, r := range blockChoices(f) {
		names = append(names, ruleKindLabel(r)+":"+r.Title)
	}
	if !slices.Equal(names, []string{"话题:鸿蒙7", "话题:HyperOS4", "用户:作者"}) {
		t.Errorf("choices = %q", names)
	}
	cited := backend.BlockRule{Kind: backend.RuleNode, Title: "hyperos4"}
	if !sameBlock(cited)(backend.BlockRule{Kind: backend.RuleNode, ID: "3000000002", Title: "HyperOS4"}) {
		t.Error("a node rule of the same name does not block the cited topic")
	}
}

// Places combine; a user can go to the device everywhere and the account's
// blacklist at once, a keyword not to the blacklist.
func TestBlockPlacesAcceptAndLabel(t *testing.T) {
	both := placeLocalGlobal | placeCloudBlacklist
	if !both.accepts(backend.BlockRule{Kind: backend.RuleUser}) || !both.accepts(backend.BlockRule{Kind: backend.RuleKeyword}) {
		t.Error("the device takes any rule")
	}
	if placeCloudBlacklist.accepts(backend.BlockRule{Kind: backend.RuleKeyword}) {
		t.Error("the blacklist took a keyword")
	}
	if placeOf(blockCloud, true) != placeCloudBlacklist || placeOf(blockLocal, false) != placeLocalHome || both.store() != blockLocal {
		t.Error("places and stores disagree")
	}
}
