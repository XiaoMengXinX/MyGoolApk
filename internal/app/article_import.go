package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/nsgo-dev/nsgo/core"
)

// Imported documents are loaded into the editor as a single transaction.
const maxMarkdownImport = 1 << 20

func readMarkdownImport(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxMarkdownImport+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxMarkdownImport {
		return "", errors.New("Markdown文件须小于或等于1 MB")
	}
	body := strings.TrimPrefix(string(data), "\uFEFF")
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return "", errors.New("请选择UTF-8编码的Markdown文件")
	}
	if strings.TrimSpace(body) == "" {
		return "", errors.New("Markdown文档是空的")
	}
	return strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n"), nil
}

func fetchMarkdownImport(ctx context.Context, address string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败（HTTP %d）", resp.StatusCode)
	}
	if content := resp.Header.Get("Content-Type"); strings.HasPrefix(content, "text/html") {
		return "", errors.New("链接指向网页，请使用Markdown原始文件链接")
	}
	return readMarkdownImport(resp.Body)
}

func (a *articleComposer) importMarkdown(text string) error {
	if !a.markdown.GetUntracked() {
		if err := a.changeMode(true); err != nil {
			return err
		}
	}
	state := a.source.State()
	tr := state.Tr()
	if strings.TrimSpace(a.sourceText()) != "" {
		tr.SetSelection(richeditor.SelectionAtEnd(state.Doc))
		text = "\n\n" + text
	} else {
		tr.SetSelection(richeditor.NewAllSelection(state.Doc))
	}
	a.source.Dispatch(tr.ReplaceSelection(richeditor.MaxOpen(markdownParagraphs(state.Schema, text), false)).ScrollIntoView())
	return nil
}

func (a *articleComposer) editorOptions(cx *core.Scope, publishing func() bool, toggleMarkdown, blur func(), showError func(string)) (core.Node, core.Node) {
	linkOpen := core.NewSignal(cx, false)
	busy := core.NewSignal(cx, false)
	pageCtx := cx.Context()
	load := func(read func(context.Context) (string, error)) {
		busy.Set(true)
		go func() {
			body, err := read(pageCtx)
			cx.Post(func() {
				busy.Set(false)
				if !a.markdownTools.GetUntracked() {
					return
				}
				if err == nil {
					err = a.importMarkdown(body)
				}
				if err != nil {
					showError("导入失败：" + err.Error())
				}
			})
		}()
	}
	pick := func() {
		blur()
		cx.PickFiles(core.PickFilesOptions{Title: "选择Markdown文件", Types: []string{".md", ".markdown", "text/markdown", "text/plain"}},
			func(files []core.File, err error) {
				if err != nil {
					showError("导入失败：" + err.Error())
				}
				if len(files) == 0 {
					return
				}
				load(func(context.Context) (string, error) {
					file := files[0]
					if file.Temporary {
						defer os.Remove(file.Path)
					}
					r, err := file.Open()
					if err != nil {
						return "", err
					}
					defer r.Close()
					return readMarkdownImport(r)
				})
			})
	}
	file := popupAction(&symbols.Folder, "导入Markdown文件", pick)
	link := popupAction(&symbols.Link, "从Markdown链接导入", func() { blur(); linkOpen.Set(true) })
	file.Disabled, link.Disabled = busy.Get, busy.Get
	const toolsLabel = "Markdown编辑工具"
	markdown := base.MenuItem{
		Label: toolsLabel, Checked: a.markdownTools.Get, Disabled: publishing, OnSelect: toggleMarkdown,
		Style: core.Style{Direction: core.Row, Height: core.Pt(48), Padding: core.Symmetric(0, 12), Gap: 8, AlignItems: core.AlignCenter},
		Children: []core.Node{
			row(core.Style{Width: core.Pt(20), Height: core.Pt(20), AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, "",
				core.View{
					Style: core.Style{Width: core.Pt(17), Height: core.Pt(17), CornerRadius: 3, BorderWidth: 2,
						AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter},
					ClassFunc: func() string {
						if a.markdownTools.Get() {
							return "bg-primary border-primary"
						}
						return "border-outline"
					},
					Children: []core.Node{core.Show{When: a.markdownTools.Get, Then: func(*core.Scope) core.Node {
						return icon(&symbols.Check, 13, "text-on-primary")
					}}},
				}),
			label(toolsLabel, textSecondary, 500, "text-on-surface"),
		},
	}
	menu := iconActionPopup("编辑选项", core.Show{When: busy.Get, Then: func(*core.Scope) core.Node {
		return spinner()
	}, Else: func(*core.Scope) core.Node { return icon(&symbols.More, 24, "text-on-surface-variant") }},
		func() []popupItem {
			item := popupItem{MenuItem: markdown, glyph: &symbols.Article}
			if a.markdownTools.Get() {
				return []popupItem{item, file, link}
			}
			return []popupItem{item}
		})
	sheet := core.Dynamic(func(cx *core.Scope) core.Node {
		if !linkOpen.Get() {
			return nil
		}
		address := core.NewSignal(cx, "")
		href := func() string { return strings.TrimSpace(address.Get()) }
		valid := func() bool { return postImageURL(href()) != "" && !strings.HasPrefix(href(), "//") }
		close := func() { linkOpen.Set(false) }
		return a.app.bottomSheet(linkOpen.Get, close,
			core.Input{Label: "Markdown文件链接", Placeholder: "https://", Value: address.Get, OnChange: address.Set,
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})},
			filledButton("导入", valid, func() {
				target := href()
				cx.DismissKeyboard()
				close()
				load(func(ctx context.Context) (string, error) { return fetchMarkdownImport(ctx, target) })
			}))
	})
	return menu, sheet
}
