package app

import "testing"

func TestMatchRegionFindsKeptNames(t *testing.T) {
	for _, c := range []struct {
		province, city         string
		districts              bool
		wantProvince, wantCity string
		ok                     bool
	}{
		{"广东", "深圳", true, "广东", "深圳", true},
		{"广东省", "深圳市", true, "广东", "深圳", true},
		{"", "大连", false, "辽宁", "大连", true},
		{"北京", "东城", true, "北京", "东城", true},
		{"", "北京", false, "北京", "北京", true},
		{"内蒙古", "兴安盟", true, "内蒙古", "兴安盟", true},
		{"新疆", "伊犁哈萨克", true, "新疆", "伊犁哈萨克", true},
		{"湖北", "神农架", true, "湖北", "神农架", true},
		{"广东", "", true, "广东", "", false},
		{"", "", true, "", "", false},
	} {
		p, city, ok := matchRegion(c.province, c.city, c.districts)
		gotProvince, gotCity := "", ""
		if ok || c.province != "" {
			gotProvince = chinaRegions[p].short
		}
		if ok {
			gotCity = chinaRegions[p].places(c.districts)[city].short
		}
		if ok != c.ok || gotProvince != c.wantProvince || gotCity != c.wantCity {
			t.Errorf("matchRegion(%q, %q, %v) = %q, %q, %v; want %q, %q, %v",
				c.province, c.city, c.districts, gotProvince, gotCity, ok, c.wantProvince, c.wantCity, c.ok)
		}
	}
}
