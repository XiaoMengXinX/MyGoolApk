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
	markdown := markdownMenuItem("Markdown编辑工具", a.markdownTools.Get, toggleMarkdown)
	markdown.Disabled = publishing
	menu := iconActionPopup("编辑选项", &symbols.More, busy.Get,
		func() []popupItem {
			if a.markdownTools.Get() {
				return []popupItem{markdown, file, link}
			}
			return []popupItem{markdown}
		})
	sheet := sheetFor(linkOpen.Get, false, func(cx *core.Scope, _ bool, open func() bool) core.Node {
		address := core.NewSignal(cx, "")
		href := func() string { return strings.TrimSpace(address.Get()) }
		valid := func() bool { return postImageURL(href()) != "" && !strings.HasPrefix(href(), "//") }
		close := func() { linkOpen.Set(false) }
		return a.app.bottomSheet(open, close,
			sheetTextField(cx, core.Input{Label: "Markdown文件链接", Placeholder: "https://", Value: address.Get, OnChange: address.Set,
				Class: "bg-surface-container-high text-on-surface",
				Style: textStyle(textBody, 400).Merge(core.Style{Height: core.Pt(48), Padding: core.Symmetric(0, 12), CornerRadius: 12})}),
			filledButton("导入", valid, func() {
				target := href()
				cx.DismissKeyboard()
				close()
				load(func(ctx context.Context) (string, error) { return fetchMarkdownImport(ctx, target) })
			}))
	})
	return menu, sheet
}
