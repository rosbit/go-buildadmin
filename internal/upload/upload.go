// Package upload 复刻 PHP app\common\library\Upload + upload\driver\Local + Attachment 模型：
// 校验后缀/大小 → 计算 sha1 → 按 save_name 模板落盘 → 写 ba_attachment（相同 sha1 累加 quote）。
package upload

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"  // 注册 gif 解码器，用于读取图片宽高
	_ "image/jpeg" // 注册 jpeg 解码器
	_ "image/png"  // 注册 png 解码器
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rosbit/dbx"

	"go-buildadmin/internal/config"
	"go-buildadmin/internal/db"
)

// wsRe 复刻 PHP getFileNameSubstr 中过滤的字符集。
var wsRe = regexp.MustCompile(`[\s:@#?&/',=+]+`)

var topicRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// 允许的图片后缀（需与 checkIsImage 一致）。
var imageSuffixes = map[string]bool{
	"gif": true, "jpg": true, "jpeg": true, "bmp": true, "png": true, "webp": true,
}

// Attachment 是上传完成后返回给前端的附件视图（字段名对齐 PHP Attachment::toArray）。
type Attachment struct {
	ID             int64  `json:"id"`
	Topic          string `json:"topic"`
	AdminID        int64  `json:"admin_id"`
	UserID         int64  `json:"user_id"`
	URL            string `json:"url"`
	Width          int64  `json:"width"`
	Height         int64  `json:"height"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	Mimetype       string `json:"mimetype"`
	Storage        string `json:"storage"`
	Sha1           string `json:"sha1"`
	LastUploadTime int64  `json:"last_upload_time"`
	Suffix         string `json:"suffix"`
	FullURL        string `json:"full_url"`
	Quote          int64  `json:"-"` // PHP 控制器返回前会 unset(quote)，这里也不输出
}

// Save 保存上传文件并写入附件表（后台管理员侧，写 admin_id）。
// fullURLBase 为生成 full_url 的域名（如 "//admin.example.com"），空则返回相对 url。
func Save(fh *multipart.FileHeader, topic, driver string, adminID int64, fullURLBase string) (*Attachment, error) {
	return save(fh, topic, driver, adminID, 0, fullURLBase)
}

// SaveUser 前台会员侧上传（PHP api\Ajax::upload：归属写 user_id 而非 admin_id）。
func SaveUser(fh *multipart.FileHeader, topic, driver string, userID int64, fullURLBase string) (*Attachment, error) {
	return save(fh, topic, driver, 0, userID, fullURLBase)
}

func save(fh *multipart.FileHeader, topic, driver string, adminID, userID int64, fullURLBase string) (*Attachment, error) {
	cfg := config.C.Upload

	if topic == "" {
		topic = "default"
	}
	if !topicRe.MatchString(topic) {
		return nil, fmt.Errorf("Topic format error")
	}
	driver = strings.ToLower(strings.TrimSpace(driver))
	if driver == "" {
		driver = "local"
	}
	if driver != "local" {
		return nil, fmt.Errorf("Driver %s not supported", driver)
	}
	if fh == nil {
		return nil, fmt.Errorf("No files were uploaded")
	}
	if fh.Size > cfg.MaxSize {
		return nil, fmt.Errorf("上传文件过大(%sMiB)，最大允许 %sMiB",
			trimFloat(float64(fh.Size)/1024/1024), trimFloat(float64(cfg.MaxSize)/1024/1024))
	}

	name := fh.Filename
	suffix := strings.ToLower(filepath.Ext(name))
	suffix = strings.TrimPrefix(suffix, ".")
	if suffix == "" || !isAlnum(suffix) {
		suffix = "file"
	}
	if !suffixAllowed(suffix, cfg.AllowedSuffixes) {
		return nil, fmt.Errorf("The uploaded file format is not allowed")
	}

	src, err := fh.Open()
	if err != nil {
		return nil, fmt.Errorf("open upload: %w", err)
	}
	defer src.Close()

	// 先落临时文件，边写边算 sha1，避免大文件全量读入内存。
	// 临时文件放在上传目录下（<upload.dir>/.tmp）而不是系统 /tmp：
	// scratch 镜像里根本没有 /tmp，os.CreateTemp("") 会报
	// "create temp: open /tmp/up-xxx: no such file or directory"；
	// 同目录还能保证后续 rename 不跨分区。
	tmpDir := filepath.Join(cfg.Dir, ".tmp")
	if err = os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	tmp, err := os.CreateTemp(tmpDir, "up-*")
	if err != nil {
		return nil, fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		_ = os.Remove(tmpName)
	}()

	h := sha1.New()
	written, err := io.Copy(io.MultiWriter(tmp, h), src)
	if err != nil {
		return nil, fmt.Errorf("save upload: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))

	// 图片宽高：PHP 用 getimagesize，这里用 stdlib 解码配置（webp/bmp 拿不到，记 0）。
	width, height := int64(0), int64(0)
	if imageSuffixes[suffix] && isRealImage(tmpName) {
		if f, err := os.Open(tmpName); err == nil {
			if ic, _, err := image.DecodeConfig(f); err == nil {
				width, height = int64(ic.Width), int64(ic.Height)
			}
			f.Close()
		}
	}

	mimetype := detectMimetype(tmpName)
	if mimetype == "" {
		mimetype = strings.TrimSpace(fh.Header.Get("Content-Type"))
	}
	if mimetype == "" {
		mimetype = mime.TypeByExtension("." + suffix)
	}
	if mimetype == "" {
		mimetype = "application/octet-stream"
	}

	// 同一文件（sha1+topic+storage）且磁盘仍在 → 只累加引用次数。
	if existing, _ := findBySha1(sum, topic, driver); existing != nil && fileExists(existing.URL) {
		now := time.Now().Unix()
		_, _ = dbx.XStmt(db.T("attachment")).Where(dbx.Eq("id", existing.ID)).
			Update(map[string]interface{}{
				"quote":            existing.Quote + 1,
				"last_upload_time": now,
			})
		existing.Quote++
		existing.LastUploadTime = now
		existing.FullURL = joinURL(fullURLBase, existing.URL)
		return existing, nil
	}

	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	shortName := sanitizeName(base, 15)
	displayName := truncate(sanitizeName(base, 100), 100)
	if displayName == "" {
		displayName = "file"
	}
	displayName = displayName + "." + suffix

	rel := renderSaveName(cfg.SaveName, map[string]string{
		"{topic}":    topic,
		"{year}":     time.Now().Format("2006"),
		"{mon}":      time.Now().Format("01"),
		"{day}":      time.Now().Format("02"),
		"{hour}":     time.Now().Format("15"),
		"{min}":      time.Now().Format("04"),
		"{sec}":      time.Now().Format("05"),
		"{random}":   randomAlnum(16),
		"{random32}": randomAlnum(32),
		"{fileName}": shortName,
		"{suffix}":   suffix,
		"{.suffix}":  "." + suffix,
		"{fileSha1}": sum,
	})
	rel = cleanRel(rel)
	if rel == "" {
		return nil, fmt.Errorf("invalid save_name template")
	}

	full := filepath.Join(cfg.Dir, filepath.FromSlash(rel))
	if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir: %w", err)
	}
	if err = os.Rename(tmpName, full); err != nil {
		// 跨分区时 rename 会失败，退化为复制。
		if err = copyFile(tmpName, full); err != nil {
			return nil, fmt.Errorf("move file: %w", err)
		}
	}
	// os.CreateTemp 建的是 0600，必须放开读权限，否则 nginx 等其它进程无法读取。
	_ = os.Chmod(full, 0o644)

	url := strings.TrimRight(cfg.URLPrefix, "/") + "/" + rel
	now := time.Now().Unix()

	// 同 sha1 但文件已丢失：先清掉旧记录再插入。
	if existing, _ := findBySha1(sum, topic, driver); existing != nil {
		_ = dbx.XStmt(db.T("attachment")).Where(dbx.Eq("id", existing.ID)).Delete(&attachmentBean{})
	}

	if err = dbx.XStmt(db.T("attachment")).Insert(map[string]interface{}{
		"topic":            topic,
		"admin_id":         adminID,
		"user_id":          userID,
		"url":              url,
		"width":            width,
		"height":           height,
		"name":             displayName,
		"size":             written,
		"mimetype":         mimetype,
		"quote":            1,
		"storage":          driver,
		"sha1":             sum,
		"create_time":      now,
		"last_upload_time": now,
	}); err != nil {
		return nil, fmt.Errorf("save attachment: %w", err)
	}

	att := &Attachment{
		Topic:          topic,
		AdminID:        adminID,
		UserID:         userID,
		URL:            url,
		Width:          width,
		Height:         height,
		Name:           displayName,
		Size:           written,
		Mimetype:       mimetype,
		Storage:        driver,
		Sha1:           sum,
		LastUploadTime: now,
		Suffix:         suffix,
		FullURL:        joinURL(fullURLBase, url),
	}
	if row, _ := findBySha1(sum, topic, driver); row != nil {
		att.ID = row.ID
	}
	return att, nil
}

// attachmentBean 仅用于满足 dbx.Delete 的 bean 参数（表名由 XStmt 指定）。
type attachmentBean struct{}

func findBySha1(sum, topic, storage string) (*Attachment, error) {
	var rows []map[string]interface{}
	err := dbx.XStmt(db.T("attachment")).
		Where(dbx.Eq("sha1", sum), dbx.Eq("topic", topic), dbx.Eq("storage", storage)).
		Limit(1).List(&rows)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	r := rows[0]
	for k, v := range r {
		if b, ok := v.([]byte); ok {
			r[k] = string(b)
		}
	}
	suffix := filepath.Ext(asStr(r["name"]))
	suffix = strings.TrimPrefix(strings.ToLower(suffix), ".")
	if suffix == "" || !isAlnum(suffix) {
		suffix = "file"
	}
	return &Attachment{
		ID:             asInt(r["id"]),
		Topic:          asStr(r["topic"]),
		AdminID:        asInt(r["admin_id"]),
		UserID:         asInt(r["user_id"]),
		URL:            asStr(r["url"]),
		Width:          asInt(r["width"]),
		Height:         asInt(r["height"]),
		Name:           asStr(r["name"]),
		Size:           asInt(r["size"]),
		Mimetype:       asStr(r["mimetype"]),
		Storage:        asStr(r["storage"]),
		Sha1:           asStr(r["sha1"]),
		LastUploadTime: asInt(r["last_upload_time"]),
		Suffix:         suffix,
		Quote:          asInt(r["quote"]),
	}, nil
}

// fileExists 判断附件 url 对应的物理文件是否存在。
func fileExists(url string) bool {
	rel := strings.TrimPrefix(url, strings.TrimRight(config.C.Upload.URLPrefix, "/"))
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return false
	}
	full := filepath.Join(config.C.Upload.Dir, filepath.FromSlash(rel))
	st, err := os.Stat(full)
	return err == nil && !st.IsDir()
}

func renderSaveName(tmpl string, vars map[string]string) string {
	out := tmpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, k, v)
	}
	return out
}

// cleanRel 规整相对路径：去掉前导 / 与 ..，统一为 / 分隔。
func cleanRel(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimLeft(p, "/")
	p = path.Clean(p)
	if p == "." || strings.HasPrefix(p, "..") {
		return ""
	}
	return p
}

func sanitizeName(name string, max int) string {
	name = wsRe.ReplaceAllString(name, "")
	name = strings.ReplaceAll(name, "\x00", "")
	// 简单去标签，对齐 PHP strip_tags。
	name = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(name, "")
	return truncate(name, max)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func suffixAllowed(suffix, allowed string) bool {
	for _, s := range strings.Split(strings.ToLower(allowed), ",") {
		if strings.TrimSpace(s) == suffix {
			return true
		}
	}
	return false
}

func isAlnum(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

func isRealImage(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	_, _, err = image.DecodeConfig(f)
	return err == nil
}

// detectMimetype 按文件头嗅探 MIME（对齐 PHP 的 finfo），
// 嗅探失败或无法识别时返回空串，由调用方回退到请求头/后缀映射。
func detectMimetype(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(f, buf)
	if n == 0 {
		return ""
	}
	t := http.DetectContentType(buf[:n])
	if strings.HasPrefix(t, "text/plain") || t == "application/octet-stream" {
		return ""
	}
	return t
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func joinURL(base, url string) string {
	if base == "" {
		return url
	}
	return strings.TrimRight(base, "/") + url
}

func randomAlnum(n int) string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n)
	}
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = chars[int(b)%len(chars)]
	}
	return string(out)
}

func trimFloat(f float64) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(f, 'f', 2, 64), "0"), ".")
}

func asStr(v interface{}) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

func asInt(v interface{}) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(strings.TrimSpace(string(x)), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}
