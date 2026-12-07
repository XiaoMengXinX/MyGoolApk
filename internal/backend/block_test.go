package backend

import "testing"

// The cases follow what the official client hid on 2026-12-06: a node by
// its tid or by a tag of its name, a keyword in the text or tags but not in
// the device name.
func TestBlockFilterMatchesTheOfficialFields(t *testing.T) {
	product := &Target{FullID: "7000005636", Title: "REDMI K100 Pro Max", Product: true}
	topic := &Target{FullID: "3000134892", Title: "鸿蒙7"}
	f := NewBlockFilter(
		[]BlockRule{{Kind: RuleNode, ID: "3000125029", Title: "HyperOS4"}, {Kind: RuleKeyword, ID: "IPHONE"}},
		[]BlockRule{{Kind: RuleUser, ID: "25172729"}},
	)
	for _, tc := range []struct {
		name string
		post Feed
		want bool
	}{
		{"tag of a blocked node", Feed{Target: product, Tags: []string{"小米18", "HyperOS4"}}, true},
		{"node by full ID", Feed{Target: &Target{FullID: "3000125029", Title: "改名后的话题"}}, true},
		{"keyword in another case", Feed{Content: "在非 iPhone Duo 的直板机上"}, true},
		{"keyword in a tag", Feed{Tags: []string{"iPhone18ProMax"}}, true},
		{"keyword in the node title", Feed{Target: &Target{FullID: "7000005091", Title: "iPhone Duo"}}, true},
		{"keyword in rating text", Feed{Rating: &FeedRating{Sections: []RatingSection{{Text: "比 iphone 好"}}}}, true},
		{"keyword only in the device", Feed{Device: "iPhone 17 Pro", Target: topic}, false},
		{"blocked author", Feed{Author: Author{ID: "25172729"}}, true},
		{"other post", Feed{Author: Author{ID: "1"}, Target: topic, Content: "鸿蒙"}, false},
	} {
		if got := f.Hides(tc.post); got != tc.want {
			t.Errorf("%s: Hides = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestBlockFilterReplies(t *testing.T) {
	f := NewBlockFilter([]BlockRule{{Kind: RuleUser, ID: "7", Global: true}, {Kind: RuleKeyword, ID: "广告", Global: true}})
	if !f.HidesReply(Reply{Author: Author{ID: "7"}}) || !f.HidesReply(Reply{Content: "这是广告"}) {
		t.Error("a blocked reply is shown")
	}
	if f.HidesReply(Reply{Author: Author{ID: "8"}, Content: "正常"}) {
		t.Error("another reply is hidden")
	}
	if NewBlockFilter(nil, []BlockRule{}) != nil {
		t.Error("no rules make a filter")
	}
}

func TestNodeFullID(t *testing.T) {
	if got := NodeFullID(NodeProduct, "5636"); got != "7000005636" {
		t.Errorf("product = %q", got)
	}
	if got := NodeFullID(NodeTopic, "125029"); got != "3000125029" {
		t.Errorf("topic = %q", got)
	}
}

func TestTopicSubstringAndNodeCategoryRules(t *testing.T) {
	substring := NewBlockFilter([]BlockRule{{Kind: RuleTopicContains, ID: "hyperos"}})
	for _, tc := range []struct {
		feed Feed
		want bool
	}{
		{Feed{Content: "提到了HyperOS"}, false},
		{Feed{Tags: []string{"HyperOS4"}}, true},
		{Feed{Target: &Target{Title: "我的HyperOS主题"}}, true},
	} {
		if got := substring.Hides(tc.feed); got != tc.want {
			t.Errorf("Hides(%+v) = %t, want %t", tc.feed, got, tc.want)
		}
	}
	category := NewBlockFilter([]BlockRule{{Kind: RuleNodeType, ID: string(NodeProduct)}})
	if !category.Hides(Feed{Target: &Target{FullID: "7000005636"}}) ||
		category.Hides(Feed{Target: &Target{FullID: "3000134892"}}) || category.Hides(Feed{Tags: []string{"数码"}}) {
		t.Error("node category must match the target's actual type")
	}
}
