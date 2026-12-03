// Command migrate 是 go-buildadmin 的数据库迁移与安装命令（替代 PHP 在线安装器的 DB 部分）。
//
// 用法：
//
//	go run ./cmd/migrate -c config.yaml up          # 应用全部待执行迁移
//	go run ./cmd/migrate -c config.yaml status      # 分版本展示状态
//	go run ./cmd/migrate -c config.yaml up --admin-pass 'newPwd'   # 安装时指定默认超管密码
//
// 迁移文件位于 cmd/migrate/migration/，命名 {6位版本}_{名称}.up/.down.sql，
// 经 go:embed 内嵌；SQL 内 __PREFIX__ 占位符按 database.prefix 替换，
// 种子文件的 __ADMIN_BCRYPT__ 按 --admin-pass 的 bcrypt 散列替换（对齐 PHP hash_password）。
package main

import (
	"database/sql"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"go-buildadmin/internal/config"
)

//go:embed all:migration
var migrationFS embed.FS

const versionTable = "__PREFIX__schema_migrations"

type migration struct {
	version int
	name    string
	up      string
	down    string
}

func main() {
	cfgFile := flag.String("c", "config.yaml", "配置文件路径")
	adminPass := flag.String("admin-pass", "123456", "种子超管(admin)的明文密码（bcrypt 后替换 __ADMIN_BCRYPT__）")
	flag.Parse()

	if len(flag.Args()) == 0 {
		fmt.Fprintln(os.Stderr, "用法: migrate [-c config.yaml] up|status|down [参数]")
		os.Exit(2)
	}

	cfg, err := config.Load(*cfgFile)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	db, err := openDB(cfg)
	if err != nil {
		log.Fatalf("connect mysql: %v", err)
	}
	defer db.Close()

	migrations, err := loadMigrations(cfg.Database.Prefix, *adminPass)
	if err != nil {
		log.Fatalf("load migrations: %v", err)
	}

	cmd := flag.Arg(0)
	switch cmd {
	case "up":
		if err := applyUp(db, cfg.Database.Prefix, migrations); err != nil {
			log.Fatalf("migrate up: %v", err)
		}
	case "status":
		if err := showStatus(db, cfg.Database.Prefix, migrations); err != nil {
			log.Fatalf("migrate status: %v", err)
		}
	case "down":
		if err := applyDown(db, cfg.Database.Prefix, migrations, flag.Arg(1)); err != nil {
			log.Fatalf("migrate down: %v", err)
		}
	default:
		log.Fatalf("unknown command %q (want up|status|down)", cmd)
	}
}

// openDB 拼 MySQL DSN（时区写进 DSN，对齐 internal/db 的连接池坑说明）。
func openDB(cfg *config.Config) (*sql.DB, error) {
	c := mysql.NewConfig()
	c.Net = "tcp"
	c.Addr = fmt.Sprintf("%s:%d", cfg.Database.Host, cfg.Database.Port)
	c.User = cfg.Database.User
	c.Passwd = cfg.Database.Password
	c.DBName = cfg.Database.DBName
	c.Params = map[string]string{"charset": cfg.Database.Charset, "time_zone": "'" + cfg.Database.TimeZone + "'"}
	c.MultiStatements = true
	return sql.Open("mysql", c.FormatDSN())
}

// loadMigrations 收集全部 up/down 文件并按版本排序；替换占位符。
func loadMigrations(prefix, adminPass string) ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migration")
	if err != nil {
		return nil, err
	}
	byVersion := map[int]*migration{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		var ver int
		if _, err := fmt.Sscanf(name, "%06d_", &ver); err != nil {
			return nil, fmt.Errorf("bad migration file name %q", name)
		}
		content, err := migrationFS.ReadFile("migration/" + name)
		if err != nil {
			return nil, err
		}
		sqlText := strings.ReplaceAll(string(content), "__PREFIX__", prefix)
		hash, err := bcrypt.GenerateFromPassword([]byte(adminPass), bcrypt.DefaultCost)
		if err != nil {
			return nil, fmt.Errorf("bcrypt admin password: %w", err)
		}
		sqlText = strings.ReplaceAll(sqlText, "__ADMIN_BCRYPT__", string(hash))

		m := byVersion[ver]
		if m == nil {
			trimmed := strings.TrimSuffix(strings.TrimPrefix(name, fmt.Sprintf("%06d_", ver)), ".up.sql")
			m = &migration{version: ver, name: strings.TrimSuffix(trimmed, ".down.sql")}
			byVersion[ver] = m
		}
		if strings.HasSuffix(name, ".up.sql") {
			m.up = sqlText
		} else {
			m.down = sqlText
		}
	}
	out := make([]migration, 0, len(byVersion))
	for _, m := range byVersion {
		if m.up == "" {
			return nil, fmt.Errorf("migration %06d missing .up.sql", m.version)
		}
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

// ensureVersionTable 老库首次执行时自动建版本表。
func ensureVersionTable(db *sql.DB, prefix string) error {
	_, err := db.Exec(fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		version bigint NOT NULL,
		dirty tinyint NOT NULL DEFAULT 0,
		updated_at bigint NULL,
		PRIMARY KEY (version)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`, prefix+"schema_migrations"))
	return err
}

func applied(db *sql.DB, prefix string) (int64, bool, error) {
	rows, err := db.Query(fmt.Sprintf("SELECT version, dirty FROM %s ORDER BY version DESC LIMIT 1", prefix+"schema_migrations"))
	if err != nil {
		return 0, false, nil // 表还没数据
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, false, nil
	}
	var ver int64
	var dirty int
	if err := rows.Scan(&ver, &dirty); err != nil {
		return 0, false, err
	}
	return ver, dirty == 1, nil
}

func applyUp(db *sql.DB, prefix string, migrations []migration) error {
	if err := ensureVersionTable(db, prefix); err != nil {
		return err
	}
	cur, dirty, err := applied(db, prefix)
	if err != nil {
		return err
	}
	if dirty {
		return fmt.Errorf("database is in dirty state at version %d, run `migrate force %d` after manual repair", cur, cur)
	}
	appliedAny := false
	for _, m := range migrations {
		if int64(m.version) <= cur {
			continue
		}
		appliedAny = true
		fmt.Printf("applying %06d_%s ...\n", m.version, m.name)
		if _, err := db.Exec(m.up); err != nil {
			db.Exec(fmt.Sprintf("INSERT INTO %s (version, dirty, updated_at) VALUES (?, 1, ?) ON DUPLICATE KEY UPDATE dirty=1",
				prefix+"schema_migrations"), m.version, time.Now().Unix())
			return fmt.Errorf("apply %06d_%s: %w", m.version, m.name, err)
		}
		if _, err := db.Exec(fmt.Sprintf("INSERT INTO %s (version, dirty, updated_at) VALUES (?, 0, ?) ON DUPLICATE KEY UPDATE dirty=0, updated_at=VALUES(updated_at)",
			prefix+"schema_migrations"), m.version, time.Now().Unix()); err != nil {
			return err
		}
	}
	if !appliedAny {
		fmt.Println("migrate up: no pending migrations")
	}
	return nil
}

func applyDown(db *sql.DB, prefix string, migrations []migration, arg string) error {
	cur, _, err := applied(db, prefix)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 {
		return fmt.Errorf("down 需要步数，如: migrate down 1")
	}
	for i := len(migrations) - 1; i >= 0 && n > 0; i-- {
		m := migrations[i]
		if int64(m.version) > cur || m.down == "" {
			continue
		}
		fmt.Printf("reverting %06d_%s ...\n", m.version, m.name)
		if _, err := db.Exec(m.down); err != nil {
			return fmt.Errorf("revert %06d_%s: %w", m.version, m.name, err)
		}
		if _, err := db.Exec(fmt.Sprintf("DELETE FROM %s WHERE version=?", prefix+"schema_migrations"), m.version); err != nil {
			return err
		}
		cur = int64(m.version) - 1
		n--
	}
	return nil
}

func showStatus(db *sql.DB, prefix string, migrations []migration) error {
	if err := ensureVersionTable(db, prefix); err != nil {
		return err
	}
	cur, dirty, _ := applied(db, prefix)
	fmt.Printf("%-8s %-32s %s\n", "VERSION", "NAME", "STATUS")
	for _, m := range migrations {
		status := "pending"
		if int64(m.version) < cur {
			status = "applied"
		} else if int64(m.version) == cur {
			if dirty {
				status = "DIRTY"
			} else {
				status = "applied"
			}
		}
		fmt.Printf("%-8s %-32s %s\n", fmt.Sprintf("%06d", m.version), m.name, status)
	}
	return nil
}
