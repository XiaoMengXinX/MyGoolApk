package live

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"app/internal/backend"

	coolapk "github.com/XiaoMengXinX/CoolapkApi-Go"
)

func (b *coolapkBackend) LoadFeedShareURL(ctx context.Context, link string) (backend.Link, error) {
	res, err := b.client.LoadFeedShareURLWithCtx(ctx, link)
	if err != nil {
		return backend.Link{}, err
	}
	data, err := decodeAPIObject(res.Data)
	if err != nil {
		return backend.Link{}, err
	}
	if address := firstAPIString(data, "url"); address != "" {
		link = address
	}
	return backend.Link{URL: link, Title: firstAPIString(data, "title"),
		Subtitle: firstAPIString(data, "description"), CoverURL: normalizeCoolapkImage(firstAPIString(data, "logo"))}, nil
}

func (b *coolapkBackend) PublishVideoInfo(ctx context.Context, link string) (backend.PublishVideo, error) {
	res, err := b.client.GetPublishVideoInfoWithCtx(ctx, link)
	if err != nil {
		return backend.PublishVideo{}, err
	}
	info := embeddedJSON(res.Data)
	obj, err := decodeAPIObject(info)
	if err != nil {
		return backend.PublishVideo{}, err
	}
	return backend.PublishVideo{URL: link, Title: firstAPIString(obj, "name", "title"), Info: string(info)}, nil
}

func (b *coolapkBackend) RecentPublishBoards(ctx context.Context, page int) ([]backend.PageEntry, error) {
	res, err := b.client.GetRecentFeedTargetsWithCtx(ctx, page)
	if err != nil {
		var apiErr *coolapk.APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.Message == "/member not found.") {
			// This route can be absent for the iOS API identity.
			return nil, nil
		}
		return nil, err
	}
	data, err := decodeAPIObjects(res.Data)
	if err != nil {
		card, objectErr := decodeAPIObject(res.Data)
		if objectErr != nil {
			return nil, err
		}
		data = apiObjects(card, "entities")
	}
	var entries []backend.PageEntry
	var visit func([]map[string]any)
	visit = func(objects []map[string]any) {
		for _, object := range objects {
			id, title := apiID(object), firstAPIString(object, "title")
			if id != "" && title != "" {
				kind := firstAPIString(object, "entityType")
				if kind == "product" || kind == "topic" {
					entry := backend.PageEntry{Kind: backend.EntryProduct, ID: id, Title: title,
						LogoURL: normalizeCoolapkImage(firstAPIString(object, "logo", "pic"))}
					if kind == "topic" {
						entry.Kind, entry.ID = backend.EntryLink, "topic:"+title
					}
					entries = append(entries, entry)
					continue
				}
			}
			visit(apiObjects(object, "entities"))
		}
	}
	visit(data)
	return entries, nil
}

func (b *coolapkBackend) PublishSections(ctx context.Context, board backend.LinkTarget) ([]backend.PublishSectionOption, error) {
	var response *coolapk.RawResponse
	var err error
	if board.Kind == backend.LinkTopic {
		response, err = b.client.GetTopicDetailWithCtx(ctx, board.Param)
	} else {
		response, err = b.client.GetProductDetailWithCtx(ctx, board.Param)
	}
	if err != nil {
		return nil, err
	}
	obj, err := decodeAPIObject(response.Data)
	if err != nil {
		return nil, err
	}
	var options []backend.PublishSectionOption
	for _, row := range apiObjects(obj, "subTab") {
		id, title := firstAPIString(row, "page_name"), firstAPIString(row, "title")
		if id == "" || id == "0" || title == "" {
			continue
		}
		option := backend.PublishSectionOption{ID: id, Title: title, Categories: apiStrings(row, "category")}
		rule := apiObject(row, "rule")
		switch id {
		case "1":
			option.Fields = []backend.PublishSectionField{{Key: "hours", Label: "续航小时数",
				Min: sectionBound(rule, "min", 2), Max: sectionBound(rule, "max", 17)}}
		case "2":
			option.Fields = []backend.PublishSectionField{
				{Key: "antutu_score", Label: "安兔兔跑分", Min: 500000, Max: 5000000},
				{Key: "geek_bench_single_score", Label: "GeekBench单核", Min: 900, Max: 5000},
				{Key: "geek_bench_multi_score", Label: "GeekBench多核", Min: 2000, Max: 15000},
				{Key: "3d_mark_score", Label: "WildLife Extreme", Min: 2000, Max: 12000},
			}
			for i := range option.Fields {
				field := &option.Fields[i]
				meta := apiObject(rule, field.Key)
				if label := firstAPIString(meta, "name"); label != "" {
					field.Label = label
				}
				field.Min = sectionBound(meta, "min", field.Min)
				field.Max = sectionBound(meta, "max", field.Max)
			}
		}
		options = append(options, option)
	}
	return options, nil
}

func sectionBound(rule map[string]any, key string, fallback float64) float64 {
	value, err := strconv.ParseFloat(firstAPIString(rule, key, "default_"+key), 64)
	if err == nil && value > 0 {
		return value
	}
	return fallback
}

func publishPermission(response *coolapk.RawResponse, err error) error {
	if err != nil {
		return err
	}
	var denial string
	// A successful preflight can carry acknowledgment data. Only a message
	// in data is a publishing restriction; API status errors arrive in err.
	if response.Decode(&denial) == nil {
		if denial = cleanAPIText(denial); denial != "" {
			return errors.New(denial)
		}
	}
	return nil
}
