package admin

import (
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"strings"

	"github.com/rosbit/dbx"
	"github.com/rosbit/x-fiber"

	"go-buildadmin/internal/adminlog"
	"go-buildadmin/internal/auth"
	"go-buildadmin/internal/config"
	"go-buildadmin/internal/crud"
	"go-buildadmin/internal/db"
	"go-buildadmin/internal/response"
	"go-buildadmin/internal/sysconfig"
	"go-buildadmin/internal/upload"
)

// AjaxUpload 附件上传（POST /admin/Ajax/upload，multipart/form-data）。
//
// 复刻 PHP app\admin\controller\Ajax::upload：
//   - 表单字段 file=文件、driver=存储驱动（仅 local）、topic=细目；
//   - 成功后返回 {file: {...}}，前端从中取 url / full_url。
func AjaxUpload(c *xf.Context) error {
	// PHP 在 upload() 第一行就 setTitle(__('upload'))，连失败上传也记作「上传文件」。
	adminlog.SetTitle(c, adminlog.TitleUpload)
	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return response.Fail(c, "No files were uploaded")
	}

	driver := strings.TrimSpace(c.FormValue("driver"))
	if driver == "" {
		driver = "local"
	}
	topic := strings.TrimSpace(c.FormValue("topic"))
	if topic == "" {
		topic = "default"
	}

	adminID := int64(0)
	if a, ok := auth.CurrentAdminFromCtx(c); ok {
		adminID = a.ID
	}

	file, err := upload.Save(fh, topic, driver, adminID, fullURLBase(c))
	if err != nil {
		return response.Fail(c, err.Error())
	}
	return response.SuccessMsg(c, "File uploaded successfully", map[string]interface{}{"file": file})
}

// fullURLBase 返回拼接 full_url 的域名前缀（协议相对，与 PHP Local 驱动一致）。
// 配置了 upload.base_url（如 CDN 域名）时优先使用。
func fullURLBase(c *xf.Context) string {
	if base := strings.TrimSpace(config.C.Upload.BaseURL); base != "" {
		return strings.TrimRight(base, "/")
	}
	// 用原始 Host 头（含端口），Hostname() 会丢掉端口。
	host := strings.TrimSpace(c.Get("Host"))
	if host == "" {
		host = c.Hostname()
	}
	if host == "" {
		return ""
	}
	return "//" + host
}

// AjaxBuildSuffixSvg 文件后缀图标（GET /admin/ajax/buildSuffixSvg，前端附件列表用）。
//
// 复刻 PHP app\common.php 的 build_suffix_svg + hsv2rgb：
// 后缀大写取前 4 字符 → adler32 → hue（%360）→ HSV(hue,0.3,0.9) 转背景色，
// 输出固定形状的 SVG；background 参数非空时覆盖背景色。
// 注意 query 里 suffix 可能是字面 "undefined"（前端未取到值），与 PHP 一样原样处理。
func AjaxBuildSuffixSvg(c *xf.Context) error {
	suffix := c.QueryParam("suffix")
	if suffix == "" {
		suffix = "file"
	}
	background := c.QueryParam("background")

	suffix = upperFirst4(suffix)
	hue := phpAdlerHue(suffix)
	r, g, b := hsv2rgb(float64(hue)/360.0, 0.3, 0.9)
	if background == "" {
		background = fmt.Sprintf("rgb(%d,%d,%d)", r, g, b)
	}

	svg := fmt.Sprintf(`<svg version="1.1" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" x="0px" y="0px" viewBox="0 0 512 512" style="enable-background:new 0 0 512 512;" xml:space="preserve">
            <path style="fill:#E2E5E7;" d="M128,0c-17.6,0-32,14.4-32,32v448c0,17.6,14.4,32,32,32h320c17.6,0,32-14.4,32-32V128L352,0H128z"/>
            <path style="fill:#B0B7BD;" d="M384,128h96L352,0v96C352,113.6,366.4,128,384,128z"/>
            <polygon style="fill:#CAD1D8;" points="480,224 384,128 480,128 "/>
            <path style="fill:%s;" d="M416,416c0,8.8-7.2,16-16,16H48c-8.8,0-16-7.2-16-16V256c0-8.8,7.2-16,16-16h352c8.8,0,16,7.2,16,16 V416z"/>
            <path style="fill:#CAD1D8;" d="M400,432H96v16h304c8.8,0,16-7.2,16-16v-16C416,424.8,408.8,432,400,432z"/>
            <g><text><tspan x="220" y="380" font-size="124" font-family="Verdana, Helvetica, Arial, sans-serif" fill="white" text-anchor="middle">%s</tspan></text></g>
        </svg>`, background, suffix)

	c.Set("Content-Type", "image/svg+xml")
	return c.SendString(svg)
}

// phpAdlerHue 复刻 PHP `unpack('L', hash('adler32', $suffix, true))[1] % 360`：
// PHP hash('adler32', ..., true) 输出 4 字节（大端的 B<<16|A），而 unpack('L')
// 按机器字节序（生产 x86/ARM 均为小端）解析——所以要先按大端写出再按小端读回，
// 否则与 PHP 计算出的 hue 不同、颜色对不上。
func phpAdlerHue(s string) uint32 {
	sum := adler32.Checksum([]byte(s))
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], sum)
	return binary.LittleEndian.Uint32(raw[:]) % 360
}

// upperFirst4 对应 PHP mb_substr(strtoupper($suffix), 0, 4)：大写后取前 4 个 rune。
func upperFirst4(s string) string {
	s = strings.ToUpper(s)
	r := []rune(s)
	if len(r) > 4 {
		r = r[:4]
	}
	return string(r)
}

// hsv2rgb 对应 PHP app\common.php 的 hsv2rgb（h/s/v 均 0..1，返回 0..255）。
func hsv2rgb(h, s, v float64) (int, int, int) {
	i := int(h * 6)
	f := h*6 - float64(i)
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)

	var r, g, b float64
	switch i % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	default:
		r, g, b = v, p, q
	}
	return int(r * 255), int(g * 255), int(b * 255)
}

// AjaxArea 省份地区（GET /admin/ajax/area?province=&city=）。
// 复刻 PHP get_area()：level1 取 pid=0；给 province 取 level2；再给 city 取 level3。
// 只输出 value/label 两列供前端地区选择器。
func AjaxArea(c *xf.Context) error {
	province := strings.TrimSpace(c.QueryParam("province"))
	city := strings.TrimSpace(c.QueryParam("city"))
	stmt := dbx.XStmt(db.T("area"))
	switch {
	case city != "":
		stmt = stmt.Where(dbx.Eq("pid", city), dbx.Eq("level", 3))
	case province != "":
		stmt = stmt.Where(dbx.Eq("pid", province), dbx.Eq("level", 2))
	default:
		stmt = stmt.Where(dbx.Eq("pid", 0), dbx.Eq("level", 1))
	}
	var rows []map[string]interface{}
	if err := stmt.Asc("id").List(&rows); err != nil {
		return response.Fail(c, err.Error())
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		crud.NormalizeRow(r)
		out = append(out, map[string]interface{}{
			"value": r["id"],
			"label": asStr(r["name"]),
		})
	}
	return response.Success(c, out)
}

// AjaxClearCache 清缓存（POST /admin/ajax/clearCache）。
// Go 侧没有文件缓存，对应物是进程内缓存：站点配置、权限规则、表列自省。
func AjaxClearCache(c *xf.Context) error {
	sysconfig.Invalidate()
	auth.InvalidateRules()
	db.InvalidateAllColumns()
	return response.SuccessMsg(c, "Cache has been cleared", nil)
}
