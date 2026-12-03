package crud

import (
	"testing"
)

func TestSplitSearchFilters(t *testing.T) {
	relations := []Relation{{Key: "cmsCustype", Table: "ba_cms_custype", FK: "cms_custype_id"}}
	filters := []searchCond{
		{Field: "title", Operator: "LIKE", Val: "a"},
		{Field: "cmsCustype.name", Operator: "LIKE", Val: "科技"},
		{Field: "cmsCustype", Operator: "LIKE", Val: "整行"},
		{Field: "other.name", Operator: "LIKE", Val: "b"},
		{Field: "cmsCustype.", Operator: "LIKE", Val: "c"},
	}
	plain, groups := splitSearchFilters(relations, filters)
	if len(plain) != 4 {
		t.Fatalf("普通条件应为 4 条，实际 %d: %+v", len(plain), plain)
	}
	if len(groups) != 1 || len(groups["cmsCustype"]) != 1 {
		t.Fatalf("关联条件应只归到 cmsCustype 一组，实际 %+v", groups)
	}
	got := groups["cmsCustype"][0]
	if got.Field != "name" || got.Val != "科技" {
		t.Fatalf("关联条件应剥掉关系前缀，实际 %+v", got)
	}
}

func TestSplitSearchFiltersGroupsSameRelation(t *testing.T) {
	relations := []Relation{{Key: "user", Table: "ba_user", FK: "uid"}, {Key: "puser", Table: "ba_user", FK: "puid"}}
	filters := []searchCond{
		{Field: "user.nickname", Operator: "LIKE", Val: "x"},
		{Field: "puser.nickname", Operator: "LIKE", Val: "y"},
	}
	plain, groups := splitSearchFilters(relations, filters)
	if len(plain) != 0 {
		t.Fatalf("两条都该是关联条件，实际剩下 %+v", plain)
	}
	if len(groups["user"]) != 1 || len(groups["puser"]) != 1 {
		t.Fatalf("同一关联表但不同关系键要分组，实际 %+v", groups)
	}
}

func TestRelationOwnerKeyDefault(t *testing.T) {
	if (Relation{}).ownerKey() != "id" {
		t.Fatal("未声明 OwnerKey 时应引用关联表主键 id")
	}
	if (Relation{OwnerKey: "scode"}).ownerKey() != "scode" {
		t.Fatal("OwnerKey 应原样透传")
	}
}

func TestRelKey(t *testing.T) {
	cases := []struct {
		name string
		in   interface{}
		want string
	}{
		{"nil", nil, ""},
		{"int64", int64(12), "12"},
		{"int", 12, "12"},
		{"float64", float64(12), "12"},
		{"bytes", []byte("12"), "12"},
		{"string", "12", "12"},
		{"零值外键", int64(0), "0"},
	}
	for _, c := range cases {
		if got := relKey(c.in); got != c.want {
			t.Errorf("%s: relKey(%#v) = %q, 期望 %q", c.name, c.in, got, c.want)
		}
	}
}
