package live

import (
	"context"
	"fmt"

	"app/internal/backend"
	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) BlockRules(ctx context.Context) (backend.BlockConfig, error) {
	config, err := b.client.GetSpamWordConfigWithCtx(ctx)
	if err != nil {
		return backend.BlockConfig{}, err
	}
	out := backend.BlockConfig{Max: config.MaxCount}
	for _, n := range config.Nodes {
		out.Rules = append(out.Rules, backend.BlockRule{Kind: backend.RuleNode, ID: string(n.TargetFullID),
			Title: n.Title, LogoURL: normalizeCoolapkImage(n.Logo)})
	}
	for _, u := range config.Users {
		out.Rules = append(out.Rules, backend.BlockRule{Kind: backend.RuleUser, ID: string(u.UID),
			Title: u.Name, LogoURL: normalizeCoolapkImage(u.Logo)})
	}
	for _, k := range config.Keywords {
		out.Rules = append(out.Rules, backend.BlockRule{Kind: backend.RuleKeyword, ID: k.Title})
	}
	blocked, err := b.blacklist(ctx)
	if err != nil {
		return backend.BlockConfig{}, err
	}
	out.Rules = append(out.Rules, blocked...)
	return out, nil
}

// blacklist reads every page of the account's blacklist, which ends with a
// page that adds no user. Each page closes with a configCard of the quota.
func (b *coolapkBackend) blacklist(ctx context.Context) ([]backend.BlockRule, error) {
	var rules []backend.BlockRule
	seen := map[string]bool{}
	r := coolapk.ListRequest{Page: 1}
	for {
		objects, err := listObjects(b.client.GetBlackListWithCtx(ctx, r))
		if err != nil {
			return nil, err
		}
		added := 0
		for _, object := range objects {
			if firstAPIString(object, "entityType") != "user" {
				continue
			}
			u := authorFromObject(object)
			if u.ID == "" || seen[u.ID] {
				continue
			}
			seen[u.ID] = true
			added++
			rules = append(rules, backend.BlockRule{Kind: backend.RuleUser, ID: u.ID, Title: u.Name, LogoURL: u.AvatarURL, Global: true})
		}
		if added == 0 {
			return rules, nil
		}
		if r.FirstItem == "" {
			r.FirstItem = rules[0].ID
		}
		r.Page, r.LastItem = r.Page+1, rules[len(rules)-1].ID
	}
}

func (b *coolapkBackend) SetBlockRule(ctx context.Context, rule backend.BlockRule, block bool) error {
	c := b.client
	switch {
	case rule.Global && rule.Kind == backend.RuleUser:
		return b.SetUserBlocked(ctx, rule.ID, block)
	case rule.Global:
		return fmt.Errorf("酷安账号的全局屏蔽只支持用户")
	case rule.Kind == backend.RuleNode && block:
		return c.AddSpamNodeWithCtx(ctx, rule.ID, rule.Title)
	case rule.Kind == backend.RuleNode:
		return c.CancelSpamNodeWithCtx(ctx, rule.ID, rule.Title)
	case rule.Kind == backend.RuleUser && block:
		return c.AddSpamUserWithCtx(ctx, rule.ID)
	case rule.Kind == backend.RuleUser:
		return c.CancelSpamUserWithCtx(ctx, rule.ID)
	case rule.Kind == backend.RuleKeyword && block:
		return c.AddSpamKeywordWithCtx(ctx, rule.ID)
	case rule.Kind == backend.RuleKeyword:
		return c.CancelSpamKeywordWithCtx(ctx, rule.ID)
	}
	return fmt.Errorf("酷安账号不支持这类屏蔽规则")
}
