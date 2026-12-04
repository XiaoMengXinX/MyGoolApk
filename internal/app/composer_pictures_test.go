package app

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"app/internal/backend"
)

func TestPickedPictureOpensInViewerAndIsRemovedByItsButton(t *testing.T) {
	var a *App
	var pictures composerPictures
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		cx.SetTheme(newTheme())
		a = &App{cx: cx, images: newImageStore(t.TempDir(), ""), viewing: core.NewSignal[*viewer](cx, nil), viewerShown: core.NewSignal(cx, false)}
		pictures = newComposerPictures(a, cx, func() bool { return false })
		pictures.items.Set([]backend.UploadImage{{Name: "a.jpg", Data: []byte{1}}, {Name: "b.jpg", Data: []byte{2}}, {Name: "c.jpg", Data: []byte{3}}})
		return pictures.view(nil, false)
	}, nsgotest.Size(360, 200))

	app.Press("role:button 查看第2张图片")
	app.Settle()
	if v := a.viewing.GetUntracked(); v == nil || v.index != 1 || len(v.images) != 3 || v.images[1].name != "b.jpg" {
		t.Fatalf("pressing the second picture opened %+v, want the viewer at it among the three", v)
	}

	app.Press("role:button 移除第2张图片")
	app.Settle()
	left := pictures.draft()
	if len(left) != 2 || left[0].Name != "a.jpg" || left[1].Name != "c.jpg" {
		t.Fatalf("after removing the second picture the draft holds %v", left)
	}
	if !app.Exists("role:button 移除第2张图片") || app.Exists("role:button 移除第3张图片") {
		t.Fatal("the strip should show the two pictures left")
	}

	app.AccessibilityAction("role:button 查看第2张图片", "move-earlier")
	if after := pictures.draft(); after[0].Name != "c.jpg" || after[1].Name != "a.jpg" {
		t.Fatalf("moving the second picture earlier produced %v", after)
	}
}
