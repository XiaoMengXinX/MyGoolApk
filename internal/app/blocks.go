package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

const routeBlockRules = "block-rules"

// blockStore says where a rule or a favorite is kept: on this device, or
// with the signed-in account on the server, which the official clients read
// too.
type blockStore int

const (
	blockLocal blockStore = iota
	blockCloud
)

func (s blockStore) label() string {
	if s == blockCloud {
		return "酷安账号"
	}
	return "本地"
}

// cloudBlocks is the signed-in account's rules as last read.
type cloudBlocks struct {
	config  backend.BlockConfig
	loaded  bool
	loading bool
	err     string
}

// homeRules counts the account's home feed rules, which its quota limits.
func (c cloudBlocks) homeRules() int {
	n := 0
	for _, r := range c.config.Rules {
		if !r.Global {
			n++
		}
	}
	return n
}

// blockRules holds the rules that hide posts: on the home feed's headline
// and hot tabs, and, for Global ones, everywhere posts and replies are
// listed.
type blockRules struct {
	local *core.Signal[[]backend.BlockRule]
	cloud *core.Signal[cloudBlocks]
	gen   int
	// reloads reads the account's rules again after a failed connection.
	reloads *reloader
	// offer is what the block sheet offers, nil while it is closed.
	offer *core.Signal[*blockOffer]
	// editor is the rule being added or edited.
	editor *core.Signal[*blockEdit]
	// words is the word picker, open while set.
	words *core.Signal[*wordPick]
}

// blockOffer is what the block sheet offers to block; words is a 动态's
// text, whose words the sheet's 选词 picks from.
type blockOffer struct {
	choices []backend.BlockRule
	words   string
}

type blockEdit struct {
	old         *backend.BlockRule
	places      blockPlaces
	keywordOnly bool
}

// blockPlaces are where new rules go, any of: the device's home feed or
// everywhere, which one rule's scope makes exclusive, and the account's home
// feed rules or its blacklist, which can both hold a user.
type blockPlaces uint8

const (
	placeLocalHome blockPlaces = 1 << iota
	placeLocalGlobal
	placeCloudHome
	placeCloudBlacklist
)

func placeOf(store blockStore, global bool) blockPlaces {
	switch {
	case store == blockLocal && global:
		return placeLocalGlobal
	case store == blockLocal:
		return placeLocalHome
	case global:
		return placeCloudBlacklist
	}
	return placeCloudHome
}

func (p blockPlaces) store() blockStore {
	if p&(placeLocalHome|placeLocalGlobal) != 0 {
		return blockLocal
	}
	return blockCloud
}

// accepts reports whether r can go to one of the places: the blacklist
// holds users only. With none chosen yet, anything can.
func (p blockPlaces) accepts(r backend.BlockRule) bool {
	return p == 0 || p&^placeCloudBlacklist != 0 || r.Kind == backend.RuleUser
}

// inPlaces reports whether a rule of every place blocks what r names.
func (a *App) inPlaces(r backend.BlockRule, places blockPlaces) bool {
	same := sameBlock(r)
	has := func(rules []backend.BlockRule, global bool) bool {
		return slices.ContainsFunc(rules, func(o backend.BlockRule) bool { return same(o) && o.Global == global })
	}
	local, cloud := a.blocks.local.Get(), a.blocks.cloud.Get().config.Rules
	for _, c := range []struct {
		place blockPlaces
		ok    bool
	}{
		{placeLocalHome, has(local, false)}, {placeLocalGlobal, has(local, true)},
		{placeCloudHome, has(cloud, false)}, {placeCloudBlacklist, has(cloud, true)},
	} {
		if places&c.place != 0 && !c.ok {
			return false
		}
	}
	return places != 0
}

// applyBlocks keeps rules in each of the places: the device's at once, then
// the account's, which the server answers for.
func (a *App) applyBlocks(rules []backend.BlockRule, places blockPlaces, done func(error)) {
	var local, cloud []backend.BlockRule
	for _, r := range rules {
		if places&(placeLocalHome|placeLocalGlobal) != 0 {
			r.Global = places&placeLocalGlobal != 0
			local = append(local, r)
		}
		if places&placeCloudHome != 0 && !a.cloudBlocked(backend.BlockRule{Kind: r.Kind, ID: r.ID}) {
			r.Global = false
			cloud = append(cloud, r)
		}
		if places&placeCloudBlacklist != 0 && r.Kind == backend.RuleUser && !a.cloudBlocked(backend.BlockRule{Kind: r.Kind, ID: r.ID, Global: true}) {
			r.Global = true
			cloud = append(cloud, r)
		}
	}
	if len(local) > 0 {
		a.addLocalBlocks(local...)
	}
	if len(cloud) == 0 {
		done(nil)
		return
	}
	a.setCloudBlocks(cloud, true, done)
}

func (p blockPlaces) hint() string {
	switch {
	case p == 0:
		return "选择生效范围和要屏蔽的内容"
	case p&placeCloudBlacklist != 0 && p&placeLocalGlobal != 0:
		return "加入酷安账号黑名单，并在本地全局屏蔽"
	case p&placeCloudBlacklist != 0:
		return "加入酷安账号的黑名单，在所有列表和评论中隐藏"
	case p&placeLocalGlobal != 0:
		return "在所有帖子列表和评论中隐藏"
	}
	return "只在首页的头条和热榜生效"
}

func (a *App) newBlockRules(cx *core.Scope) {
	a.blocks = blockRules{
		local:  core.NewSignalFunc(cx, a.local.BlockRules, nil),
		cloud:  core.NewSignalFunc(cx, cloudBlocks{}, nil),
		offer:  core.NewSignalFunc[*blockOffer](cx, nil, nil),
		editor: core.NewSignalFunc[*blockEdit](cx, nil, nil),
		words:  core.NewSignalFunc[*wordPick](cx, nil, nil),
	}
	a.blocks.reloads = newReloader(cx, a.loadCloudBlocks)
	if a.backend.SessionUID() != "" {
		a.loadCloudBlocks()
	}
}

// blockFilter tests posts against the rules for a list: every rule on the
// home feed's headline and hot tabs, the Global ones elsewhere.
func (a *App) blockFilter(home bool) *backend.BlockFilter {
	return a.listBlockFilter(home, "")
}
func (a *App) profileBlockFilter(uid string) *backend.BlockFilter {
	return a.listBlockFilter(false, uid)
}
func (a *App) listBlockFilter(home bool, profileUID string) *backend.BlockFilter {
	keep := func(rules []backend.BlockRule) []backend.BlockRule {
		if home {
			return rules
		}
		return slices.DeleteFunc(slices.Clone(rules), func(r backend.BlockRule) bool { return !r.Global || (r.Kind == backend.RuleUser && r.ID == profileUID) })
	}
	var local []backend.BlockRule
	if a.localOn(localBlocks) {
		local = keep(a.blocks.local.GetUntracked())
	}
	return backend.NewBlockFilter(local, keep(a.blocks.cloud.GetUntracked().config.Rules))
}

func (a *App) watchBlocks(cx *core.Scope, refilter func()) {
	cx.Effect(func() {
		a.blocks.local.Get()
		a.blocks.cloud.Get()
		a.localOn(localBlocks)
		cx.Untrack(refilter)
	})
}

// loadCloudBlocks reads the account's rules, which the lists apply once
// they arrive.
func (a *App) loadCloudBlocks() {
	b := &a.blocks
	state := b.cloud.GetUntracked()
	if a.backend.SessionUID() == "" || state.loading {
		return
	}
	state.loading, state.err = true, ""
	b.cloud.Set(state)
	b.reloads.begin()
	b.gen++
	gen := b.gen
	// The rules are the session's: a page or menu closing does not cancel them.
	backgroundOn(a.cx, a.backend.BlockRules, func(config backend.BlockConfig, err error) {
		if gen != b.gen {
			return
		}
		if err != nil {
			diaglog.Warnf("blocks: account rules failed: %v", err)
			state := b.cloud.GetUntracked()
			state.loading, state.err = false, err.Error()
			b.cloud.Set(state)
			b.reloads.failed(err)
			return
		}
		next := cloudBlocks{config: config, loaded: true}
		diaglog.Infof("blocks: account has %d of %d home rules, %d blacklisted", next.homeRules(), config.Max, len(config.Rules)-next.homeRules())
		b.cloud.Set(next)
	})
}

// sameCloudRule reports whether two of the account's rules are one record:
// a user can be both on the home feed's rules and on the blacklist.
func sameCloudRule(r backend.BlockRule) func(backend.BlockRule) bool {
	return func(o backend.BlockRule) bool { return r.Same(o) && r.Global == o.Global }
}

// localRule is the device's rule for what r blocks, if any.
func (a *App) localRule(r backend.BlockRule) (backend.BlockRule, bool) {
	rules := a.blocks.local.GetUntracked()
	if i := slices.IndexFunc(rules, r.Same); i >= 0 {
		return rules[i], true
	}
	return backend.BlockRule{}, false
}

func (a *App) cloudBlocked(rule backend.BlockRule) bool {
	return slices.ContainsFunc(a.blocks.cloud.GetUntracked().config.Rules, sameCloudRule(rule))
}

// blockedAnywhere reports whether a rule of the device or the account
// blocks what r names.
func (a *App) blockedAnywhere(r backend.BlockRule) bool {
	_, local := a.localRule(r)
	return local || slices.ContainsFunc(a.blocks.cloud.GetUntracked().config.Rules, r.Same)
}

// setLocalBlocks keeps the device's rules and applies them to the lists.
func (a *App) setLocalBlocks(rules []backend.BlockRule) {
	a.local.BlockRules = rules
	a.saveLocalState()
	a.blocks.local.Set(rules)
}

// addLocalBlocks adds rules, or changes the scope of ones the device has.
func (a *App) addLocalBlocks(rules ...backend.BlockRule) {
	next := slices.Clone(a.blocks.local.GetUntracked())
	for _, r := range rules {
		if i := slices.IndexFunc(next, r.Same); i >= 0 {
			next[i] = r
			continue
		}
		next = append(next, r)
		diaglog.Infof("blocks: added local %s rule (global=%t)", r.Kind, r.Global)
	}
	a.setLocalBlocks(next)
}

func (a *App) removeLocalBlock(rule backend.BlockRule) {
	diaglog.Infof("blocks: removed local %s rule", rule.Kind)
	a.setLocalBlocks(slices.DeleteFunc(slices.Clone(a.blocks.local.GetUntracked()), rule.Same))
}

// setCloudBlocks writes rules to the account one at a time, then reads the
// account's rules again, as the server words them.
func (a *App) setCloudBlocks(rules []backend.BlockRule, block bool, done func(error)) {
	if block {
		state := a.blocks.cloud.GetUntracked()
		adding := 0
		for _, r := range rules {
			if !r.Global {
				adding++
			}
		}
		if adding > 0 && state.loaded && state.config.Max > 0 && state.homeRules()+adding > state.config.Max {
			done(errBlockQuota(state.config.Max))
			return
		}
	}
	backgroundOn(a.cx, func(ctx context.Context) (int, error) {
		for i, r := range rules {
			if err := a.backend.SetBlockRule(ctx, r, block); err != nil {
				return i, err
			}
		}
		return len(rules), nil
	}, func(written int, err error) {
		if err != nil {
			diaglog.Warnf("blocks: account write (block=%t, %d rules) failed: %v", block, len(rules), err)
		} else {
			diaglog.Infof("blocks: account write (block=%t, %d rules)", block, written)
		}
		a.blocks.gen++
		state := a.blocks.cloud.GetUntracked()
		state.loading = false
		state.config.Rules = slices.Clone(state.config.Rules)
		for _, r := range rules[:written] {
			state.config.Rules = slices.DeleteFunc(state.config.Rules, sameCloudRule(r))
			if block {
				state.config.Rules = append(state.config.Rules, r)
			}
		}
		a.blocks.cloud.Set(state)
		a.loadCloudBlocks()
		done(err)
	})
}

// unblockEverywhere lifts every rule of the device and the account on what
// r names.
func (a *App) unblockEverywhere(r backend.BlockRule, profileBlocked bool, done func(error)) {
	if _, ok := a.localRule(r); ok {
		a.removeLocalBlock(r)
	}
	var cloud []backend.BlockRule
	for _, c := range a.blocks.cloud.GetUntracked().config.Rules {
		if c.Same(r) {
			cloud = append(cloud, c)
		}
	}
	if profileBlocked && !slices.ContainsFunc(cloud, func(r backend.BlockRule) bool { return r.Global }) {
		r.Global = true
		cloud = append(cloud, r)
	}
	if len(cloud) == 0 {
		done(nil)
		return
	}
	a.setCloudBlocks(cloud, false, done)
}

type blockQuotaError int

func errBlockQuota(n int) error { return blockQuotaError(n) }

func (e blockQuotaError) Error() string {
	return "酷安账号最多保存" + strconv.Itoa(int(e)) + "条首页屏蔽规则"
}

// blockChoices are what a post offers to block: its node and its author.
// The topics a post cites come by name; their node IDs are read when one
// is blocked (resolveTopics).
func blockChoices(f backend.Feed) []backend.BlockRule {
	var out []backend.BlockRule
	if t := f.Target; t != nil && t.FullID != "" && backend.NodeTypeOf(t.FullID) != "" {
		out = append(out, backend.BlockRule{Kind: backend.RuleNode, ID: t.FullID, Title: t.Title, LogoURL: t.LogoURL})
	}
	for _, tag := range f.Tags {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.ContainsFunc(out, func(r backend.BlockRule) bool { return strings.EqualFold(r.Title, tag) }) {
			out = append(out, backend.BlockRule{Kind: backend.RuleNode, Title: tag})
		}
	}
	if f.Author.ID != "" {
		out = append(out, backend.BlockRule{Kind: backend.RuleUser, ID: f.Author.ID, Title: f.Author.Name, LogoURL: f.Author.AvatarURL})
	}
	return out
}

// resolveTopics reads the node IDs of the topics rules name only by title.
func (a *App) resolveTopics(ctx context.Context, rules []backend.BlockRule) ([]backend.BlockRule, error) {
	out := slices.Clone(rules)
	for i, r := range out {
		if r.Kind != backend.RuleNode || r.ID != "" {
			continue
		}
		d, err := a.backend.Topic(ctx, r.Title, "")
		if err != nil {
			return nil, err
		}
		out[i].ID, out[i].Title, out[i].LogoURL = backend.NodeFullID(backend.NodeTopic, d.ID), d.Title, d.LogoURL
		if out[i].ID == "" {
			return nil, errors.New("找不到话题「" + r.Title + "」")
		}
	}
	return out, nil
}

// sameBlock reports whether a rule blocks what choice names: a topic named
// only by its title matches a node rule of that title.
func sameBlock(choice backend.BlockRule) func(backend.BlockRule) bool {
	if choice.Kind == backend.RuleNode && choice.ID == "" {
		return func(r backend.BlockRule) bool {
			return r.Kind == backend.RuleNode && strings.EqualFold(r.Title, choice.Title)
		}
	}
	return choice.Same
}

// ruleKindLabel names a rule's kind as the official sheet's 「数码」 does.
func ruleKindLabel(r backend.BlockRule) string {
	switch r.Kind {
	case backend.RuleNode:
		if r.ID == "" {
			return "话题"
		}
		return backend.NodeTypeOf(r.ID).Label()
	case backend.RuleUser:
		return "用户"
	}
	return "关键词"
}

func scopeLabel(global bool) string {
	if global {
		return "全局"
	}
	return "首页"
}

// canBlock reports whether there is somewhere to keep a rule: the device,
// while its blocks are on, or the account.
func (a *App) canBlock() bool {
	return a.localOn(localBlocks) || a.account.uid.Get() != ""
}

// defaultStore is where a new rule or favorite goes first: the account when
// signed in or when the device's own feature is off.
func (a *App) defaultStore(feature localFeature) blockStore {
	if a.account.uid.GetUntracked() != "" || !a.localOn(feature) {
		return blockCloud
	}
	return blockLocal
}

// openBlockSheet offers what o names to block; with no choices, it asks
// for a keyword.
func (a *App) openBlockSheet(o blockOffer) {
	if !a.canBlock() {
		return
	}
	if len(o.choices) == 0 {
		a.openKeywordSheet(nil, 0)
		return
	}
	diaglog.Infof("blocks: opened sheet with %d choices", len(o.choices))
	a.blocks.offer.Set(&o)
}

// postBlockOffer is what a post offers to block: its node and author, and
// for a 动态 the words of its text.
func postBlockOffer(f backend.Feed) blockOffer {
	o := blockOffer{choices: blockChoices(f)}
	if f.Kind == backend.PostText {
		o.words = f.Content
	}
	return o
}

func (a *App) closeBlockSheet() {
	if a.blocks.offer.GetUntracked() != nil {
		diaglog.Infof("blocks: closed sheet")
		a.blocks.offer.Set(nil)
	}
}

func (a *App) openKeywordSheet(old *backend.BlockRule, places blockPlaces) {
	a.openRuleEditor(old, places, true)
}

func (a *App) openRuleEditor(old *backend.BlockRule, places blockPlaces, keywordOnly bool) {
	diaglog.Infof("blocks: opened rule editor (edit=%t)", old != nil)
	a.blocks.editor.Set(&blockEdit{old: old, places: places, keywordOnly: keywordOnly})
}

// segmented is a choice between a few labels, as a glass segmented control
// on Apple's glass UI and radio chips elsewhere.
func segmented(cx *core.Scope, names []string, selected func() int, choose func(int), disabled func() bool) core.Node {
	if isGlassUI(cx) {
		return glassSegmentedControl(cx, core.RoleRadio, names, selected, func(i int) {
			if !disabled() {
				choose(i)
			}
		})
	}
	chips := make([]core.Node, len(names))
	for i, name := range names {
		chips[i] = radioChip(name, func() bool { return selected() == i }, disabled, func() { choose(i) })
	}
	return row(core.Style{Gap: 8, AlignItems: core.AlignCenter}, "", chips...)
}

func choiceRow(title string, control core.Node) core.Node {
	return row(core.Style{Gap: 12, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween}, "",
		label(title, textBody, 400, "text-on-surface"), control)
}

// storeChoice picks where new rules or favorites go. It shows only when
// both places are open: signed in, with the device's feature on.
func (a *App) storeChoice(cx *core.Scope, feature localFeature, store *core.Signal[blockStore], disabled func() bool) core.Node {
	return core.Show{When: func() bool { return a.account.uid.Get() != "" && a.localOn(feature) }, Then: func(cx *core.Scope) core.Node {
		return choiceRow("保存到", segmented(cx, []string{blockLocal.label(), blockCloud.label()},
			func() int { return int(store.Get()) }, func(i int) { store.Set(blockStore(i)) }, disabled))
	}}
}

// blockPlaceChoices picks where and how far new rules go, any of: the home feed
// or everywhere on the device, which exclude each other, and the account's
// home feed rules or its blacklist. The blacklist holds no keyword.
func (a *App) blockPlaceChoices(places *core.Signal[blockPlaces], allowed func() blockPlaces, single bool, disabled func() bool) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		local, cloud := a.localOn(localBlocks), a.account.uid.Get() != ""
		type option struct {
			name  string
			place blockPlaces
		}
		available := allowed()
		showStore := local && cloud && available&(placeLocalHome|placeLocalGlobal) != 0 && available&(placeCloudHome|placeCloudBlacklist) != 0
		var chips []core.Node
		for _, o := range []option{{"仅首页", placeLocalHome}, {"全局", placeLocalGlobal}, {"仅首页", placeCloudHome}, {"黑名单", placeCloudBlacklist}} {
			if available&o.place == 0 || (o.place.store() == blockLocal && !local) || (o.place.store() == blockCloud && !cloud) {
				continue
			}
			name := o.name
			if showStore {
				name += "（" + o.place.store().label() + "）"
			}
			chip := compactChipWithDisabled(name, func() bool { return places.Get()&o.place != 0 }, disabled, func() {
				next := places.GetUntracked() ^ o.place
				if single {
					next &= o.place
				}
				// One local rule has one scope.
				if next&o.place != 0 && o.place&(placeLocalHome|placeLocalGlobal) != 0 {
					next &^= (placeLocalHome | placeLocalGlobal) &^ o.place
				}
				places.Set(next)
			})
			chip.Role, chip.Checked = core.RoleCheckbox, chip.Selected
			chips = append(chips, chip)
		}
		return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: chips}
	})
}

// blockSheet offers to block a post's node, the topics it cites and its
// author, or a user or topic from its page, in any of the places, or leads
// to a keyword or the words of a 动态.
func (a *App) blockSheet() core.Node {
	b := &a.blocks
	return core.Func(func(cx *core.Scope) core.Node {
		places := core.NewSignal(cx, placeLocalHome)
		chosen := core.NewSignalFunc(cx, map[string]bool{}, nil)
		saving := core.NewSignal(cx, false)
		open := func() bool { return b.offer.Get() != nil }
		// The leaving sheet keeps the last offer until its exit finishes.
		var lastOffer *blockOffer
		displayed := core.NewMemo(cx, func() *blockOffer {
			if o := b.offer.Get(); o != nil {
				lastOffer = o
			}
			return lastOffer
		})
		choices := func() []backend.BlockRule {
			if o := displayed.Get(); o != nil {
				return o.choices
			}
			return nil
		}
		cx.Effect(func() {
			offer := b.offer.Get()
			if offer == nil {
				return
			}
			core.Untracked(cx, func() struct{} {
				chosen.Set(map[string]bool{})
				saving.Set(false)
				places.Set(0)
				return struct{}{}
			})
		})
		offered := func(r backend.BlockRule) bool { return places.Get().accepts(r) }
		blocked := func(r backend.BlockRule) bool { return a.inPlaces(r, places.Get()) }
		key := func(r backend.BlockRule) string { return string(r.Kind) + ":" + r.ID + ":" + r.Title }
		picked := func() []backend.BlockRule {
			var rules []backend.BlockRule
			for _, r := range choices() {
				if chosen.Get()[key(r)] && offered(r) && !blocked(r) {
					rules = append(rules, r)
				}
			}
			return rules
		}
		save := func() {
			named, to := core.Untracked(cx, picked), places.GetUntracked()
			saving.Set(true)
			// A cited topic's node ID is read first.
			backgroundOn(a.cx, func(ctx context.Context) ([]backend.BlockRule, error) {
				return a.resolveTopics(ctx, named)
			}, func(rules []backend.BlockRule, err error) {
				if err == nil {
					a.applyBlocks(rules, to, func(err error) {
						saving.Set(false)
						if err != nil {
							a.notice("屏蔽失败：" + err.Error())
							return
						}
						a.closeBlockSheet()
						a.notice("已屏蔽")
					})
					return
				}
				saving.Set(false)
				diaglog.Warnf("blocks: topic lookup failed: %v", err)
				a.notice("屏蔽失败：" + err.Error())
			})
		}
		options := core.Dynamic(func(cx *core.Scope) core.Node {
			var chips []core.Node
			for _, r := range choices() {
				text := "「" + ruleKindLabel(r) + "」" + r.Title
				on := func() bool { return blocked(r) || chosen.Get()[key(r)] && offered(r) }
				disabled := func() bool { return saving.Get() || blocked(r) || !offered(r) }
				chips = append(chips, compactChipWithDisabled(text, on, disabled, func() {
					next := maps.Clone(chosen.GetUntracked())
					next[key(r)] = !next[key(r)]
					chosen.Set(next)
				}))
			}
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: chips}
		})
		canSave := func() bool { return !saving.Get() && places.Get() != 0 && len(picked()) > 0 }
		keywordPlaces := func() blockPlaces { return places.GetUntracked() &^ placeCloudBlacklist }
		keyword := textButton("关键词", func() {
			p := keywordPlaces()
			a.closeBlockSheet()
			a.openKeywordSheet(nil, p)
		})
		pickWords := core.Show{When: func() bool { o := displayed.Get(); return o != nil && o.words != "" }, Then: func(*core.Scope) core.Node {
			return textButton("选词", func() {
				o, p := b.offer.GetUntracked(), keywordPlaces()
				a.closeBlockSheet()
				a.openWordPick(o.words, p)
			})
		}}
		return a.bottomSheet(open, a.closeBlockSheet,
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
				column(fill.Merge(core.Style{Gap: 4}), "",
					label("选择你想屏蔽的内容", textTitle, 500, "text-on-surface"),
					core.Text{ContentFunc: func() string { return places.Get().hint() }, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)}),
				pickWords, keyword),
			column(core.Style{Gap: 8}, "", label("生效范围", textSecondary, 500, "text-on-surface-variant"),
				a.blockPlaceChoices(places, func() blockPlaces { return placeLocalHome | placeLocalGlobal | placeCloudHome | placeCloudBlacklist }, false, saving.Get)),
			column(core.Style{Gap: 8}, "", label("屏蔽对象", textSecondary, 500, "text-on-surface-variant"), options),
			row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", spacer,
				textButton("取消", a.closeBlockSheet), filledButton("屏蔽", canSave, save)),
		)
	})
}
