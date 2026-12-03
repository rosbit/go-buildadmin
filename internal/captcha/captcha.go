// Package captcha 复刻 PHP ba\ClickCaptcha 的「点选文字/图标验证码」。
//
// 设计要点（与 PHP 对齐）：
//   - 生成 N 个随机点位（文字 + 图标混合），其中前 length 个为「答案」，其余为混淆点；
//     全部点位都画到图上，但只把答案点位的包围盒写入 ba_captcha，校验时按包围盒命中即可。
//   - 前端按 state.captcha.text 提示「依次点击哪些字/图标」，用户按顺序点击后回传
//     captchaInfo="x1,y1-x2,y2;显示宽;显示高"，Go 侧把坐标按图比例归一化后，
//     逐个比对点击点是否落在对应答案点的包围盒内。
//   - 由于生成与校验都在本包内，二者只需「自洽」：存什么包围盒、画在哪、用什么坐标比对，
//     全部本包一致即可，不依赖与 PHP 逐像素对齐。
package captcha

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"
	"time"

	"github.com/rosbit/dbx"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// 出图尺寸：必须与前端 <img> 的 CSS 宽高一致（前端默认 350×200），
// 这样 offsetX/offsetY 与图像像素 1:1，校验时无需缩放。
const (
	imgW = 350
	imgH = 200
	// 点位排布时的最小间距，避免重叠。
	placeMargin = 6
	// 校验时点击点相对包围盒的容差（像素），让点击更宽松。
	hitTolerance = 6
	// 文字字号范围（与 PHP rand(15,30) 一致）。
	fontMin = 15
	fontMax = 30
)

// Config 是点选验证码的可配参数（对应 PHP config/buildadmin.php 的 click_captcha）。
type Config struct {
	Enable        bool     `yaml:"enable"`         // 是否开启后台登录点选验证码
	Length        int      `yaml:"length"`         // 答案点数（需依次点击的字/图标数）
	ConfuseLength int      `yaml:"confuse_length"` // 混淆点数
	Mode          []string `yaml:"mode"`           // text=文字, icon=图标（可同时）
	Alpha         int      `yaml:"alpha"`          // 文字/图标的不透明度（0-100）
	Expire        int      `yaml:"expire"`         // 验证码过期时间（秒）
	// TableName 是验证码数据表全名；由 config.applyDefaults 用 database.prefix 拼出，
	// 本包不 import internal/db（db→config→captcha 会成环）。
	TableName string `yaml:"table_name"`
}

// Default 给未显式配置的项补默认值（与 PHP 一致）。
func (c *Config) Default() {
	if c.Length == 0 {
		c.Length = 2
	}
	if c.ConfuseLength == 0 {
		c.ConfuseLength = 2
	}
	if c.Alpha == 0 {
		c.Alpha = 36
	}
	if c.Expire == 0 {
		c.Expire = 600
	}
	if len(c.Mode) == 0 {
		c.Mode = []string{"text", "icon"}
	}
}

// captchaPoint 单个点位的运行时数据。
type captchaPoint struct {
	IsIcon  bool   `json:"icon"`
	Name    string `json:"name,omitempty"` // 图标名（icon 模式）
	Display string `json:"text"`           // 前端提示用的字/图标标签（图标为 <标签>）
	Size    int    `json:"-"`              // 文字字号（仅文字用，不参与持久化）
	X       int    `json:"x"`              // 包围盒左上角 x
	Y       int    `json:"y"`              // 包围盒左上角 y
	W       int    `json:"width"`          // 包围盒宽
	H       int    `json:"height"`         // 包围盒高
}

// captchaData 写入 ba_captcha.captcha 字段的 JSON 结构。
type captchaData struct {
	Width  int            `json:"width"`
	Height int            `json:"height"`
	Text   []captchaPoint `json:"text"`
}

// 图标字典（名称 → 中文标签），与 PHP ba\ClickCaptcha::$iconDict 完全一致。
var iconDict = map[string]string{
	"aeroplane": "飞机", "apple": "苹果", "banana": "香蕉", "bell": "铃铛",
	"bicycle": "自行车", "bird": "小鸟", "bomb": "炸弹", "butterfly": "蝴蝶",
	"candy": "糖果", "crab": "螃蟹", "cup": "杯子", "dolphin": "海豚",
	"fire": "火", "guitar": "吉他", "hexagon": "六角形", "pear": "梨",
	"rocket": "火箭", "sailboat": "帆船", "snowflake": "雪花", "wolf head": "狼头",
}

// zhSet 中文字符集（与 PHP 一致，从 ClickCaptcha.php 原样拷贝）。
const zhSet = "们以我到他会作时要动国产的是工就年阶义发成部民可出能方进在和有大这主中为来分生对于学级地用同行面说种过命度革而多子后自社加小机也经力线本电高量长党得实家定深法表着水理化争现所起政好十战无农使前等反体合斗路图把结第里正新开论之物从当两些还天资事队点育重其思与间内去因件利相由压员气业代全组数果期导平各基或月然如应形想制心样都向变关问比展那它最及外没看治提五解系林者米群头意只明四道马认次文通但条较克又公孔领军流接席位情运器并飞原油放立题质指建区验活众很教决特此常石强极已根共直团统式转别造切九你取西持总料连任志观调么山程百报更见必真保热委手改管处己将修支识象先老光专什六型具示复安带每东增则完风回南劳轮科北打积车计给节做务被整联步类集号列温装即毫知轴研单坚据速防史拉世设达尔场织历花求传断况采精金界品判参层止边清至万确究书术状须离再目海权且青才证低越际八试规斯近注办布门铁需走议县兵固除般引齿胜细影济白格效置推空配叶率述今选养德话查差半敌始片施响收华觉备名红续均药标记难存测身紧液派准斤角降维板许破述技消底床田势端感往神便贺村构照容非亚磨族段算适讲按值美态易彪服早班麦削信排台声该击素张密害侯何树肥继右属市严径螺检左页抗苏显苦英快称坏移巴材省黑武培著河帝仅针怎植京助升王眼她抓苗副杂普谈围食源例致酸旧却充足短划剂宣环落首尺波承粉践府鱼随考刻靠够满夫失包住促枝局菌杆周护岩师举曲春元超负砂封换太模贫减阳扬江析亩木言球朝医校古呢稻宋听唯输滑站另卫字鼓刚写刘微略范供阿块某功友限项余倒卷创律雨让骨远帮初皮播优占圈伟季训控激找叫云互跟粮粒母练塞钢顶策双留误础阻故寸盾晚丝女散焊功株亲院冷彻弹错散商视艺版烈零室轻倍缺厘泵察绝富城冲喷壤简否柱李望盘磁雄似困巩益洲脱投送侧润盖挥距触星松送获兴独官混纪依未突架宽冬章偏纹吃执阀矿寨责熟稳夺硬价努翻奇甲预职评读背协损棉侵灰虽矛厚罗泥辟告箱掌氧恩爱停曾溶营终纲孟钱待尽俄缩沙退陈讨奋械载胞哪旋征槽倒握担仍呀鲜吧卡粗介钻逐弱脚怕盐末丰雾冠丙街莱贝辐肠付吉渗瑞惊顿挤秒悬姆森糖圣凹陶词迟蚕亿矩康遵牧遭幅园腔订香肉弟屋敏恢忘编印蜂急拿扩飞露核缘游振操央伍域甚迅辉异序免纸夜乡久隶念兰映沟乙吗儒汽磷艰晶埃燃欢铁补咱芽永瓦倾阵碳演威附牙芽永瓦斜灌欧献顺猪洋腐请透司括脉宜笑若尾束壮暴企菜穗楚汉愈绿拖牛份染既秋遍锻玉夏疗尖井费州访吹荣铜沿替滚客召旱悟刺脑措贯藏敢令隙炉壳硫煤迎铸粘探临薄旬善福纵择礼愿伏残雷延烟句纯渐耕跑泽慢栽鲁赤繁境潮横掉锥希池败船假亮谓托伙哲怀摆贡呈劲财仪沉炼麻祖息车穿货销齐鼠抽画饲龙库守筑房歌寒喜哥洗蚀废纳腹乎录镜脂庄擦险赞钟摇典柄辩竹谷乱虚桥奥伯赶垂途额壁网截野遗静谋弄挂课镇妄盛耐扎虑键归符庆聚绕摩忙舞遇索顾胶羊湖钉仁音迹碎伸灯避泛答勇频皇柳哈揭甘诺概宪浓岛袭谁洪谢炮浇斑讯懂灵蛋闭孩释巨徒私银伊景坦累匀霉杜乐勒隔弯绩招绍胡呼峰零柴簧午跳居尚秦稍追梁折耗碱殊岗挖氏刃剧堆赫荷胸衡勤膜篇登驻案刊秧缓凸役剪川雪链渔啦脸户洛孢勃盟买杨宗焦赛旗滤硅炭股坐蒸凝竟枪黎救冒暗洞犯筒您宋弧爆谬涂味津臂障褐陆啊健尊豆拔莫抵桑坡缝警挑冰柬嘴啥饭塑寄赵喊垫丹渡耳虎笔稀昆浪萨茶滴浅拥覆伦娘吨浸袖珠雌妈紫戏塔锤震岁貌洁剖牢锋疑霸闪埔猛诉刷忽闹乔唐漏闻沈熔氯荒茎男凡抢像浆旁玻亦忠唱蒙予纷捕锁尤乘乌智淡允叛畜俘摸锈扫毕璃宝芯爷鉴秘净蒋钙肩腾枯抛轨堂拌爸循诱祝励肯酒绳塘燥泡袋朗喂铝软渠颗惯贸综墙趋彼届墨碍启逆卸航衣孙龄岭休借"

// Captcha 持有运行时资源（字体、背景、图标）。资源在 New 时一次性载入。
type Captcha struct {
	cfg     Config
	font    *sfnt.Font
	bgBytes [][]byte // 各背景 PNG 的字节
	iconBox map[string]image.Image
}

// New 构造 Captcha：解析内嵌字体与背景/图标资源。
// 资源全部通过 //go:embed 内嵌，部署时无需外挂文件。
func New(cfg Config) (*Captcha, error) {
	cfg.Default()
	fontBytes, err := assetsFS.ReadFile("assets/SourceHanSansCN-Normal.ttf")
	if err != nil {
		return nil, fmt.Errorf("read font: %w", err)
	}
	f, err := opentype.Parse(fontBytes)
	if err != nil {
		return nil, fmt.Errorf("parse font: %w", err)
	}

	c := &Captcha{cfg: cfg, font: f, iconBox: map[string]image.Image{}}
	for i := 1; i <= 3; i++ {
		b, err := assetsFS.ReadFile(fmt.Sprintf("assets/bgs/%d.png", i))
		if err != nil {
			return nil, fmt.Errorf("read bg %d: %w", i, err)
		}
		c.bgBytes = append(c.bgBytes, b)
	}
	for name := range iconDict {
		b, err := assetsFS.ReadFile("assets/icons/" + name + ".png")
		if err != nil {
			return nil, fmt.Errorf("read icon %s: %w", name, err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("decode icon %s: %w", name, err)
		}
		c.iconBox[name] = img
	}
	return c, nil
}

// Create 生成一张点选验证码，写入 ba_captcha 并返回前端所需数据。
// 返回结构对齐 PHP ba\ClickCaptcha::creat：{id, text, base64, width, height}。
func (c *Captcha) Create(id string) (map[string]interface{}, error) {
	points, err := c.genPoints()
	if err != nil {
		return nil, err
	}
	img := c.render(points)

	// 答案点 = 前 length 个；混淆点只画不存。
	answer := points[:c.cfg.Length]

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	base64Str := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())

	// 持久化：key=md5(id)，captcha=答案点 JSON，code=答案展示串的 md5（仅作冗余，校验用包围盒）。
	answerChars := make([]string, 0, len(answer))
	storedText := make([]captchaPoint, 0, len(answer))
	for _, p := range answer {
		answerChars = append(answerChars, p.Display)
		storedText = append(storedText, captchaPoint{
			IsIcon: p.IsIcon, Name: p.Name, Display: p.Display,
			X: p.X, Y: p.Y, W: p.W, H: p.H,
		})
	}
	now := time.Now().Unix()
	dataJSON, _ := json.Marshal(captchaData{Width: imgW, Height: imgH, Text: storedText})
	code := fmt.Sprintf("%x", md5.Sum([]byte(strings.Join(answerChars, ","))))
	key := fmt.Sprintf("%x", md5.Sum([]byte(id)))
	// PHP 用 REPLACE INTO；dbx.Insert 撞主键会失败，这里先删同 key 旧记录。
	_ = dbx.XStmt(c.table()).Where(dbx.Eq("key", key)).Delete(&captchaBean{})
	if err := dbx.XStmt(c.table()).Insert(map[string]interface{}{
		"key":         key,
		"code":        code,
		"captcha":     string(dataJSON),
		"create_time": now,
		"expire_time": now + int64(c.cfg.Expire),
	}); err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"id":     id,
		"text":   answerChars,
		"base64": base64Str,
		"width":  imgW,
		"height": imgH,
	}, nil
}

// Check 校验用户回传的 captchaInfo 是否命中答案点（按顺序）。
// info 格式："x1,y1-x2,y2;显示宽;显示高"（与前端 clickCaptcha 组件一致）。
// unset=true 时校验成功后删除记录（防重放）。
func (c *Captcha) Check(id, info string, unset bool) (bool, error) {
	key := fmt.Sprintf("%x", md5.Sum([]byte(id)))
	var rows []map[string]interface{}
	if err := dbx.XStmt(c.table()).Where(dbx.Eq("key", key)).Limit(1).List(&rows); err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	row := rows[0]
	if exp, ok := row["expire_time"].(int64); ok && exp != 0 && exp < time.Now().Unix() {
		_ = dbx.XStmt(c.table()).Where(dbx.Eq("key", key)).Delete(&captchaBean{})
		return false, nil
	}
	captchaStr := asStr(row["captcha"])
	var data captchaData
	if err := json.Unmarshal([]byte(captchaStr), &data); err != nil {
		return false, err
	}

	payload, displayW, displayH, ok := parseInfo(info)
	if !ok || len(payload) != len(data.Text) {
		return false, nil
	}
	xPro, yPro := 1.0, 1.0
	if data.Width > 0 && displayW > 0 {
		xPro = float64(displayW) / float64(data.Width)
	}
	if data.Height > 0 && displayH > 0 {
		yPro = float64(displayH) / float64(data.Height)
	}
	for k, pt := range data.Text {
		clickX := float64(payload[k][0]) / xPro
		clickY := float64(payload[k][1]) / yPro
		if clickX < float64(pt.X)-hitTolerance || clickX > float64(pt.X+pt.W)+hitTolerance {
			return false, nil
		}
		if clickY < float64(pt.Y)-hitTolerance || clickY > float64(pt.Y+pt.H)+hitTolerance {
			return false, nil
		}
	}
	if unset {
		_ = dbx.XStmt(c.table()).Where(dbx.Eq("key", key)).Delete(&captchaBean{})
	}
	return true, nil
}

// ───────────────────────────── 内部实现 ─────────────────────────────

// captchaBean 仅供 dbx.Delete 当 bean 用（满足「Delete 必须传结构体」约束）。
type captchaBean struct{}

// genPoints 生成 length+confuse 个点位（文字/图标混合），并排布不重叠的坐标。
func (c *Captcha) genPoints() ([]captchaPoint, error) {
	total := c.cfg.Length + c.cfg.ConfuseLength
	if total <= 0 {
		total = 1
	}
	hasText := contains(c.cfg.Mode, "text")
	hasIcon := contains(c.cfg.Mode, "icon")

	var candidates []captchaPoint
	// 各凑 total 个候选，再洗牌取 total，保证文字/图标混合。
	for i := 0; i < total; i++ {
		if hasText {
			ch := randChar()
			size := fontMin + rand.Intn(fontMax-fontMin+1)
			w, h := c.measureText(ch, size)
			candidates = append(candidates, captchaPoint{IsIcon: false, Display: ch, Size: size, W: w, H: h})
		}
		if hasIcon {
			name := randIcon()
			img := c.iconBox[name]
			b := img.Bounds()
			candidates = append(candidates, captchaPoint{
				IsIcon: true, Name: name, Display: "<" + iconDict[name] + ">",
				W: b.Dx(), H: b.Dy(),
			})
		}
	}
	rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	if len(candidates) > total {
		candidates = candidates[:total]
	}
	// 排布坐标：依次放置，避免与已放置的包围盒重叠。
	for i := range candidates {
		c.place(&candidates[i], candidates[:i])
	}
	return candidates, nil
}

// place 给单个点位随机一个不重叠的位置（存储的是包围盒左上角 y）。
func (c *Captcha) place(p *captchaPoint, placed []captchaPoint) {
	for attempt := 0; attempt < 200; attempt++ {
		if p.W >= imgW {
			p.W = imgW - 1
		}
		if p.H >= imgH {
			p.H = imgH - 1
		}
		p.X = rand.Intn(maxInt(1, imgW-p.W))
		p.Y = rand.Intn(maxInt(1, imgH-p.H))
		if !collides(*p, placed) {
			return
		}
	}
}

// collides 判断 p 是否与已放置的点包围盒重叠（含间距）。
func collides(p captchaPoint, placed []captchaPoint) bool {
	for _, q := range placed {
		if p.X < q.X+q.W+placeMargin && p.X+p.W+placeMargin > q.X &&
			p.Y < q.Y+q.H+placeMargin && p.Y+p.H+placeMargin > q.Y {
			return true
		}
	}
	return false
}

// render 把点位画到一张 imgW×imgH 的画布上，返回可编码的 RGBA 图像。
func (c *Captcha) render(points []captchaPoint) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	// 1) 背景：随机一张，缩放铺满画布。
	if len(c.bgBytes) > 0 {
		bg, err := png.Decode(bytes.NewReader(c.bgBytes[rand.Intn(len(c.bgBytes))]))
		if err == nil {
			draw.ApproxBiLinear.Scale(dst, dst.Bounds(), bg, bg.Bounds(), draw.Over, nil)
		}
	}
	// 2) 文字/图标：半透明叠加以增加识别难度但可点中。
	//    PHP 用 alpha=36 → Go 侧 opacity≈36%，叠加到浅色上。
	alpha := uint8(c.cfg.Alpha * 255 / 100)
	// 必须是 NRGBA：color.RGBA 是「预乘 alpha」类型，把 239/239/234 直接配上半透明 A 会被
	// 当成已乘过的值，混色越界后在笔画边缘长出蓝点，且实际浓度比 PHP 的 36% 不透明深。
	textColor := color.NRGBA{R: 239, G: 239, B: 234, A: alpha}
	for _, p := range points {
		if p.IsIcon {
			src := c.iconBox[p.Name]
			mask := image.NewUniform(color.Alpha{alpha})
			draw.DrawMask(dst, image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H), src, image.Point{}, mask, image.Point{}, draw.Over)
		} else {
			face, err := c.face(p.Size)
			if err != nil {
				continue
			}
			m := face.Metrics()
			ascent := int(m.Ascent >> 6)
			drawer := &font.Drawer{
				Dst:  dst,
				Src:  image.NewUniform(textColor),
				Face: face,
				Dot:  fixed.Point26_6{X: fixed.I(p.X), Y: fixed.I(p.Y + ascent)},
			}
			drawer.DrawString(p.Display)
		}
	}
	return dst
}

// face 按字号取字形。渲染与量尺寸必须共用这一份选项：存进 ba_captcha 的包围盒
// 要和真正画到图上的字形一致，否则点选的命中判定会漂。
func (c *Captcha) face(size int) (font.Face, error) {
	return opentype.NewFace(c.font, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingFull})
}

// measureText 返回指定字号下字符串的包围盒尺寸（用于排布与存储）。
func (c *Captcha) measureText(s string, size int) (w, h int) {
	face, err := c.face(size)
	if err != nil {
		return size, size
	}
	m := face.Metrics()
	ascent := int(m.Ascent >> 6)
	descent := int(m.Descent >> 6)
	w = int(font.MeasureString(face, s) >> 6)
	h = ascent + descent
	if w < 1 {
		w = size
	}
	if h < 1 {
		h = size
	}
	return
}

func parseInfo(info string) ([][2]int, int, int, bool) {
	// "x1,y1-x2,y2;w;h"
	parts := strings.Split(info, ";")
	if len(parts) < 3 {
		return nil, 0, 0, false
	}
	displayW, _ := atoi(parts[1])
	displayH, _ := atoi(parts[2])
	coordSeg := strings.Split(parts[0], "-")
	pts := make([][2]int, 0, len(coordSeg))
	for _, seg := range coordSeg {
		kv := strings.Split(seg, ",")
		if len(kv) != 2 {
			return nil, 0, 0, false
		}
		x, _ := atoi(kv[0])
		y, _ := atoi(kv[1])
		pts = append(pts, [2]int{x, y})
	}
	return pts, displayW, displayH, true
}

func randChar() string {
	if len(zhSet) == 0 {
		return "字"
	}
	runes := []rune(zhSet)
	return string(runes[rand.Intn(len(runes))])
}

func randIcon() string {
	names := make([]string, 0, len(iconDict))
	for n := range iconDict {
		names = append(names, n)
	}
	return names[rand.Intn(len(names))]
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func atoi(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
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

// table 返回验证码表全名（config.applyDefaults 依据 database.prefix 注入）。
func (c *Captcha) table() string {
	if c.cfg.TableName != "" {
		return c.cfg.TableName
	}
	return "ba_captcha"
}

func init() {
	rand.Seed(time.Now().UnixNano())
}
