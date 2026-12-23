package main

import (
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"os"
	"strconv"
	"time"
)

// writeAntsPreviewPNG 把「蚂蚁从四边汇聚、啃食蛋糕」的某个时刻渲染成 PNG，
// 用来肉眼检查蛋糕造型、啃食进度和蚂蚁聚集程度。不用起窗口、不用等整点。
// 背景铺一层浅灰，透明贴图在图片查看器里才看得清。
func writeAntsPreviewPNG(path string, scale float64) error {
	const w, h = 960, 540
	const totalSec = 60.0
	seconds := 45.0
	if v := os.Getenv("ANTS_PREVIEW_SECONDS"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			seconds = f
		}
	}

	count := defaultAntCount
	if v := os.Getenv("ANTS_PREVIEW_COUNT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			count = n
		}
	}

	sprites := buildAntSprites(scale)
	rng := rand.New(rand.NewSource(20261218))
	ants := newAnts(w, h, scale, rng, spawnWindowFor(time.Duration(totalSec*float64(time.Second))), count)

	cl := newCakeLayout(scale, true, true)
	bites := buildCakeBites(cl)
	cakeX, cakeY := (w-cl.w)/2, (h-cl.h)/2
	tgt := cakeTarget{
		x:  float64(cakeX) + cl.centerX,
		y:  float64(cakeY) + cl.centerY,
		r:  cl.radius,
		rx: cl.rimX,
		ry: cl.rimY,
	}

	const dt = float64(antFrameMS) / 1000
	frames := int(seconds / dt)
	var eat float64
	for frame := 0; frame < frames; frame++ {
		tSec := float64(frame) * dt
		eat = cakeEatProgress(time.Duration(tSec*float64(time.Second)), time.Duration(totalSec*float64(time.Second)))
		k := cakeScaleFor(eat)
		cur := cakeTarget{x: tgt.x, y: tgt.y, r: tgt.r * k, rx: tgt.rx * k, ry: tgt.ry * k}
		stepAnts(ants, dt, tSec, w, h, rng, &cur)
	}

	cakePix, _, _ := cl.renderCake(eat, bites)
	antPix := make([]byte, w*h*4)
	drawAnts(antPix, w, h, sprites, ants)

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	const br, bg, bb = 0xEC, 0xEF, 0xF2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			// 先铺背景，再叠蛋糕，最后叠蚂蚁
			r, g, b := uint32(br), uint32(bg), uint32(bb)
			cx, cy := x-cakeX, y-cakeY
			if cx >= 0 && cx < cl.w && cy >= 0 && cy < cl.h {
				ci := (cy*cl.w + cx) * 4
				r, g, b = overBG(r, g, b, cakePix, ci)
			}
			r, g, b = overBG(r, g, b, antPix, i*4)
			img.Pix[i*4+0], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = uint8(r), uint8(g), uint8(b), 255
		}
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("创建预览文件失败：%w", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return fmt.Errorf("编码预览图失败：%w", err)
	}
	return nil
}

// overBG 把预乘 alpha 的 BGRA 前景叠到不透明背景上。
func overBG(br, bg, bb uint32, src []byte, i int) (uint32, uint32, uint32) {
	a := uint32(src[i+3])
	inv := 255 - a
	r := (uint32(src[i+2])*255 + br*inv) / 255
	g := (uint32(src[i+1])*255 + bg*inv) / 255
	b := (uint32(src[i+0])*255 + bb*inv) / 255
	return r, g, b
}
