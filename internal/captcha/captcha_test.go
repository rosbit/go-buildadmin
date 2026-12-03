package captcha

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// TestRenderTextColorIsNeutral 盯文字源色的色彩模型：color.RGBA 是预乘 alpha 类型，
// 把非预乘的 239/239/234 配半透明 A 塞进去，混色越界后笔画边缘会长出蓝点（线上截图可见）。
// 背景喂一张纯灰图（等价于 PHP 那张照片的中性区域），要求所有像素仍保持 R≈G≈B。
func TestRenderTextColorIsNeutral(t *testing.T) {
	c, err := New(Config{Length: 2, ConfuseLength: 2, Alpha: 36, Mode: []string{"text"}})
	if err != nil {
		t.Fatal(err)
	}
	c.bgBytes = [][]byte{solidGrayPNG(t, 170)}

	img, ok := c.render([]captchaPoint{{Display: "问将器", Size: 30, X: 40, Y: 40, W: 100, H: 40}}).(*image.RGBA)
	if !ok {
		t.Fatal("render 返回的不是 *image.RGBA")
	}

	inked := 0
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			rr, gg, bb := int(r>>8), int(g>>8), int(b>>8)
			if abs(rr-bb) > 8 || abs(rr-gg) > 8 {
				t.Fatalf("像素 (%d,%d) 偏色: R=%d G=%d B=%d（纯灰背景 + 中性文字色，不该出现彩色）", x, y, rr, gg, bb)
			}
			if rr != 170 {
				inked++
			}
		}
	}
	if inked == 0 {
		t.Fatal("没有落墨像素，用例没打到绘制路径")
	}
}

func solidGrayPNG(t *testing.T, v uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	for y := 0; y < imgH; y++ {
		for x := 0; x < imgW; x++ {
			img.Set(x, y, color.RGBA{v, v, v, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
