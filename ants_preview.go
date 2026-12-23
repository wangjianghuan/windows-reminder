package main

import (
	"fmt"
	"image"
	"image/png"
	"math/rand"
	"os"
	"time"
)

// writeAntsPreviewPNG 把运行一段时间后的蚂蚁画面导出成 PNG，用来肉眼检查
// 蚂蚁的形体、大小和密度。不用起窗口、不用等整点，改完贴图跑一次就能看。
// 背景铺一层浅灰，透明贴图在图片查看器里才看得清。
func writeAntsPreviewPNG(path string, scale float64) error {
	const w, h = 960, 540
	const seconds = 20.0 // 模拟到「四边陆续爬入 + 铺满屏幕」之后的画面
	sprites := buildAntSprites(scale)
	rng := rand.New(rand.NewSource(20261218))
	ants := newAnts(w, h, scale, rng, spawnWindowFor(time.Duration(seconds*float64(time.Second))))

	const dt = float64(antFrameMS) / 1000
	frames := int(seconds / dt)
	for frame := 0; frame < frames; frame++ {
		stepAnts(ants, dt, float64(frame)*dt, w, h, rng)
	}

	bgra := make([]byte, w*h*4)
	drawAnts(bgra, w, h, sprites, ants)

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		a := uint32(bgra[i*4+3])
		// 合成到 #ECEFF2 背景上
		const br, bg, bb = 0xEC, 0xEF, 0xF2
		if a == 0 {
			img.Pix[i*4+0], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = br, bg, bb, 255
			continue
		}
		inv := 255 - a
		r := (uint32(bgra[i*4+2])*255 + uint32(br)*inv) / 255
		g := (uint32(bgra[i*4+1])*255 + uint32(bg)*inv) / 255
		b := (uint32(bgra[i*4+0])*255 + uint32(bb)*inv) / 255
		img.Pix[i*4+0], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = uint8(r), uint8(g), uint8(b), 255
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
