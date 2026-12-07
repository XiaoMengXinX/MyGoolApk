package backend

import (
	"strings"
	"unicode/utf8"
)

// RuleKind is what a block rule matches.
type RuleKind string

const (
	// RuleNode is one topic or product, by its full ID (Target.FullID).
	RuleNode RuleKind = "node"
	// RuleUser is an author, by UID.
	RuleUser RuleKind = "user"
	// RuleKeyword is a word in a post's text, in any case.
	RuleKeyword       RuleKind = "keyword"
	RuleTopicContains RuleKind = "topic_contains"
	RuleNodeType      RuleKind = "node_type"
)

// NodeType is the kind of node a post is filed under.
type NodeType string

const (
	NodeTopic   NodeType = "topic"
	NodeProduct NodeType = "product"
)

// Label is the node type's name as the official client words it.
func (t NodeType) Label() string {
	switch t {
	case NodeProduct:
		return "数码"
	case NodeTopic:
		return "话题"
	}
	return "节点"
}

// NodeTypeOf reads the node type from a full ID's leading digit.
func NodeTypeOf(fullID string) NodeType {
	switch {
	case strings.HasPrefix(fullID, "7"):
		return NodeProduct
	case strings.HasPrefix(fullID, "3"):
		return NodeTopic
	}
	return ""
}

// NodeFullID builds a node's full ID from its type and ID.
func NodeFullID(t NodeType, id string) string {
	prefix := map[NodeType]string{NodeTopic: "3", NodeProduct: "7"}[t]
	if prefix == "" || id == "" || len(id) > 9 {
		return ""
	}
	return prefix + strings.Repeat("0", 9-len(id)) + id
}

// BlockRule hides posts from the home feed's headline and hot tabs, or with
// Global from every list of posts and replies.
type BlockRule struct {
	Kind RuleKind `json:"kind"`
	// ID is the node's full ID, the user's UID, or the keyword.
	ID string `json:"id"`
	// Title is the node's or the user's name. A node rule also matches posts
	// tagged with its name.
	Title   string `json:"title,omitempty"`
	LogoURL string `json:"logo,omitempty"`
	Global  bool   `json:"global,omitempty"`
}

// Valid reports whether the rule names something to block.
func (r BlockRule) Valid() bool {
	switch r.Kind {
	case RuleNode, RuleUser:
		return r.ID != ""
	case RuleNodeType:
		return NodeType(r.ID) == NodeTopic || NodeType(r.ID) == NodeProduct
	case RuleKeyword:
		return ValidBlockKeyword(r.ID)
	case RuleTopicContains:
		return strings.TrimSpace(r.ID) != ""
	}
	return false
}

// Same reports whether r and o block the same thing, whatever their scope.
func (r BlockRule) Same(o BlockRule) bool {
	if r.Kind != o.Kind {
		return false
	}
	if r.Kind == RuleKeyword || r.Kind == RuleTopicContains {
		return strings.EqualFold(r.ID, o.ID)
	}
	return r.ID == o.ID
}

// Name is how a list shows the rule.
func (r BlockRule) Name() string {
	if r.Kind == RuleNodeType {
		return NodeType(r.ID).Label()
	}
	if r.Kind == RuleKeyword || r.Kind == RuleTopicContains {
		return r.ID
	}
	if r.Title != "" {
		return r.Title
	}
	return r.ID
}

// Keyword length limits, as the official client sets them.
const (
	MinBlockKeyword = 2
	MaxBlockKeyword = 15
)

// ValidBlockKeyword reports whether a trimmed word may be blocked.
func ValidBlockKeyword(word string) bool {
	n := utf8.RuneCountInString(word)
	return n >= MinBlockKeyword && n <= MaxBlockKeyword
}

// BlockConfig is an account's rules on the server: the home feed's, whose
// quota the three kinds share, and the blacklist's users, which are Global.
type BlockConfig struct {
	Rules []BlockRule
	Max   int
}

// BlockFilter tests posts and replies against a set of rules.
type BlockFilter struct {
	users, nodes, titles map[string]bool
	words, topicParts    []string
	nodeTypes            map[NodeType]bool
}

// NewBlockFilter gathers rules from every source; nil when there are none.
func NewBlockFilter(sets ...[]BlockRule) *BlockFilter {
	f := &BlockFilter{users: map[string]bool{}, nodes: map[string]bool{}, titles: map[string]bool{}, nodeTypes: map[NodeType]bool{}}
	n := 0
	for _, rules := range sets {
		for _, r := range rules {
			n++
			switch r.Kind {
			case RuleUser:
				f.users[r.ID] = true
			case RuleNode:
				f.nodes[r.ID] = true
				if r.Title != "" {
					f.titles[strings.ToLower(r.Title)] = true
				}
			case RuleKeyword:
				f.words = append(f.words, strings.ToLower(r.ID))
			case RuleNodeType:
				f.nodeTypes[NodeType(r.ID)] = true
			case RuleTopicContains:
				f.topicParts = append(f.topicParts, strings.ToLower(r.ID))
			}
		}
	}
	if n == 0 {
		return nil
	}
	return f
}

// Hides reports whether the post matches a rule. A node matches by its full
// ID, or by its name against the post's node title and topic tags; a
// keyword against the post's text, title, tags, node title and rating text.
func (f *BlockFilter) Hides(post Feed) bool {
	if f == nil {
		return false
	}
	if f.HidesUser(post.Author.ID) {
		return true
	}
	if t := post.Target; t != nil && (f.nodes[t.FullID] || f.nodeTypes[NodeTypeOf(t.FullID)] || f.hidesTopicName(t.Title)) {
		return true
	}
	for _, tag := range post.Tags {
		if f.hidesTopicName(tag) {
			return true
		}
	}
	texts := []string{post.Content, post.Title}
	texts = append(texts, post.Tags...)
	if post.Target != nil {
		texts = append(texts, post.Target.Title)
	}
	if post.Rating != nil {
		for _, s := range post.Rating.Sections {
			texts = append(texts, s.Text)
		}
	}
	return f.hasWord(texts...)
}

func (f *BlockFilter) hidesTopicName(name string) bool {
	name = strings.ToLower(name)
	if f.titles[name] {
		return true
	}
	for _, part := range f.topicParts {
		if strings.Contains(name, part) {
			return true
		}
	}
	return false
}

// HidesUser reports whether the author matches a user rule.
func (f *BlockFilter) HidesUser(uid string) bool {
	return f != nil && f.users[uid]
}

// HidesReply reports whether a reply's author or text matches a rule.
func (f *BlockFilter) HidesReply(r Reply) bool {
	return f != nil && (f.users[r.Author.ID] || f.hasWord(r.Content))
}

func (f *BlockFilter) hasWord(texts ...string) bool {
	for _, text := range texts {
		lower := strings.ToLower(text)
		for _, w := range f.words {
			if strings.Contains(lower, w) {
				return true
			}
		}
	}
	return false
}

// HidesEntry reports whether a list row is a post the rules hide.
func (f *BlockFilter) HidesEntry(e PageEntry) bool {
	return e.Feed != nil && f.Hides(*e.Feed)
}
