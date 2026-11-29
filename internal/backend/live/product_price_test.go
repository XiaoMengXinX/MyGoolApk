package live

import (
	"testing"

	"app/internal/backend"
)

func TestProductPricePageEntries(t *testing.T) {
	objects, err := decodeAPIObjects([]byte(`[
		{"entityType":"card","entityTemplate":"subTabFeedCard6","title":"子版块统计","entityId":"subTabFeed-6","entities":[],"extraData":"{\"final_price\":\"2591.00\",\"update_time\":\"2026-11-22 23:50\",\"feed_id\":74969250}"},
		{"entityType":"card","entityTemplate":"sortSelectCard","title":"排序规则","entities":[{"entityType":"page","title":"默认","url":"#/product/feedList?type=subTabFeed&subId=6"}]},
		{"entityType":"feed","id":75331012,"feedType":"feed","tsubid":6,"tsubtitle":"到手价","tsubdata":"{\"final_price\":3628,\"config_id\":8502,\"config_name\":\"12GB+512GB\"}"},
		{"entityType":"feed","id":2,"feedType":"feed","tsubid":6,"tsubdata":"{\"final_price\":3668.50}"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	entries := entriesFromObjects(objects)
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4", len(entries))
	}
	if c := entries[0].Card; c == nil || c.Kind != backend.CardLowestPrice || c.Title != "到手价" ||
		c.Price != "¥2591" || c.Subtitle != "2026-11-22 23:50" {
		t.Fatalf("lowest price card = %+v", c)
	}
	if c := entries[1].Card; c == nil || !c.Chooses() {
		t.Fatalf("selector = %+v", c)
	}
	for i, want := range []backend.PurchasePrice{
		{Amount: "¥3628", Configuration: "12GB+512GB"},
		{Amount: "¥3668.5"},
	} {
		if got := entries[i+2].Feed.PurchasePrice; got == nil || *got != want {
			t.Errorf("entry %d purchase price = %+v, want %+v", i+2, got, want)
		}
	}
}
