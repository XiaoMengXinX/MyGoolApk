package app

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

func (a *App) publishSectionPicker(cx *core.Scope, board func() backend.LinkTarget, selected *core.Signal[backend.PublishSection], disabled func() bool, begin, finish func()) (core.Node, core.Node) {
	open := core.NewSignal(cx, false)
	row := core.Show{When: func() bool { return board().Param != "" }, Then: func(*core.Scope) core.Node {
		title := func() string {
			if t := selected.Get().Title; t != "" {
				return t
			}
			return "选择子板块"
		}
		choose := tap("选择子板块", func() { begin(); open.Set(true) }, core.Style{Height: core.Pt(32), MaxWidth: core.Pt(128), Padding: core.Symmetric(0, 10), BorderWidth: 1, CornerRadius: 16, JustifyContent: core.JustifyCenter}, "border-outline-variant", core.Text{ContentFunc: title, MaxLines: 1, Class: "text-on-surface-variant", Style: textStyle(textSecondary, 400)})
		choose.Disabled = disabled
		return choose
	}}
	sheet := sheetFor(open.Get, false, func(cx *core.Scope, _ bool, shown func() bool) core.Node {
		target := board()
		option := core.NewSignal[*backend.PublishSectionOption](cx, nil)
		tabs := core.NewSignalFunc[[]backend.PublishSectionOption](cx, nil, nil)
		loading := core.NewSignal(cx, false)
		failure := core.NewSignal(cx, "")
		close := func() { open.Set(false); finish() }
		choose := func(value backend.PublishSection) { selected.Set(value); close() }
		ctx := cx.Context()
		load := func() {
			loading.Set(true)
			failure.Set("")
			go func() {
				items, err := a.backend.PublishSections(ctx, target)
				cx.Post(func() {
					loading.Set(false)
					if err != nil {
						failure.Set(err.Error())
					} else {
						tabs.Set(items)
					}
				})
			}()
		}
		load()
		return a.bottomSheetWithHeader(shown, close, label("子板块", textTitle, 500, "text-on-surface"),
			core.Dynamic(func(cx *core.Scope) core.Node {
				if loading.Get() {
					return topLoading()
				}
				if err := failure.Get(); err != "" {
					return statusBlock("加载失败", err, "重试", load)
				}
				if form := option.Get(); form != nil {
					return publishSectionForm(cx, *form, selected.GetUntracked(), choose)
				}
				items := tabs.Get()
				if len(items) == 0 {
					return label("此板块没有可选子板块", textBody, 400, "text-on-surface-variant")
				}
				rows := []core.Node{listItem(nil, "不选择子板块", nil, func() { choose(backend.PublishSection{}) })}
				for _, tab := range items {
					rows = append(rows, listItem(nil, tab.Title, nil, func() {
						switch tab.ID {
						case "1", "2", "5", "6":
							option.Set(&tab)
						default:
							choose(backend.PublishSection{ID: tab.ID, Title: tab.Title})
						}
					}))
				}
				return sheetScroll(core.Scroll{Style: core.Style{MaxHeight: core.Pt(360)}, Children: []core.Node{listGroup(rows...)}})
			}))
	})
	return row, sheet
}

func publishSectionForm(cx *core.Scope, opt backend.PublishSectionOption, saved backend.PublishSection, choose func(backend.PublishSection)) core.Node {
	initial := make(map[string]string)
	if saved.ID == opt.ID {
		switch opt.ID {
		case "1", "5":
			initial["value"] = saved.Data
		default:
			var fields map[string]json.RawMessage
			_ = json.Unmarshal([]byte(saved.Data), &fields)
			for key, value := range fields {
				var initialValue string
				if json.Unmarshal(value, &initialValue) == nil {
					initial[key] = initialValue
				} else {
					initial[key] = string(value)
				}
			}
		}
	}
	values := make(map[string]*core.Signal[string])
	var fields []core.Node
	input := func(key, title string) {
		value := core.NewSignal(cx, initial[key])
		values[key] = value
		fields = append(fields, sheetTextField(cx, core.Input{Label: title, Placeholder: title, Value: value.Get, OnChange: value.Set,
			Class: "bg-surface-container-high text-on-surface",
			Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})}))
	}
	category := core.NewSignal(cx, "")
	switch opt.ID {
	case "1":
		bounds := opt.Fields[0]
		input("value", fmt.Sprintf("续航小时数（%g–%g）", bounds.Min, bounds.Max))
	case "2":
		for _, field := range opt.Fields {
			input(field.Key, field.Label)
		}
	case "5":
		input("value", "反馈等级（1–5）")
		if saved.ID == opt.ID {
			category.Set(saved.Category)
		}
		if len(opt.Categories) > 0 {
			options := []core.Node{radioSetting("不选分类", func() bool { return category.Get() == "" }, func() { category.Set("") })}
			for _, name := range opt.Categories {
				options = append(options, radioSetting(name, func() bool { return category.Get() == name }, func() { category.Set(name) }))
			}
			fields = append(fields, listGroup(options...))
		}
	case "6":
		input("final_price", "到手价（元）")
		input("config_id", "产品配置ID")
		input("config_name", "配置名称")
	}
	failure := core.NewSignal(cx, "")
	return sheetScroll(core.Scroll{Style: core.Style{MaxHeight: core.Pt(max(192, cx.Env().Window().Height-cx.Env().KeyboardHeight()-164))},
		Children: []core.Node{column(core.Style{Gap: 8}, "", append(fields,
			core.Show{When: func() bool { return failure.Get() != "" }, Then: func(*core.Scope) core.Node {
				return labelFunc(failure.Get, textCaption, 400, "text-error")
			}},
			filledButton("使用「"+opt.Title+"」", func() bool { return true }, func() {
				data, err := sectionFormData(opt, func(key string) string { return strings.TrimSpace(values[key].GetUntracked()) })
				if err != nil {
					failure.Set(err.Error())
					return
				}
				cx.DismissKeyboard()
				choose(backend.PublishSection{ID: opt.ID, Title: opt.Title, Data: data, Category: category.GetUntracked()})
			}),
		)...)}})
}

var finalPriceInput = regexp.MustCompile(`^[0-9]{1,7}(\.[0-9]{1,2})?$`)

func sectionFormData(opt backend.PublishSectionOption, value func(string) string) (string, error) {
	switch opt.ID {
	case "1":
		field := opt.Fields[0]
		raw, err := strconv.ParseFloat(value("value"), 64)
		hours := math.RoundToEven(raw*2) / 2
		if err != nil || !(raw >= field.Min && raw <= field.Max && hours >= field.Min && hours <= field.Max) {
			return "", fmt.Errorf("续航小时数应在%g–%g之间", field.Min, field.Max)
		}
		return strconv.FormatFloat(hours, 'f', 1, 64), nil
	case "2":
		scores := make(map[string]int)
		for _, field := range opt.Fields {
			input := value(field.Key)
			if input == "" || input == "0" {
				continue
			}
			score, err := strconv.Atoi(input)
			if err != nil || float64(score) < field.Min || float64(score) > field.Max {
				return "", fmt.Errorf("%s须填写%g–%g之间的整数", field.Label, field.Min, field.Max)
			}
			scores[field.Key] = score
		}
		if len(scores) == 0 {
			return "", fmt.Errorf("请至少填写一项跑分")
		}
		if (scores["geek_bench_single_score"] != 0) != (scores["geek_bench_multi_score"] != 0) {
			return "", fmt.Errorf("请同时填写GeekBench单核和多核跑分")
		}
		data, _ := json.Marshal(scores)
		return string(data), nil
	case "5":
		level := value("value")
		if len(level) != 1 || level[0] < '1' || level[0] > '5' {
			return "", fmt.Errorf("请选择1–5的反馈等级")
		}
		return level, nil
	case "6":
		price, name := value("final_price"), value("config_name")
		id, err := strconv.ParseInt(value("config_id"), 10, 64)
		p, _ := strconv.ParseFloat(price, 64)
		if !finalPriceInput.MatchString(price) || p <= 0 || err != nil || id <= 0 || name == "" {
			return "", fmt.Errorf("请填写有效价格、产品配置ID和配置名称")
		}
		data, _ := json.Marshal(map[string]any{"final_price": p, "config_id": id, "config_name": name})
		return string(data), nil
	default:
		return "", nil
	}
}
