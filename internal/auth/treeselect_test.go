package auth

import "testing"

// 形状取自线上分组树：超级管理组 → [一级管理员 → 二级管理员 → 三级管理员, 内容管理]，
// id 用连续号占位（只影响同层顺序）。期望串与 PHP admin 远程下拉的显示逐字符一致。
func TestTreeSelectFlat(t *testing.T) {
	rows := []map[string]interface{}{
		{"id": int64(1), "pid": int64(0), "name": "超级管理组"},
		{"id": int64(2), "pid": int64(1), "name": "一级管理员"},
		{"id": int64(3), "pid": int64(4), "name": "三级管理员"},
		{"id": int64(4), "pid": int64(2), "name": "二级管理员"},
		{"id": int64(5), "pid": int64(1), "name": "内容管理"},
	}
	want := []string{
		"超级管理组",
		"    ├一级管理员",
		"    │    └二级管理员",
		"            └三级管理员",
		"    └内容管理",
	}

	got := TreeSelectFlat(BuildTree(rows), "name")
	if len(got) != len(want) {
		t.Fatalf("摊平行数 got %d, want %d", len(got), len(want))
	}
	for i, r := range got {
		if name, _ := r["name"].(string); name != want[i] {
			t.Errorf("第 %d 行 got %q, want %q", i+1, r["name"], want[i])
		}
		if _, ok := r["children"]; ok {
			t.Errorf("第 %d 行仍带 children", i+1)
		}
		if _, ok := r["parent"]; ok {
			t.Errorf("第 %d 行仍带 parent", i+1)
		}
	}
}
