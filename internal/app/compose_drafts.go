package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"

	"app/internal/backend"
)

const routeComposeDrafts = "compose-drafts"

type composeDraft struct {
	OriginalType                       int
	Video                              backend.PublishVideo
	ID, Kind, Topic, Document, Summary string
	EditID                             string
	EditVersion                        int
	Board                              backend.LinkTarget
	Question                           *backend.QuestionRef `json:",omitempty"`
	Section                            backend.PublishSection
	Link                               backend.Link
	Private, BigCover                  bool
	Pictures                           []draftFile
	Article                            *articleDraftState
	Review                             *productReviewDraftState
	Updated                            time.Time
}

type articleDraftState struct {
	Title                   string
	Markdown                *string
	MarkdownDocument        string `json:",omitempty"`
	MarkdownActive          bool
	MarkdownNeedsConversion bool
	Cover                   *draftFile
	Images                  map[string]draftFile
}

type productReviewDraftState struct {
	Items []string
	Draft backend.ProductReviewDraft
}

type draftFile struct {
	Name, MIME, Hash string
	URL              string `json:",omitempty"`
	Size             core.Size
	data             []byte
}

func captureDraftFile(file backend.UploadImage) draftFile {
	return draftFile{Name: file.Name, MIME: file.MIME, URL: file.URL, data: file.Data,
		Size: core.Size{Width: core.Points(file.Width), Height: core.Points(file.Height)}}
}

func (f draftFile) load(dir string) (backend.UploadImage, error) {
	file := backend.UploadImage{Name: f.Name, MIME: f.MIME, URL: f.URL, Width: int(f.Size.Width), Height: int(f.Size.Height)}
	if file.URL != "" {
		return file, nil
	}
	if key, err := hex.DecodeString(f.Hash); err != nil || len(key) != sha256.Size {
		return backend.UploadImage{}, errors.New("草稿附件索引无效")
	}
	data, err := os.ReadFile(filepath.Join(dir, f.Hash))
	file.Data = data
	return file, err
}

func (a *App) composeDraftDir() string {
	hash := sha256.Sum256([]byte(a.account.uid.GetUntracked()))
	return filepath.Join(a.dir, "compose-drafts", hex.EncodeToString(hash[:]))
}

func editDraftID(post string, version int) string {
	hash := sha256.Sum256([]byte(post))
	return "edit-" + hex.EncodeToString(hash[:]) + "-" + strconv.Itoa(version)
}

func readComposeDraft(root, id string) (*composeDraft, error) {
	data, err := os.ReadFile(filepath.Join(root, id, "draft.json"))
	if err != nil {
		return nil, err
	}
	draft, err := decodeComposeDraft(data)
	if err != nil {
		return nil, err
	}
	if draft.ID != id {
		return nil, errors.New("草稿索引无效")
	}
	return draft, nil
}

func decodeComposeDraft(data []byte) (*composeDraft, error) {
	var draft composeDraft
	if err := json.Unmarshal(data, &draft); err != nil {
		return nil, errors.New("草稿格式无效")
	}
	switch draft.Kind {
	case routeCompose:
	case routeComposeArticle:
		if draft.Article == nil {
			return nil, errors.New("草稿缺少图文正文")
		}
	case routeComposeReview:
		if draft.Review == nil || len(draft.Review.Items) != len(draft.Review.Draft.Items) {
			return nil, errors.New("草稿缺少评分项目")
		}
	case routeComposeAnswer:
		if draft.Question == nil {
			return nil, errors.New("草稿缺少问题")
		}
	default:
		return nil, errors.New("草稿类型无效")
	}
	return &draft, nil
}

func writeDraftFile(dir, name string, data []byte) error {
	file, err := os.CreateTemp(dir, ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}

func saveComposeDraft(dir string, draft composeDraft) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	media := make(map[string]bool)
	writeMedia := func(file *draftFile) error {
		if file.URL != "" {
			return nil
		}
		hash := sha256.Sum256(file.data)
		file.Hash = hex.EncodeToString(hash[:])
		media[file.Hash] = true
		if _, err := os.Stat(filepath.Join(dir, file.Hash)); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return writeDraftFile(dir, file.Hash, file.data)
	}
	for i := range draft.Pictures {
		if err := writeMedia(&draft.Pictures[i]); err != nil {
			return err
		}
	}
	if article := draft.Article; article != nil {
		if article.Cover != nil {
			if err := writeMedia(article.Cover); err != nil {
				return err
			}
		}
		for id, file := range article.Images {
			if err := writeMedia(&file); err != nil {
				return err
			}
			article.Images[id] = file
		}
	}
	draft.Updated = time.Now()
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	if err := writeDraftFile(dir, "draft.json", data); err != nil {
		return err
	}
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		if _, keep := media[file.Name()]; !keep && file.Name() != "draft.json" {
			_ = os.Remove(filepath.Join(dir, file.Name()))
		}
	}
	return nil
}

func listComposeDrafts(root string) []composeDraft {
	dirs, _ := os.ReadDir(root)
	var drafts []composeDraft
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		if draft, err := readComposeDraft(root, dir.Name()); err == nil {
			drafts = append(drafts, *draft)
		}
	}
	slices.SortFunc(drafts, func(a, b composeDraft) int { return b.Updated.Compare(a.Updated) })
	return drafts
}

func restoreComposeMedia(dir string, saved *composeDraft, pictures composerPictures, article *articleComposer) error {
	items := make([]backend.UploadImage, 0, len(saved.Pictures))
	for _, ref := range saved.Pictures {
		file, err := ref.load(dir)
		if err != nil {
			return err
		}
		items = append(items, file)
	}
	pictures.items.Set(items)
	if saved.Article != nil {
		if article == nil {
			return errors.New("草稿类型无效")
		}
		return article.restoreState(dir, saved.Article)
	}
	return nil
}

func (a *App) draftListPage(cx *core.Scope) core.Node {
	root := a.composeDraftDir()
	drafts := core.NewMemoFunc(cx, func() []composeDraft {
		a.draftsChanged.Get()
		return listComposeDrafts(root)
	}, nil)
	importing := core.NewSignal(cx, false)
	transfer := &draftImport{cx: cx, root: root, importing: importing}
	scanning := core.NewSignal(cx, false)
	pending := func() bool { return importing.Get() || a.draftWritesPending.Get() > 0 }
	desktop := cx.Env().Desktop()
	exportID := core.NewSignal(cx, "")
	clear := iconActionWithDisabled(&symbols.Delete, "清空草稿箱", func() {
		cx.ShowAlert(core.AlertConfig{Title: "清空草稿箱？", Message: "将删除这个账号在本地的所有草稿。", Actions: []core.AlertAction{
			{Label: "取消", Role: core.AlertCancel}, {Label: "清空", Role: core.AlertDestructive},
		}}, func(choice int) {
			if choice == 1 {
				a.queueDraftWrite(func() error { return os.RemoveAll(root) }, "清空草稿箱失败")
			}
		})
	}, func() bool { return len(drafts.Get()) == 0 || pending() || len(a.publishingDrafts.Get()) > 0 })
	var actions core.Node = clear
	if !desktop {
		importAction := textButtonWithDisabled("从桌面端导入", func() {
			if a.nav.native() {
				a.nav.Push(route{kind: routeQRScanner, draftImport: transfer})
			} else {
				scanning.Set(true)
			}
		}, pending)
		actions = row(core.Style{AlignItems: core.AlignCenter, Gap: 8}, "", importAction, clear)
	}
	list := core.Dynamic(func(cx *core.Scope) core.Node {
		drafts := drafts.Get()
		if len(drafts) == 0 {
			return column(fill, "", glassTopSpacer(cx), statusBlock("还没有草稿", "", "", nil))
		}
		items := make([]core.Node, 0, len(drafts))
		for _, draft := range drafts {
			kind := "动态"
			if draft.Article != nil {
				kind = "图文"
			} else if draft.Review != nil {
				kind = "点评"
			} else if draft.Question != nil {
				kind = "回答"
			}
			if draft.EditID != "" {
				kind = "编辑" + kind
			}
			title := draft.Summary
			if title == "" {
				title = "图片" + kind
			}
			right := core.Points(60)
			if desktop {
				right += 48
			}
			open := tap(title, func() {
				a.nav.Push(route{kind: draft.Kind, id: draft.Topic, board: draft.Board, question: draft.Question, draft: &draft})
			}, core.Style{Width: core.Pct(100), Direction: core.Row, AlignItems: core.AlignCenter,
				MinHeight: core.Pt(72), Padding: core.Edges{Left: 16, Right: right, Top: 8, Bottom: 8}, Gap: 16, CornerRadius: 12}, "bg-surface-container-low",
				icon(&symbols.Article, 24, "text-on-surface-variant"),
				column(fill.Merge(core.Style{Gap: 2}), "",
					core.Text{Content: title, MaxLines: 1, Class: "text-on-surface", Style: textStyle(textBody, 400)},
					label(kind+"  "+draft.Updated.Format("01-02 15:04"), textCaption, 400, "text-on-surface-variant")))
			disabled := func() bool { return pending() || a.publishingDrafts.Get()[draft.ID] }
			open.Disabled = disabled
			remove := iconActionWithDisabled(&symbols.Delete, "删除草稿", func() {
				cx.ShowAlert(core.AlertConfig{Title: "删除这篇草稿？", Actions: []core.AlertAction{
					{Label: "取消", Role: core.AlertCancel}, {Label: "删除", Role: core.AlertDestructive},
				}}, func(choice int) {
					if choice == 1 {
						dir := filepath.Join(root, draft.ID)
						a.queueDraftWrite(func() error { return os.RemoveAll(dir) }, "删除草稿失败")
					}
				})
			}, disabled)
			var export core.Node
			if desktop {
				button := iconAction(&symbols.Devices, "导出到手机", func() { exportID.Set(draft.ID) })
				button.Disabled = disabled
				button.Style.Position, button.Style.Right = core.Absolute, core.Pt(52)
				export = button
			}
			remove.Style.Position, remove.Style.Right = core.Absolute, core.Pt(4)
			items = append(items, row(core.Style{AlignItems: core.AlignCenter}, "", open, export, remove))
		}
		return core.Scroll{Style: fill, Children: []core.Node{glassTopSpacer(cx), column(core.Style{Padding: core.All(12), Gap: 8}, "", items...)}}
	})
	importProgress := core.Show{When: importing.Get, Then: func(*core.Scope) core.Node {
		return row(core.Style{Padding: core.Symmetric(8, 16), Gap: 12, AlignItems: core.AlignCenter}, "",
			spinner(), label("正在导入草稿和图片…", textSecondary, 400, "text-on-surface-variant"))
	}}
	return a.glassScreen(cx, titled("我的草稿箱"), actions, func(*core.Scope) core.Node {
		return core.Group{list, core.Show{When: scanning.Get, Then: func(scannerScope *core.Scope) core.Node {
			return a.draftScanner(scannerScope, func() { scanning.Set(false) }, transfer)
		}}, core.Dynamic(func(cx *core.Scope) core.Node {
			if id := exportID.Get(); id != "" {
				return a.draftExportDialog(cx, root, id, func() { exportID.Set("") })
			}
			return nil
		})}
	}, importProgress)
}

func (a *App) queueDraftWrite(write func() error, failure string) {
	previous, done := a.draftWrite, make(chan struct{})
	a.draftWrite = done
	a.draftWritesPending.Set(a.draftWritesPending.GetUntracked() + 1)
	go func() {
		if previous != nil {
			<-previous
		}
		err := write()
		close(done)
		a.cx.Post(func() {
			a.draftWritesPending.Set(a.draftWritesPending.GetUntracked() - 1)
			a.draftsChanged.Set(a.draftsChanged.GetUntracked() + 1)
			if err != nil {
				a.notice(failure)
			}
		})
	}()
}

func (a *App) setDraftPublishing(id string, publishing bool) {
	if id == "" {
		return
	}
	active := maps.Clone(a.publishingDrafts.GetUntracked())
	if publishing {
		if active == nil {
			active = make(map[string]bool)
		}
		active[id] = true
	} else {
		delete(active, id)
	}
	a.publishingDrafts.Set(active)
}

func (a *App) watchComposeDraft(cx *core.Scope, r route, observe func(), snapshot func() (composeDraft, bool)) (string, func()) {
	var id string
	switch {
	case r.draft != nil:
		id = r.draft.ID
	case r.edit != nil:
		data := r.edit.draft
		id = editDraftID(data.EditID, data.EditVersion)
	default:
		id = rand.Text()
	}
	dir := filepath.Join(a.composeDraftDir(), id)
	var dirty, started, finished bool
	hasSaved := r.draft != nil
	save := func() {
		if finished || !dirty {
			return
		}
		latest, hasContent := snapshot()
		dirty = false
		if hasContent {
			latest.ID, latest.Kind, latest.Topic = id, r.kind, r.id
			a.queueDraftWrite(func() error { return saveComposeDraft(dir, latest) }, "保存草稿失败")
		} else if hasSaved {
			a.queueDraftWrite(func() error { return os.RemoveAll(dir) }, "清理草稿失败")
		}
		hasSaved = hasContent
	}
	cx.Effect(func() {
		observe()
		if !started {
			started = true
			return
		}
		dirty = true
		cx.AfterFunc(600*time.Millisecond, save)
	})
	visible := pageVisible.Use(cx)
	cx.Effect(func() {
		if !visible() || cx.Env().Lifecycle() == core.LifecycleBackground {
			save()
		}
	})
	cx.Cleanup(save)
	cx.OnQuitRequest(func(*core.QuitRequest) { save() })
	cx.OnQuit(func(ctx context.Context) {
		save()
		a.waitDraftWrites(ctx)
	})
	return id, func() {
		finished = true
		if hasSaved {
			a.queueDraftWrite(func() error { return os.RemoveAll(dir) }, "已发布，清理草稿失败")
		}
	}
}

func (a *App) waitDraftWrites(ctx context.Context) {
	if pending := a.draftWrite; pending != nil {
		select {
		case <-pending:
		case <-ctx.Done():
		}
	}
}

func draftSummary(title, text string) string {
	if title = strings.TrimSpace(title); title != "" {
		return title
	}
	return truncateRunes(strings.TrimSpace(text), 72)
}
