package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
	"app/internal/diaglog"
)

type ruleInput int

const (
	inputKeyword ruleInput = iota
	inputTopicContains
	inputUser
	inputTopic
	inputProduct
	inputNodeType
)

var ruleInputNames = [...]string{"关键词", "话题名包含", "用户UID", "话题", "数码ID", "节点类别"}
var ruleInputHints = [...]string{"2–15字，不区分大小写", "输入话题名中的文字", "输入用户UID", "输入话题名或完整节点ID", "输入数码ID", ""}

func (k ruleInput) places() blockPlaces {
	places := placeLocalHome | placeLocalGlobal
	if k != inputTopicContains && k != inputNodeType {
		places |= placeCloudHome
	}
	if k == inputUser {
		places |= placeCloudBlacklist
	}
	return places
}

func inputForRule(r backend.BlockRule) ruleInput {
	switch r.Kind {
	case backend.RuleTopicContains:
		return inputTopicContains
	case backend.RuleUser:
		return inputUser
	case backend.RuleNodeType:
		return inputNodeType
	case backend.RuleNode:
		if backend.NodeTypeOf(r.ID) == backend.NodeProduct {
			return inputProduct
		}
		return inputTopic
	}
	return inputKeyword
}

func numericBlockID(s string) bool {
	return strings.Trim(s, "0123456789") == "" && strings.Trim(s, "0") != ""
}

func (k ruleInput) valid(s string) bool {
	switch k {
	case inputKeyword:
		return backend.ValidBlockKeyword(s)
	case inputUser:
		return numericBlockID(s)
	case inputNodeType:
		return (backend.BlockRule{Kind: backend.RuleNodeType, ID: s}).Valid()
	case inputProduct:
		return numericBlockID(s) && (len(s) <= 9 || len(s) == 10 && backend.NodeTypeOf(s) == backend.NodeProduct)
	}
	return s != ""
}

func (a *App) resolveRuleInput(ctx context.Context, k ruleInput, text string, places blockPlaces) (backend.BlockRule, error) {
	switch k {
	case inputKeyword:
		return backend.BlockRule{Kind: backend.RuleKeyword, ID: text}, nil
	case inputTopicContains:
		return backend.BlockRule{Kind: backend.RuleTopicContains, ID: text}, nil
	case inputNodeType:
		return backend.BlockRule{Kind: backend.RuleNodeType, ID: text}, nil
	case inputUser:
		u, err := a.backend.User(ctx, strings.TrimLeft(text, "0"))
		return backend.BlockRule{Kind: backend.RuleUser, ID: u.Author.ID, Title: u.Author.Name, LogoURL: u.Author.AvatarURL}, err
	case inputProduct:
		id := text
		if len(text) == 10 {
			id = strings.TrimLeft(text[1:], "0")
		}
		p, err := a.backend.Topic(ctx, "", strings.TrimLeft(id, "0"))
		return backend.BlockRule{Kind: backend.RuleNode, ID: backend.NodeFullID(backend.NodeProduct, p.ID), Title: p.Title, LogoURL: p.LogoURL}, err
	case inputTopic:
		if len(text) == 10 && numericBlockID(text) && backend.NodeTypeOf(text) == backend.NodeTopic {
			if places&placeCloudHome != 0 {
				return backend.BlockRule{}, errors.New("账号首页屏蔽需要话题名，请按名称添加")
			}
			return backend.BlockRule{Kind: backend.RuleNode, ID: text}, nil
		}
		rules, err := a.resolveTopics(ctx, []backend.BlockRule{{Kind: backend.RuleNode, Title: text}})
		if err != nil {
			return backend.BlockRule{}, err
		}
		return rules[0], nil
	}
	panic("unknown block rule input")
}

func (a *App) replaceBlockRule(old backend.BlockRule, source blockPlaces, next backend.BlockRule, destination blockPlaces, done func(error)) {
	next.Global = destination == placeCloudBlacklist || destination == placeLocalGlobal
	if old.Same(next) && source == destination {
		done(nil)
		return
	}
	switch {
	case source.store() == blockLocal && destination.store() == blockLocal:
		rules := slices.DeleteFunc(slices.Clone(a.blocks.local.GetUntracked()), func(r backend.BlockRule) bool {
			return r.Same(old) || r.Same(next)
		})
		a.setLocalBlocks(append(rules, next))
		done(nil)
	case source.store() == blockLocal:
		a.applyBlocks([]backend.BlockRule{next}, destination, func(err error) {
			if err == nil {
				a.removeLocalBlock(old)
			}
			done(err)
		})
	case destination.store() == blockLocal:
		a.setCloudBlocks([]backend.BlockRule{old}, false, func(err error) {
			if err == nil {
				a.addLocalBlocks(next)
			}
			done(err)
		})
	default:
		remove := func(err error) {
			if err != nil {
				done(err)
				return
			}
			a.setCloudBlocks([]backend.BlockRule{old}, false, done)
		}
		state := a.blocks.cloud.GetUntracked()
		if source != placeCloudHome || destination != placeCloudHome || a.cloudBlocked(next) ||
			state.config.Max <= 0 || state.homeRules() < state.config.Max {
			a.applyBlocks([]backend.BlockRule{next}, destination, remove)
			return
		}
		// Replacing a rule at quota needs the old slot. Restore it if the write fails.
		a.setCloudBlocks([]backend.BlockRule{old}, false, func(err error) {
			if err != nil {
				done(err)
				return
			}
			a.setCloudBlocks([]backend.BlockRule{next}, true, func(err error) {
				if err == nil {
					done(nil)
					return
				}
				a.applyBlocks([]backend.BlockRule{old}, source, func(restoreErr error) {
					done(errors.Join(err, restoreErr))
				})
			})
		})
	}
}

func (a *App) blockRuleEditor() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		editor := a.blocks.editor
		kind := core.NewSignal(cx, inputKeyword)
		choosingKind := core.NewSignal(cx, false)
		text := core.NewSignal(cx, "")
		places := core.NewSignal(cx, blockPlaces(0))
		saving := core.NewSignal(cx, false)
		errText := core.NewSignal(cx, "")
		var fieldRef core.Ref
		open := func() bool { return editor.Get() != nil }
		var lastEdit *blockEdit
		displayed := core.NewMemo(cx, func() *blockEdit {
			if edit := editor.Get(); edit != nil {
				lastEdit = edit
			}
			return lastEdit
		})
		cx.Effect(func() {
			if edit := editor.Get(); edit != nil {
				k, value := inputKeyword, ""
				if edit.old != nil {
					k, value = inputForRule(*edit.old), edit.old.ID
				}
				kind.Set(k)
				choosingKind.Set(false)
				text.Set(value)
				places.Set(edit.places)
				errText.Set("")
			}
		})
		close := func() {
			fieldRef.Blur()
			diaglog.Infof("blocks: closed rule editor")
			editor.Set(nil)
		}
		cancel := func() {
			if !saving.GetUntracked() {
				close()
			}
		}
		finish := func(success string) func(error) {
			saving.Set(true)
			errText.Set("")
			return func(err error) {
				saving.Set(false)
				if err != nil {
					diaglog.Warnf("blocks: rule editor failed: %v", err)
					errText.Set(err.Error())
					return
				}
				close()
				a.notice(success)
			}
		}
		fixed := func() bool {
			edit := displayed.Get()
			return edit != nil && edit.old != nil && (edit.old.Kind == backend.RuleUser || edit.old.Kind == backend.RuleNode)
		}
		allowed := func() blockPlaces {
			result := kind.Get().places()
			if edit := displayed.Get(); edit != nil && edit.old != nil && edit.old.Kind == backend.RuleNode && edit.old.Title == "" {
				result &^= placeCloudHome
			}
			return result
		}
		canSave := func() bool {
			return !saving.Get() && places.Get()&allowed() != 0 && (fixed() || kind.Get().valid(strings.TrimSpace(text.Get())))
		}
		save := func() {
			edit := editor.GetUntracked()
			if edit == nil || !canSave() {
				return
			}
			to := places.GetUntracked() & allowed()
			k, value := kind.GetUntracked(), strings.TrimSpace(text.GetUntracked())
			fieldRef.Blur()
			done := finish("已保存屏蔽规则")
			if edit.old != nil {
				next := *edit.old
				if !fixed() {
					next.ID = value
				}
				a.replaceBlockRule(*edit.old, edit.places, next, to, done)
				return
			}
			backgroundOn(cx, func(ctx context.Context) (backend.BlockRule, error) {
				return a.resolveRuleInput(ctx, k, value, to)
			}, func(rule backend.BlockRule, err error) {
				if err != nil {
					done(err)
					return
				}
				if !rule.Valid() {
					done(fmt.Errorf("找不到%s", ruleInputNames[k]))
					return
				}
				a.applyBlocks([]backend.BlockRule{rule}, to, done)
			})
		}
		remove := func() {
			edit := editor.GetUntracked()
			if edit == nil || edit.old == nil || saving.GetUntracked() {
				return
			}
			done := finish("已解除屏蔽")
			if edit.places.store() == blockLocal {
				a.removeLocalBlock(*edit.old)
				done(nil)
			} else {
				a.setCloudBlocks([]backend.BlockRule{*edit.old}, false, done)
			}
		}
		availableKind := func(k ruleInput) bool {
			return k.places()&placeCloudHome != 0 || a.localOn(localBlocks)
		}
		chooseKind := func(k ruleInput) {
			if saving.GetUntracked() || kind.GetUntracked() == k {
				return
			}
			fieldRef.Blur()
			kind.Set(k)
			text.Set("")
			places.Set(places.GetUntracked() & k.places())
			errText.Set("")
		}
		form := func() bool { return !choosingKind.Get() }
		return a.bottomSheet(open, cancel,
			core.Show{When: choosingKind.Get, Then: func(*core.Scope) core.Node {
				var options []core.Node
				for i, name := range ruleInputNames {
					k := ruleInput(i)
					if !availableKind(k) {
						continue
					}
					selected := func() bool { return kind.Get() == k }
					option := tap(name, func() {
						chooseKind(k)
						choosingKind.Set(false)
					}, core.Style{Direction: core.Row, Height: core.Pt(44), Padding: core.Symmetric(0, 12),
						CornerRadius: 10, Gap: 8, AlignItems: core.AlignCenter}, "",
						label(name, textBody, 400, "text-on-surface"), spacer,
						core.Show{When: selected, Then: func(*core.Scope) core.Node {
							return icon(&symbols.Check, 20, "text-primary")
						}})
					option.Role, option.Checked = core.RoleRadio, selected
					options = append(options, option)
				}
				return column(core.Style{Gap: 8}, "",
					row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
						plainIconAction(&symbols.Back, "返回规则表单", func() { choosingKind.Set(false) }),
						label("规则类型", textTitle, 500, "text-on-surface")),
					column(core.Style{}, "", options...))
			}},
			core.Show{When: form, Then: func(*core.Scope) core.Node {
				return column(core.Style{Gap: sheetGap}, "",
					core.Text{ContentFunc: func() string {
						if edit := displayed.Get(); edit != nil && edit.old != nil {
							return "编辑屏蔽规则"
						}
						return "添加屏蔽规则"
					}, Class: "text-on-surface", Style: textStyle(textTitle, 500)},
					core.Show{When: func() bool {
						edit := displayed.Get()
						return edit != nil && edit.old == nil && !edit.keywordOnly
					}, Then: func(cx *core.Scope) core.Node {
						switch cx.Env().OS() {
						case core.OSIOS:
							return blockRuleKindMenu(cx, kind.Get, availableKind, saving.Get, chooseKind)
						case core.OSAndroid:
							options := make([]option, 0, len(ruleInputNames))
							for i, title := range ruleInputNames {
								if availableKind(ruleInput(i)) {
									options = append(options, option{label: title, value: title})
								}
							}
							menu := optionMenuStyled(cx, "规则类型", core.AlignEnd, options,
								func() string { return ruleInputNames[kind.Get()] },
								func(value string) { chooseKind(ruleInput(slices.Index(ruleInputNames[:], value))) }, optionMenuAbove)
							return choiceRow("规则类型", menu)
						}
						button := tap("规则类型", func() {
							fieldRef.Blur()
							choosingKind.Set(true)
						}, core.Style{Direction: core.Row, Height: core.Pt(48), Padding: core.Symmetric(0, 12),
							CornerRadius: 12, Gap: 8, AlignItems: core.AlignCenter}, "bg-surface-container-high",
							label("规则类型", textBody, 400, "text-on-surface"), spacer,
							core.Text{ContentFunc: func() string { return ruleInputNames[kind.Get()] },
								Class: "text-on-surface-variant", Style: textStyle(textSecondary, 500)},
							icon(&symbols.ChevronRight, 18, "text-on-surface-variant"))
						button.Disabled = saving.Get
						return button
					}},
					core.Dynamic(func(cx *core.Scope) core.Node {
						edit := displayed.Get()
						if edit == nil {
							return nil
						}
						if fixed() {
							return label(edit.old.Name(), textBody, 500, "text-on-surface")
						}
						k := kind.Get()
						if k == inputNodeType {
							types := [...]backend.NodeType{backend.NodeTopic, backend.NodeProduct}
							return choiceRow("屏蔽类别", segmented(cx, []string{types[0].Label(), types[1].Label()},
								func() int { return slices.Index(types[:], backend.NodeType(text.Get())) },
								func(i int) { text.Set(string(types[i])) }, saving.Get))
						}
						field := core.Input{Ref: &fieldRef, Label: ruleInputNames[k], Placeholder: ruleInputHints[k], Value: text.Get,
							OnChange: text.Set, Disabled: saving.Get, OnSubmit: func(string) { save() },
							Class: "bg-surface-container-high text-on-surface",
							Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(8, 12), CornerRadius: 12})}
						if cx.Env().OS() == core.OSIOS {
							field.ReturnKeyType = core.ReturnKeyDone
						}
						return sheetTextField(cx, field)
					}),
					core.Dynamic(func(*core.Scope) core.Node {
						edit := displayed.Get()
						if edit == nil {
							return nil
						}
						return column(core.Style{Gap: 6}, "",
							label("生效范围", textSecondary, 500, "text-on-surface-variant"),
							a.blockPlaceChoices(places, allowed, edit.old != nil, saving.Get))
					}),
					core.Show{When: func() bool { return errText.Get() != "" }, Then: func(*core.Scope) core.Node {
						return core.Text{ContentFunc: errText.Get, Style: textStyle(textSecondary, 400), Class: "text-error"}
					}},
					row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "",
						core.Show{When: func() bool { edit := displayed.Get(); return edit != nil && edit.old != nil }, Then: func(*core.Scope) core.Node {
							return textButtonWithDisabled("解除屏蔽", remove, saving.Get)
						}}, spacer, textButtonWithDisabled("取消", cancel, saving.Get), filledButton("保存", canSave, save)),
				)
			}},
		)
	})
}

func blockRuleKindMenu(cx *core.Scope, selected func() ruleInput, available func(ruleInput) bool, disabled func() bool, choose func(ruleInput)) core.Node {
	const name = "规则类型"
	value := func() string { return ruleInputNames[selected()] }
	style := "gray"
	if isIOSGlass(cx) {
		style = "glass"
	}
	sizer := core.View{
		Style: core.Style{Height: core.Pt(44), Padding: core.Symmetric(0, 16), Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter},
		Children: []core.Node{
			core.Text{ContentFunc: value, MaxLines: 1, Style: textStyle(textSecondary, 500)},
			core.View{Style: core.Style{Width: core.Pt(14)}},
		},
	}
	menu := nativeMenuTrigger(func() string { return name + "，" + value() }, "", core.Style{FlexShrink: core.NoShrink}, sizer,
		func() nativeMenuButtonSpec {
			return nativeMenuButtonSpec{Style: style, Title: value(), Icon: "chevron.up.chevron.down",
				FontSize: float64(textSecondary * effectiveTextScale(cx)), Disabled: disabled()}
		},
		func(*core.Scope) []nativeMenuAction {
			actions := make([]nativeMenuAction, 0, len(ruleInputNames))
			for i, title := range ruleInputNames {
				k := ruleInput(i)
				if available(k) {
					actions = append(actions, nativeMenuAction{
						spec: nativeMenuItemSpec{Title: title, Checked: selected() == k},
						onSelect: func() {
							choose(k)
						},
					})
				}
			}
			return actions
		})
	return choiceRow(name, menu)
}
