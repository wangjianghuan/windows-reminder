package main

import (
	"math"
	"time"
)

// 蛋糕形状的提醒卡片 + 被蚂蚁啃食的渲染。
//
// 全部用有符号距离场（SDF）逐像素算覆盖率，再以「预乘 alpha 的 BGRA」
// 输出给 UpdateLayeredWindow，和原来的卡片/蚂蚁贴图保持同一套像素约定。
// 这个文件不碰 Win32，纯逻辑部分可以跨平台单测、也能直接出 PNG 预览。
//
// 被吃掉的机制：
//   - eatProgress = 0..1 由「已过时间 / 停留时长」决定，到点精确为 1；
//   - 整体按比例 sqrt(1-eat) 向蛋糕中心收缩，保证面积与剩余量成正比，
//     且 eat=1 时一点不剩；
//   - 同时沿边缘长出一批错峰激活的「咬痕圆」，把轮廓啃得坑坑洼洼；
//   - 文字只落在奶油牌匾还没被吃掉的地方，字会跟着蛋糕一起被啃没。

const (
	cakeCanvasW = 340.0 // 蛋糕逻辑画布宽（96dpi）
	cakeCanvasH = 188.0 // 蛋糕逻辑画布高（含蜡烛、底盘）

	// 蛋糕各部件的几何（逻辑坐标，原点在画布左上角）
	cakeAnchorX = 170.0 // 缩小时围绕这个点收拢
	cakeAnchorY = 118.0

	plateCy, plateRx, plateRy = 177.0, 148.0, 11.0
	lowerCy, lowerHW, lowerHH = 136.0, 126.0, 36.0
	upperCy, upperHW, upperHH = 78.0, 86.0, 21.0

	plaqueL, plaqueT, plaqueR, plaqueB = 64.0, 106.0, 276.0, 166.0

	cakeBiteCount = 30 // 沿蛋糕边缘分布的咬痕数量
	cakeBiteMax   = 24.0
)

// 蛋糕配色，暖色奶油系，和深褐色蚂蚁形成明显对比
var (
	cakePlateRGB   = color3{0.97, 0.98, 0.99}
	cakePlateEdge  = color3{0.84, 0.88, 0.93}
	cakeSpongeRGB  = color3{0.95, 0.83, 0.63}
	cakeSpongeShad = color3{0.89, 0.73, 0.50}
	cakeJamRGB     = color3{0.91, 0.45, 0.54}
	cakeCreamRGB   = color3{1.00, 0.98, 0.94}
	cakeCreamShad  = color3{0.95, 0.90, 0.82}
	cakeBerryRGB   = color3{0.90, 0.28, 0.36}
	cakeLeafRGB    = color3{0.30, 0.66, 0.37}
	cakePlaqueRGB  = color3{1.00, 0.99, 0.96}
	cakePlaqueEdge = color3{0.89, 0.78, 0.64}
	cakeCandleRGB  = color3{0.96, 0.40, 0.44}
	cakeFlameRGB   = color3{1.00, 0.82, 0.28}
	cakeFlameCore  = color3{1.00, 0.97, 0.72}
)

type cakeLayout struct {
	scale             float64
	w, h              int
	cardX, cardY      float64 // 蛋糕画布左上角在位图中的位置
	centerX, centerY  float64 // 蛋糕中心在位图中的位置（缩小时围绕此点）
	radius            float64 // 蚂蚁聚集用的近似半径（位图像素，兼容旧调用）
	rimX, rimY        float64 // 蛋糕外沿的椭圆半宽/半高（位图像素），蚂蚁贴着它啃
	titleR, bodyR, hintR smallRect
	hasTitle, hasHint bool
}

// newCakeLayout 构造蛋糕位图布局，顺带算出 GDI 文字的矩形。
func newCakeLayout(scale float64, hasTitle, hasHint bool) cakeLayout {
	m := margin * scale
	l := cakeLayout{
		scale:    scale,
		w:        int(math.Round(cakeCanvasW*scale + 2*m)),
		h:        int(math.Round(cakeCanvasH*scale + 2*m)),
		cardX:    m,
		cardY:    m,
		centerX:  m + cakeAnchorX*scale,
		centerY:  m + cakeAnchorY*scale,
		radius:   132 * scale,
		rimX:     134 * scale,
		rimY:     62 * scale,
		hasTitle: hasTitle,
		hasHint:  hasHint,
	}
	px := func(v float64) int32 { return int32(math.Round(m + v*scale)) }
	bodyTop := 130.0
	if !hasTitle {
		bodyTop = 116.0
	}
	bodyBot := 162.0
	if hasHint {
		bodyBot = 149.0
	}
	l.titleR = smallRect{left: px(76), top: px(110), right: px(264), bottom: px(131)}
	l.bodyR = smallRect{left: px(76), top: px(bodyTop), right: px(264), bottom: px(bodyBot)}
	l.hintR = smallRect{left: px(76), top: px(150), right: px(264), bottom: px(164)}
	return l
}

// cakeEatProgress 把「已过时间 / 总时长」换算成吃掉的比例。
// 前 8% 时间蚂蚁还在从四边赶来，蛋糕保持完整；之后近乎匀速地一口口啃到 1，
// 最后几秒只剩一小块慢慢被啃没，避免「啪一下突然消失」。
func cakeEatProgress(elapsed, total time.Duration) float64 {
	if total <= 0 {
		return 0
	}
	p := float64(elapsed) / float64(total)
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		return 1
	}
	const approach = 0.08
	e := (p - approach) / (1 - approach)
	if e <= 0 {
		return 0
	}
	return math.Pow(e, 1.05)
}

// cakeScaleFor 由吃掉比例算出蛋糕的线性缩放系数（面积正比于剩余量）。
func cakeScaleFor(eat float64) float64 {
	if eat <= 0 {
		return 1
	}
	if eat >= 1 {
		return 0
	}
	return math.Sqrt(1 - eat)
}

// cakeBite 是一口咬痕：在蛋糕边缘附近，按 eat 进度错峰长大。
type cakeBite struct {
	x, y      float64 // 位图像素坐标
	threshold float64 // 0..0.85，eat 超过它才开始咬
	maxR      float64 // 位图像素
}

// buildCakeBites 用确定性伪随机在蛋糕轮廓四周安排咬痕，
// 保证每次预览一致，也避免某一边一直不被啃。
func buildCakeBites(l cakeLayout) []cakeBite {
	s := l.scale
	m := l.cardX
	bites := make([]cakeBite, cakeBiteCount)
	for i := 0; i < cakeBiteCount; i++ {
		f := float64(i) / float64(cakeBiteCount)
		// 沿下层/上层轮廓绕一圈，角度上略微打散
		ang := f*2*math.Pi + math.Sin(float64(i)*7.3)*0.16
		rx, ry := 126.0, 44.0
		if i%3 == 0 {
			rx, ry = 86.0, 26.0
		}
		cx := cakeAnchorX + math.Cos(ang)*rx
		cy := cakeAnchorY + math.Sin(ang)*ry
		if i%3 == 0 {
			cy = upperCy + math.Sin(ang)*ry
		} else {
			cy = lowerCy + math.Sin(ang)*ry
		}
		rng := math.Sin(float64(i)*12.9898 + 78.233) * 43758.5453
		rng -= math.Floor(rng)
		bites[i] = cakeBite{
			x:         m + cx*s + (rng-0.5)*14*s,
			y:         m + cy*s + (math.Cos(float64(i)*4.1))*8*s,
			threshold: f * 0.78,
			maxR:      (cakeBiteMax * (0.65 + rng*0.7)) * s,
		}
	}
	return bites
}

// renderCake 按吃掉比例渲染整块蛋糕。
// 返回预乘 alpha 的 BGRA、独立 alpha、以及牌匾剩余覆盖率（用来裁掉已被吃掉的文字）。
func (l cakeLayout) renderCake(eat float64, bites []cakeBite) (pix, alpha, plaque []byte) {
	pix = make([]byte, l.w*l.h*4)
	alpha = make([]byte, l.w*l.h)
	plaque = make([]byte, l.w*l.h)
	if eat >= 1 {
		return pix, alpha, plaque
	}

	k := cakeScaleFor(eat)
	s := l.scale
	cx, cy := l.centerX, l.centerY
	offY := shadowOffsetY * s
	blur := shadowBlur * s

	// 只保留此刻已经激活的咬痕；咬痕中心跟着蛋糕一起向中心收拢，
	// 这样每一口都啃在当前的外沿上，而不是蛋糕缩小后咬痕全落空。
	type activeBite struct{ x, y, r float64 }
	active := make([]activeBite, 0, len(bites))
	for _, b := range bites {
		if eat <= b.threshold {
			continue
		}
		grow := (eat - b.threshold) / (1 - b.threshold)
		r := b.maxR * math.Sqrt(grow) * (0.35 + 0.65*k)
		if r > 0.5 {
			active = append(active, activeBite{
				x: cx + (b.x-cx)*k,
				y: cy + (b.y-cy)*k,
				r: r,
			})
		}
	}

	biteDist := func(pxc, pyc float64) float64 {
		d := 1e9
		for _, b := range active {
			v := math.Hypot(pxc-b.x, pyc-b.y) - b.r
			if v < d {
				d = v
			}
		}
		return d
	}

	// 把屏幕坐标反变换到「完整蛋糕」的坐标：缩小时整体向中心收拢
	unscale := func(pxc, pyc float64) (float64, float64) {
		return cx + (pxc-cx)/k, cy + (pyc-cy)/k
	}

	for y := 0; y < l.h; y++ {
		pyc := float64(y) + 0.5
		for x := 0; x < l.w; x++ {
			pxc := float64(x) + 0.5
			idx := y*l.w + x

			u, v := unscale(pxc, pyc)
			// 逻辑画布坐标（用于各部件定位）
			ux := (u - l.cardX) / s
			vy := (v - l.cardY) / s

			d := cakeSDF(ux, vy) * s * k
			bd := biteDist(pxc, pyc)
			dVis := math.Max(d, -bd)
			cov := coverage(dVis)

			// 阴影跟着被啃过的轮廓一起缩小；被咬掉的地方不能留灰影
			us, vs := unscale(pxc, pyc-offY)
			dShadow := cakeSDF((us-l.cardX)/s, (vs-l.cardY)/s) * s * k
			dShadow = math.Max(dShadow, -bd)
			sh := shadowAlpha * (1 - smoothstep(0, blur, dShadow)) * coverage(-bd)
			if cov <= 0 && sh <= 0.002 {
				continue
			}

			if cov <= 0 {
				pix[idx*4+3] = toByte(sh)
				alpha[idx] = toByte(sh)
				continue
			}

			// 按画家顺序层层叠出奶油蛋糕（全部在「完整蛋糕」坐标里算）
			var cr, cg, cb, ca float64
			paint := func(c color3, cv float64) {
				if cv <= 0 {
					return
				}
				ca = cv + ca*(1-cv)
				cr = c.r*cv + cr*(1-cv)
				cg = c.g*cv + cg*(1-cv)
				cb = c.b*cv + cb*(1-cv)
			}

			// 底盘
			paint(cakePlateEdge, ellipseCov(ux, vy, cakeAnchorX, plateCy+1.6, plateRx+1.5, plateRy+1.5, s))
			paint(cakePlateRGB, ellipseCov(ux, vy, cakeAnchorX, plateCy, plateRx, plateRy, s))

			// 下层蛋糕胚 + 顶部奶油 + 草莓酱夹层 + 底部阴影
			lowerD := sdRoundRect(ux-cakeAnchorX, vy-lowerCy, lowerHW, lowerHH, 12)
			lowerCov := coverage(lowerD)
			if lowerCov > 0 {
				paint(cakeSpongeShad, lowerCov*smoothstep(lowerCy+8, lowerCy+lowerHH, vy))
				paint(cakeSpongeRGB, lowerCov)
				paint(cakeJamRGB, lowerCov*coverage(math.Abs(vy-(lowerCy+9))-3.2))
				paint(cakeCreamRGB, lowerCov*coverage(vy-(lowerCy-lowerHH+7)))
			}

			// 上层蛋糕胚
			upperD := sdRoundRect(ux-cakeAnchorX, vy-upperCy, upperHW, upperHH, 9)
			upperCov := coverage(upperD)
			if upperCov > 0 {
				paint(cakeSpongeRGB, upperCov)
				paint(cakeJamRGB, upperCov*coverage(math.Abs(vy-(upperCy+6))-2.6))
				paint(cakeCreamRGB, upperCov*coverage(vy-(upperCy-upperHH+6)))
			}

			// 顶部一圈奶油挤花
			for i := 0; i < 6; i++ {
				swirlX := 96 + float64(i)*29.6
				swirlY := 57.0 + math.Abs(float64(i)-2.5)*1.4
				paint(cakeCreamShad, ellipseCov(ux, vy, swirlX, swirlY+2, 13.5, 10.5, s))
				paint(cakeCreamRGB, ellipseCov(ux, vy, swirlX, swirlY, 13.0, 10.0, s))
			}
			// 两颗草莓 + 绿叶
			for _, bx := range []float64{128.0, 212.0} {
				paint(cakeBerryRGB, ellipseCov(ux, vy, bx, 46, 8.5, 10, s))
				paint(cakeLeafRGB, ellipseCov(ux, vy, bx-3, 37.5, 5.5, 2.8, s))
				paint(cakeLeafRGB, ellipseCov(ux, vy, bx+3, 37.5, 5.5, 2.8, s))
			}

			// 蜡烛（红白条纹）与火苗
			candleCov := coverage(sdRoundRect(ux-cakeAnchorX, vy-33, 5.0, 18.0, 2.0))
			if candleCov > 0 {
				stripe := math.Mod(vy-14, 10) < 5
				if stripe {
					paint(cakeCandleRGB, candleCov)
				} else {
					paint(cakeCreamRGB, candleCov)
				}
			}
			flame := coverage(sdEllipse(ux-cakeAnchorX, vy-10.5, 4.2, 7.5)) * (1 - eat*0.3)
			paint(cakeFlameRGB, flame)
			paint(cakeFlameCore, coverage(sdEllipse(ux-cakeAnchorX, vy-9, 1.9, 3.6)))

			// 正面的奶油牌匾：文字就写在这块上
			plaqueD := sdRoundRect(ux-(plaqueL+plaqueR)/2, vy-(plaqueT+plaqueB)/2,
				(plaqueR-plaqueL)/2, (plaqueB-plaqueT)/2, 8)
			plaqueCov := coverage(plaqueD)
			if plaqueCov > 0 {
				paint(cakePlaqueEdge, plaqueCov*smoothstep(-1.5, -0.1, plaqueD))
				paint(cakePlaqueRGB, plaqueCov)
			}

			// 应用咬痕与整体抗锯齿
			ca *= cov
			cr *= cov
			cg *= cov
			cb *= cov
			outA := ca + sh*(1-ca)
			pix[idx*4+0] = toByte(cb)
			pix[idx*4+1] = toByte(cg)
			pix[idx*4+2] = toByte(cr)
			pix[idx*4+3] = toByte(outA)
			alpha[idx] = toByte(outA)
			plaque[idx] = toByte(plaqueCov * cov)
		}
	}
	return pix, alpha, plaque
}

// cakeSDF 是完整蛋糕（不含牌匾）的轮廓距离场，用于阴影和咬痕裁切。
func cakeSDF(ux, vy float64) float64 {
	d := sdEllipse(ux-cakeAnchorX, vy-plateCy, plateRx, plateRy)
	d = math.Min(d, sdRoundRect(ux-cakeAnchorX, vy-lowerCy, lowerHW, lowerHH, 12))
	d = math.Min(d, sdRoundRect(ux-cakeAnchorX, vy-upperCy, upperHW, upperHH, 9))
	for i := 0; i < 6; i++ {
		swirlX := 96 + float64(i)*29.6
		swirlY := 57.0 + math.Abs(float64(i)-2.5)*1.4
		d = math.Min(d, sdEllipse(ux-swirlX, vy-swirlY, 13.0, 10.0))
	}
	d = math.Min(d, sdRoundRect(ux-cakeAnchorX, vy-33, 5.0, 18.0, 2.0))
	d = math.Min(d, sdEllipse(ux-cakeAnchorX, vy-10.5, 4.2, 7.5))
	return d
}

// sdEllipse 用 IQ 的梯度归一化近似求椭圆有符号距离。
// 不能简单乘短半轴——底盘那种扁平椭圆（148×11）会把水平距离压缩 13 倍，
// 导致阴影沿横方向拖出一条大灰带，直到贴图边缘被硬生生切断。
func sdEllipse(px, py, rx, ry float64) float64 {
	if rx <= 0 || ry <= 0 {
		return 1e9
	}
	k0 := math.Hypot(px/rx, py/ry)
	if k0 < 1e-6 {
		return -math.Min(rx, ry)
	}
	k1 := math.Hypot(px/(rx*rx), py/(ry*ry))
	if k1 < 1e-9 {
		return 0
	}
	return k0 * (k0 - 1) / k1
}
