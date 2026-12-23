package main

import "math"

// 写实小蚂蚁的贴图预渲染。
//
// 思路：蚂蚁形体（头/胸/腹三节、六条腿两根触角）全部用 SDF 逐像素算覆盖率，
// 预先渲染成 16 个朝向 × 2 个步态的贴图。动画时只需要选一张贴图 blit 上去，
// 不用每帧对 160 只蚂蚁做旋转和三角函数——这是全屏 25fps 还能保持低 CPU 的关键。
//
// 贴图是预乘 alpha 的 BGRA，和弹窗卡片用同一套像素约定，直接喂给 UpdateLayeredWindow。

const (
	antCanvasLogical = 44.0 // 正方形贴图边长（逻辑像素），留足腿和触角的伸展空间
	antDirs          = 16   // 朝向数量，22.5 度一档，肉眼看不到跳变
	antGaitFrames    = 2    // 两组腿的位置交替，形成爬行动作
)

// 蚂蚁配色。比纯黑暖一些，放大到 200% 能看出身体分节和高光。
var (
	antGasterRGB = color3{0.13, 0.08, 0.05}
	antThoraxRGB = color3{0.20, 0.12, 0.08}
	antHeadRGB   = color3{0.26, 0.17, 0.11}
	antLegRGB    = color3{0.31, 0.21, 0.14}
	antHiRGB     = color3{0.55, 0.39, 0.26}
	antEyeRGB    = color3{0.02, 0.01, 0.01}
	antGlintRGB  = color3{0.80, 0.76, 0.68}
)

type antSprite struct {
	px   []byte // 预乘 alpha 的 BGRA
	w, h int
}

// buildAntSprites 预渲染所有 (步态 × 朝向) 组合。scale 由屏幕 DPI 决定。
func buildAntSprites(scale float64) []antSprite {
	w := int(math.Round(antCanvasLogical * scale))
	if w%2 != 0 {
		w++
	}
	out := make([]antSprite, antGaitFrames*antDirs)
	for gait := 0; gait < antGaitFrames; gait++ {
		for dir := 0; dir < antDirs; dir++ {
			angle := float64(dir) * 2 * math.Pi / float64(antDirs)
			out[gait*antDirs+dir] = renderAntSprite(w, scale, angle, gait)
		}
	}
	return out
}

// renderAntSprite 渲染一只朝 angle 方向、处于 gait 步态的蚂蚁。
func renderAntSprite(size int, scale, angle float64, gait int) antSprite {
	px := make([]byte, size*size*4)
	c := float64(size-1) / 2
	cos, sin := math.Cos(angle), math.Sin(angle)
	s := func(v float64) float64 { return v * scale }

	// shift 让两组腿一前一后交替，看起来像在迈步
	shift := -0.9
	if gait == 1 {
		shift = 0.9
	}

	for y := 0; y < size; y++ {
		dy := float64(y) - c
		for x := 0; x < size; x++ {
			dx := float64(x) - c

			// 画布坐标 → 蚂蚁局部坐标：局部 +x 是头朝向
			u := (dx*cos + dy*sin) / scale
			v := (-dx*sin + dy*cos) / scale

			idx := y*size + x

			// 1. 六条腿：每条两节，先画腿再画身体，让身体盖住腿根
			for side := -1; side <= 1; side += 2 {
				fs := float64(side)
				// 前足
				legCov(px, idx, u, v, s(2.5), s(fs*1.3), s(6.0), s(fs*5.2), s(0.55), scale)
				legCov(px, idx, u, v, s(6.0), s(fs*5.2), s(9.0+shift), s(fs*8.2), s(0.5), scale)
				// 中足
				legCov(px, idx, u, v, s(0.5), s(fs*1.5), s(1.0), s(fs*6.2), s(0.55), scale)
				legCov(px, idx, u, v, s(1.0), s(fs*6.2), s(2.0-shift), s(fs*9.8), s(0.5), scale)
				// 后足
				legCov(px, idx, u, v, s(-2.0), s(fs*1.4), s(-5.2), s(fs*5.2), s(0.55), scale)
				legCov(px, idx, u, v, s(-5.2), s(fs*5.2), s(-8.2-shift), s(fs*8.6), s(0.5), scale)

				// 触角：从头部向前外侧伸出，末节往内弯
				legCov(px, idx, u, v, s(9.2), s(fs*1.1), s(12.5), s(fs*3.4), s(0.42), scale)
				legCov(px, idx, u, v, s(12.5), s(fs*3.4), s(15.2), s(fs*2.3), s(0.38), scale)
			}

			// 2. 身体三节 + 腹柄
			if c := ellipseCov(u, v, s(-7.2), 0, s(5.0), s(3.6), scale); c > 0 {
				antBlend(px, idx, antGasterRGB, c)
			}
			if c := ellipseCov(u, v, s(-2.0), 0, s(1.4), s(1.1), scale); c > 0 {
				antBlend(px, idx, antThoraxRGB, c)
			}
			if c := ellipseCov(u, v, s(1.0), 0, s(3.4), s(2.4), scale); c > 0 {
				antBlend(px, idx, antThoraxRGB, c)
			}
			if c := ellipseCov(u, v, s(7.0), 0, s(3.3), s(2.9), scale); c > 0 {
				antBlend(px, idx, antHeadRGB, c)
			}

			// 3. 腹部高光，让三节身体有立体感
			if c := ellipseCov(u, v, s(-8.6), s(-1.3), s(2.4), s(1.1), scale); c > 0 {
				antBlend(px, idx, antHiRGB, c*0.4)
			}
			if c := ellipseCov(u, v, s(6.0), s(-1.1), s(1.5), s(0.8), scale); c > 0 {
				antBlend(px, idx, antHiRGB, c*0.25)
			}

			// 4. 复眼 + 一点高光，缩小后仍看得出"头"在哪
			for side := -1; side <= 1; side += 2 {
				fs := float64(side)
				if c := ellipseCov(u, v, s(8.6), s(fs*1.7), s(0.8), s(0.8), scale); c > 0 {
					antBlend(px, idx, antEyeRGB, c)
				}
				if c := ellipseCov(u, v, s(8.85), s(fs*1.55), s(0.25), s(0.25), scale); c > 0 {
					antBlend(px, idx, antGlintRGB, c*0.7)
				}
			}
		}
	}
	return antSprite{px: px, w: size, h: size}
}

// legCov 画一条有宽度的线段（胶囊 SDF），多重调用就是一条折线腿。
func legCov(px []byte, idx int, u, v, x1, y1, x2, y2, halfW, scale float64) {
	if c := segmentCov(u, v, x1, y1, x2, y2, halfW, scale); c > 0 {
		antBlend(px, idx, antLegRGB, c)
	}
}

// antBlend 把不透明前景色按覆盖率叠到预乘 alpha 的像素上。
// 先画的腿会被后画的身体自然盖住——alpha 合成顺序和画画一样。
func antBlend(px []byte, idx int, c color3, a float64) {
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	p := idx * 4
	oldA := float64(px[p+3]) / 255
	newA := a + oldA*(1-a)
	if newA <= 0 {
		return
	}
	inv := 1 - a
	px[p+0] = toByte(float64(px[p+0])/255*inv + c.b*a)
	px[p+1] = toByte(float64(px[p+1])/255*inv + c.g*a)
	px[p+2] = toByte(float64(px[p+2])/255*inv + c.r*a)
	px[p+3] = toByte(newA)
}

// ellipseCov 是椭圆内部的覆盖率。把归一化距离换算成"大约几个像素"，
// 再交给 coverage() 做 1px 抗锯齿。
func ellipseCov(u, v, cx, cy, rx, ry, scale float64) float64 {
	if rx <= 0 || ry <= 0 {
		return 0
	}
	d := math.Hypot((u-cx)/rx, (v-cy)/ry)
	r := math.Min(rx, ry)
	return coverage((d - 1) * r)
}

// segmentCov 是线段（胶囊）的覆盖率。
func segmentCov(u, v, x1, y1, x2, y2, halfW, scale float64) float64 {
	dx, dy := x2-x1, y2-y1
	len2 := dx*dx + dy*dy
	t := 0.0
	if len2 > 0 {
		t = clamp01(((u-x1)*dx + (v-y1)*dy) / len2)
	}
	px, py := x1+t*dx, y1+t*dy
	d := math.Hypot(u-px, v-py)
	// 细线在 scale<1 时也要有至少半像素宽，否则会断成虚线
	w := math.Max(halfW, 0.4*scale)
	return coverage(d - w)
}

// blitSprite 把一张蚂蚁贴图合成到全屏位图。dst 是预乘 alpha 的 BGRA。
func blitSprite(dst []byte, dw, dh int, s antSprite, x, y int) {
	if x >= dw || y >= dh || x+s.w <= 0 || y+s.h <= 0 {
		return
	}
	for sy := 0; sy < s.h; sy++ {
		dy := y + sy
		if dy < 0 || dy >= dh {
			continue
		}
		rowDst := dy * dw * 4
		rowSrc := sy * s.w * 4
		for sx := 0; sx < s.w; sx++ {
			dx := x + sx
			if dx < 0 || dx >= dw {
				continue
			}
			si := rowSrc + sx*4
			sa := int(s.px[si+3])
			if sa == 0 {
				continue
			}
			di := rowDst + dx*4
			if sa == 255 {
				dst[di], dst[di+1], dst[di+2], dst[di+3] = s.px[si], s.px[si+1], s.px[si+2], 255
				continue
			}
			inv := 255 - sa
			da := int(dst[di+3])
			// 预乘 alpha 的 source-over：out = src + dst*(1-srcAlpha)
			dst[di] = byte((int(s.px[si])*255 + int(dst[di])*inv + 127) / 255)
			dst[di+1] = byte((int(s.px[si+1])*255 + int(dst[di+1])*inv + 127) / 255)
			dst[di+2] = byte((int(s.px[si+2])*255 + int(dst[di+2])*inv + 127) / 255)
			dst[di+3] = byte(sa + (da*inv+127)/255)
		}
	}
}

// drawAnts 把当前所有蚂蚁画进一块全屏位图（先清空）。
// 返回的是预乘 alpha 的 BGRA，既给窗口动画用，也给预览 PNG 用。
func drawAnts(dst []byte, w, h int, sprites []antSprite, ants []ant) {
	for i := range dst {
		dst[i] = 0
	}
	c := float64(sprites[0].w-1) / 2
	for i := range ants {
		a := &ants[i]
		if !a.born {
			continue // 还没到出场时间，不要提前画在屏幕外
		}
		bin := antAngleBin(a.angle, antDirs)
		gait := antGaitFrame(a.gait)
		sp := sprites[gait*antDirs+bin]
		blitSprite(dst, w, h, sp, int(math.Round(a.x-c)), int(math.Round(a.y-c)))
	}
}
