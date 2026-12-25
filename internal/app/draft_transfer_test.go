package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestQRCodeImagesDecode(t *testing.T) {
	for i := range 500 {
		sum := sha256.Sum256([]byte{byte(i), byte(i >> 8)})
		pair := draftPair{addresses: []netip.AddrPort{netip.MustParseAddrPort("192.168.1.5:12345"), netip.MustParseAddrPort("[fd12::2]:12345")},
			token: base64.RawURLEncoding.EncodeToString(sum[:]), fingerprint: sum}
		png, err := qrCodePNG(pair.code())
		if err != nil {
			t.Fatal(err)
		}
		if code, err := qrCodeFromImage(png); err != nil || code != pair.code() {
			t.Fatalf("code %d decodes as %q: %v", i, code, err)
		}
	}
}

func TestDraftTransferKeepsImages(t *testing.T) {
	ctx := context.Background()
	source, receiver := t.TempDir(), t.TempDir()
	cover, photo := []byte("cover original"), []byte("photo original")
	draft := composeDraft{ID: "original", Kind: routeComposeArticle, Summary: "图文草稿", Article: &articleDraftState{
		Title: "测试图文",
		Cover: &draftFile{Name: "cover.jpg", data: cover},
		Images: map[string]draftFile{
			"1": {Name: "photo.jpg", data: photo},
			"2": {Name: "same-photo.jpg", data: photo},
			"3": {URL: "https://example.com/existing.jpg"},
		},
	}}
	dir := filepath.Join(source, draft.ID)
	if err := saveComposeDraft(dir, draft); err != nil {
		t.Fatal(err)
	}
	// An imported copy must coexist with a draft already present on the receiving device.
	if err := saveComposeDraft(filepath.Join(receiver, draft.ID), draft); err != nil {
		t.Fatal(err)
	}
	saved, err := readComposeDraft(source, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	files, err := draftAttachmentHashes(*saved)
	if err != nil || len(files) != 2 {
		t.Fatalf("attachments: %v, %v", files, err)
	}
	cert, err := draftTransferCertificate()
	if err != nil {
		t.Fatal(err)
	}
	pair := draftPair{
		addresses: []netip.AddrPort{netip.MustParseAddrPort("192.168.1.5:12345"), netip.MustParseAddrPort("[fd12::2]:12345")},
		token:     base64.RawURLEncoding.EncodeToString(make([]byte, 32)), fingerprint: sha256.Sum256(cert.Certificate[0]),
	}
	png, err := qrCodePNG(pair.code())
	if err != nil {
		t.Fatal(err)
	}
	code, err := qrCodeFromImage(png)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseDraftPair(code)
	if err != nil || parsed.token != pair.token || parsed.fingerprint != pair.fingerprint || !slices.Equal(parsed.addresses, pair.addresses) {
		t.Fatal("pairing code did not round-trip")
	}
	var receipt draftTransferReceipt
	server := newDraftTransferServer(pair, cert, dir, *saved, files, func(r draftTransferReceipt) { receipt = r })
	request := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, draftTransferPath, nil)
		r.RemoteAddr = "192.168.1.9:1234"
		local := net.TCPAddrFromAddrPort(pair.addresses[0])
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, local))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set(draftDeviceHeader, base64.RawURLEncoding.EncodeToString([]byte("Google Pixel 7 Pro")))
		response := httptest.NewRecorder()
		server.Handler.ServeHTTP(response, r)
		return response
	}
	if wrong := request("other"); wrong.Code != http.StatusNotFound || receipt.Receiver.IsValid() {
		t.Fatal("an unpaired request accessed the draft")
	}
	response := request(pair.token)
	if response.Code != http.StatusOK || receipt.Device != "Google Pixel 7 Pro" || receipt.Receiver.String() != "192.168.1.9" || receipt.Sender != pair.addresses[0].Addr() {
		t.Fatalf("paired request returned %d", response.Code)
	}
	if replay := request(pair.token); replay.Code != http.StatusConflict {
		t.Fatal("the pairing code worked twice")
	}
	if err := importDraftArchive(ctx, receiver, response.Body); err != nil {
		t.Fatal(err)
	}
	got := listComposeDrafts(receiver)
	if len(got) != 2 || got[0].ID == draft.ID || got[0].Article.Title != draft.Article.Title {
		t.Fatalf("imported drafts: %+v", got)
	}
	copied := got[0]
	for _, file := range []struct {
		ref  draftFile
		data []byte
	}{{*copied.Article.Cover, cover}, {copied.Article.Images["1"], photo}, {copied.Article.Images["2"], photo}} {
		loaded, err := file.ref.load(filepath.Join(receiver, copied.ID))
		if err != nil || !bytes.Equal(loaded.Data, file.data) {
			t.Fatalf("attachment did not round-trip: %v", err)
		}
	}
	if copied.Article.Images["3"].URL != draft.Article.Images["3"].URL {
		t.Fatal("existing hosted picture was lost")
	}
}

func TestDraftTransferRejectsInvalidImports(t *testing.T) {
	pair := draftPair{
		addresses: []netip.AddrPort{netip.MustParseAddrPort("192.168.0.5:12345")},
		token:     base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
	}
	for _, host := range []string{"127.0.0.1", "8.8.8.8", "example.com"} {
		if _, err := parseDraftPair(strings.Replace(pair.code(), "192.168.0.5", host, 1)); err == nil {
			t.Fatalf("accepted address %s", host)
		}
	}
	source, receiver := t.TempDir(), t.TempDir()
	draft := composeDraft{ID: "original", Kind: routeCompose, Pictures: []draftFile{{data: []byte("original image")}}}
	dir := filepath.Join(source, draft.ID)
	if err := saveComposeDraft(dir, draft); err != nil {
		t.Fatal(err)
	}
	saved, err := readComposeDraft(source, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := writeDraftArchive(&archive, dir, *saved, []string{saved.Pictures[0].Hash}); err != nil {
		t.Fatal(err)
	}
	data := bytes.Replace(archive.Bytes(), []byte("original image"), []byte("modified image"), 1)
	if err := importDraftArchive(context.Background(), receiver, bytes.NewReader(data)); err == nil {
		t.Fatal("imported a corrupt picture")
	}
	if got := listComposeDrafts(receiver); len(got) != 0 {
		t.Fatalf("a failed import left %d visible drafts", len(got))
	}
}
