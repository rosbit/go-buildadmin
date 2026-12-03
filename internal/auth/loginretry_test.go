package auth

import (
	"testing"
	"time"
)

// TestAdminLoginGate 覆盖 PHP Auth::login 的 admin_login_retry 闸门判定。
// 迁移前 Go 侧只在登录成功时清零失败次数，任何 failure 都不会挡住下一次密码校验，
// 所以下面「达上限锁定」两例在改动前必然失败。
func TestAdminLoginGate(t *testing.T) {
	const day = int64(86400)
	now := time.Now().Unix()
	cases := []struct {
		name          string
		retry         int
		failure       int64
		lastLoginTime int64
		wantReset     bool
		wantBlocked   bool
	}{
		{"从未登录过_闸门不生效", 10, 99, 0, false, false},
		{"上限置负数_不限制", -1, 99, now - 60, false, false},
		{"上限置0_不限制", 0, 99, now - 60, false, false},
		{"未达上限_放行", 10, 3, now - 60, false, false},
		{"刚好达上限_锁定", 10, 10, now - 60, false, true},
		{"超过上限_锁定", 10, 25, now - 60, false, true},
		{"满24h_先清零重计", 10, 10, now - day - 1, true, false},
		{"满24h_但本就没有失败记录", 10, 0, now - day - 1, false, false},
		{"last_login_time在未来_不清零只判上限", 10, 10, now + 60, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reset, blocked := adminLoginGate(tc.retry, tc.failure, tc.lastLoginTime, now)
			if reset != tc.wantReset || blocked != tc.wantBlocked {
				t.Fatalf("adminLoginGate(retry=%d, failure=%d, last=%d) = (reset:%v, blocked:%v), want (reset:%v, blocked:%v)",
					tc.retry, tc.failure, tc.lastLoginTime, reset, blocked, tc.wantReset, tc.wantBlocked)
			}
		})
	}
}
