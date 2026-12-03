package api

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"

	"github.com/rosbit/x-fiber"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"go-buildadmin/internal/logiccaptcha"
	"go-buildadmin/internal/response"
)

// Captcha 图形验证码（GET /api/common/captcha?id=<账号>）。
// v2.3.9 原版前端已改用邮件码/点选码，此端点保留对齐；
// 字符集与 PHP api Common::captcha 配置一致（123456789，4 位）。
// 渲染用内嵌 basicfont 放大绘制，与 PHP GD 不逐像素相同——生成与校验均在本端，自洽即可。
func Captcha(c *xf.Context) error {
	id := strings.TrimSpace(c.QueryParam("id"))
	if id == "" {
		return response.Fail(c, "captcha id required")
	}
	code, err := logiccaptcha.CreateGraphic(id)
	if err != nil {
		return response.Fail(c, err.Error())
	}

	w, h := 120, 40
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	// 杂点（对齐 PHP useNoise=true）
	for i := 0; i < 60; i++ {
		img.Set(rand.Intn(w), rand.Intn(h), color.RGBA{uint8(rand.Intn(200)), uint8(rand.Intn(200)), uint8(rand.Intn(200)), 255})
	}
	scale := 2
	face := font.Face(basicfont.Face7x13)
	for i, ch := range []byte(code) {
		dx, dy := 12+i*24, h/2+4
		for sx := 0; sx < scale; sx++ {
			for sy := 0; sy < scale; sy++ {
				pd := &font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{60, 60, 90, 255}), Face: face, Dot: fixed.Point26_6{X: fixed.I(dx + sx), Y: fixed.I(dy + sy)}}
				pd.DrawString(string(ch))
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return response.Fail(c, err.Error())
	}
	c.Set("Content-Type", "image/png")
	c.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	return c.Send(buf.Bytes())
}
