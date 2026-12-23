package main

import (
	"math"
	"math/rand"
	"time"
)

// 蚂蚁爬屏的运动模型。这里只做纯数学计算，不碰 Win32，
// 所以能在任何平台上跑单测；渲染部分放在 ants_render.go。
//
// 蚂蚁不是一次性全部出现，而是按各自的 delay 错峰从屏幕四边之外爬进来：
// 开场只有零星几只，随后越来越多，逐渐铺满整个屏幕。进入屏幕后才会受到
// 边界约束（越界掉头回中央），还没进来的蚂蚁允许停留在屏幕外的出生带里。
//
// 每只蚂蚁朝向会随一条低频正弦缓慢摆动，再叠一点固定偏置，看起来像在"闻路"。

const (
	antSpawnPadMin = 18.0 // 从屏幕外这么远的地方陆续爬进来
	antSpawnPadMax = 46.0
	antEdgeBand    = 6.0 // 进入屏幕后允许超出边界的余量（超出就掉头）

	antSpeedMin = 42.0 // 逻辑像素/秒，实际还要乘 DPI 和屏幕宽度系数
	antSpeedMax = 88.0

	antFrameMS = 40 // 动画帧间隔，25fps：够顺滑，又不至于把 CPU 吃满

	antSpawnWindowMax = 14.0 // 分批进场窗口最多 14 秒，避免长提醒后半段还在冒新蚂蚁
	antFirstWave      = 4    // 开场立刻从四边出发的先遣蚂蚁
	antFeederEvery    = 4    // 约每 4 只里有 1 只「进食蚁」专往蛋糕外沿聚，其余在四周游走
	antFeederCap      = 60   // 进食蚁上限：数量调到很大时也不至于把蛋糕边挤成一团

	antFadeInMS  = 350 // 刚出现时淡入
	antFadeOutMS = 200 // 蛋糕吃光前的极短淡出，蚂蚁陪到最后一刻
	antMaxAlpha  = 255
)

// ant 是一只蚂蚁的运动状态。全部是 float64，避免逐帧累积取整误差。
type ant struct {
	x, y       float64
	angle      float64 // 弧度，0 = 向右，PI/2 = 向下（屏幕坐标 y 轴向下）
	speed      float64 // 逻辑像素/秒
	wiggle     float64 // 正弦摆动的相位
	wiggleFreq float64 // 摆动频率（弧度/秒）
	turnBias   float64 // 固定转向偏置，让每只蚂蚁走的路不一样
	gait       float64 // 步态相位，决定用哪一帧腿的贴图
	pause      float64 // >0 表示短暂停下（蚂蚁也会停一下触角交流）

	delay   float64 // 出场延迟（秒）：到点才从屏幕外开始往里爬
	born    bool    // 是否已经出场
	entered bool    // 是否已经爬进过屏幕，决定要不要做边界回弹
	feeder  bool    // 蛋糕模式下的「进食蚁」：直奔蛋糕，其余蚂蚁在四周游走
}

// spawnWindowFor 按提醒停留时长决定「分批爬入」持续多久。
// 停留越久，进场铺得越开；但最多 14 秒，免得 5 分钟提醒到后半段还在冒新蚂蚁。
func spawnWindowFor(d time.Duration) float64 {
	win := d.Seconds() * 0.45
	if win > antSpawnWindowMax {
		win = antSpawnWindowMax
	}
	if win < 1.2 {
		win = 1.2
	}
	return win
}

// newAnts 为 count 只蚂蚁各自安排四边之外的出生点和出场时间。
// spawnWindow 是最后一只蚂蚁出场的时间（秒）；rng 由调用方传入，
// 预览模式可以固定种子，保证每次预览图一样。
func newAnts(w, h int, scale float64, rng *rand.Rand, spawnWindow float64, count int) []ant {
	if count < minAntCount {
		count = minAntCount
	}
	if count > maxAntCount {
		count = maxAntCount
	}
	ants := make([]ant, count)
	fw, fh := float64(w), float64(h)

	firstWave := antFirstWave
	if firstWave > count {
		firstWave = count
	}
	// 进食蚁均匀分散在整批蚂蚁里，并限制上限，避免高数量时全糊在蛋糕边。
	feederCount := count / antFeederEvery
	if feederCount < 4 {
		feederCount = 4
	}
	if feederCount > antFeederCap {
		feederCount = antFeederCap
	}

	// 速度跟着屏幕宽度走，但比「一上来就冲满屏」那版慢不少：
	// 让蚂蚁从边缘一点点往里渗，配合错峰出生，观感是从四周慢慢爬满。
	motion := float64(w) / 1500
	if motion < 0.55 {
		motion = 0.55
	}
	if motion > 1.6 {
		motion = 1.6
	}
	for i := range ants {
		edge := rng.Intn(4)
		var x, y, angle float64
		pad := (antSpawnPadMin + rng.Float64()*(antSpawnPadMax-antSpawnPadMin)) * scale
		switch edge {
		case 0: // 上边往下爬
			x, y = rng.Float64()*fw, -pad
			angle = math.Pi/2 + (rng.Float64()-0.5)*0.9
		case 1: // 下边往上爬
			x, y = rng.Float64()*fw, fh+pad
			angle = -math.Pi/2 + (rng.Float64()-0.5)*0.9
		case 2: // 左边往右爬
			x, y = -pad, rng.Float64()*fh
			angle = (rng.Float64() - 0.5) * 0.9
		default: // 右边往左爬
			x, y = fw+pad, rng.Float64()*fh
			angle = math.Pi + (rng.Float64()-0.5)*0.9
		}

		// 前几只立刻出发，其余按 0.72 次幂分布：前期稀疏，随后逐渐加密。
		var delay float64
		if i >= firstWave {
			delay = spawnWindow * math.Pow(rng.Float64(), 0.72)
		}
		ants[i] = ant{
			x: x, y: y, angle: angle, delay: delay,
			born:   i < firstWave, // 先遣队开场即出发，避免第一帧空白
			feeder: (i+1)*feederCount/count > i*feederCount/count,
			speed:      (antSpeedMin + rng.Float64()*(antSpeedMax-antSpeedMin)) * scale * motion,
			wiggle:     rng.Float64() * math.Pi * 2,
			wiggleFreq: 0.7 + rng.Float64()*1.5,
			turnBias:   (rng.Float64() - 0.5) * 0.35,
			gait:       rng.Float64() * 10,
		}
	}
	return ants
}

// cakeTarget 是蛋糕在蚂蚁层位图上的位置与当前外沿尺寸。
// 传入 stepAnts 后，进食蚁贴着蛋糕外沿一圈啃，其余蚂蚁在四周游走且不穿过蛋糕；
// 不传时维持原来的「全屏闻路游走」行为。
type cakeTarget struct {
	x, y    float64 // 蛋糕中心
	r       float64 // 兼容旧调用：近似半径；rx/ry 为 0 时用它当圆
	rx, ry  float64 // 当前蛋糕外沿椭圆的半宽/半高（随被吃掉而缩小）
}

// radii 返回蛋糕外沿的椭圆半径。
func (t cakeTarget) radii() (float64, float64) {
	if t.rx > 0 && t.ry > 0 {
		return t.rx, t.ry
	}
	return t.r, t.r
}

// stepAnts 推进所有蚂蚁一帧。dt 是秒，t 是从动画开始算的秒数。
// w/h 是屏幕（工作区）的像素尺寸；已进屏幕的蚂蚁越界就掉头回中央。
func stepAnts(ants []ant, dt, t float64, w, h int, rng *rand.Rand, target ...*cakeTarget) {
	cx, cy := float64(w)/2, float64(h)/2
	if len(target) > 0 && target[0] != nil {
		cx, cy = target[0].x, target[0].y
	}
	band := antEdgeBand

	for i := range ants {
		a := &ants[i]
		if !a.born {
			if t < a.delay {
				continue
			}
			a.born = true
		}

		// 偶尔停一下，触角动一动。在蛋糕边沿时更常停（像在啃）。
		nibble := 0.0
		rimX, rimY := 0.0, 0.0
		hasTarget := len(target) > 0 && target[0] != nil
		if hasTarget {
			rimX, rimY = target[0].radii()
			nd := ellipseNorm(a.x-target[0].x, a.y-target[0].y, rimX, rimY)
			if nd < 1.4 {
				nibble = 1.0
			}
		}
		if a.pause > 0 {
			a.pause -= dt
			a.gait += dt * 1.2
			continue
		}
		if rng.Float64() < dt*(0.12+nibble*0.28) {
			a.pause = 0.15 + rng.Float64()*(0.5+nibble*0.35)
		}

		speed := a.speed
		if hasTarget && (rimX > 0 || rimY > 0) {
			tgt := target[0]
			dx, dy := tgt.x-a.x, tgt.y-a.y
			dist := math.Hypot(dx, dy)
			nd := ellipseNorm(dx, dy, rimX, rimY)
			if dist > 0.001 {
				toCake := math.Atan2(dy, dx)
				orbitDir := 1.0
				if a.turnBias < 0 {
					orbitDir = -1.0
				}
				if nd < 1.02 {
					// 任何蚂蚁都不许踩到蛋糕正面/文字上：先转向外沿再绕行
					outAng := math.Atan2(dy/(rimY*rimY), dx/(rimX*rimX))
					desired := outAng + orbitDir*0.3
					a.angle += clampAbs(wrapAngle(desired-a.angle), 4.0*dt)
					speed *= 0.85
				} else if a.feeder {
					// 进食蚁：各自占据外沿上一个均匀分布、缓慢移动的位置，
					// 沿轮廓切线走过去，绝不横穿蛋糕正面。
					desired := toCake
					if nd < 1.32 {
						curAng := math.Atan2(dy/rimY, dx/rimX)
						slotSpeed := 0.16 + 0.14*(0.5+0.5*math.Sin(a.wiggle*2.3))
						slotAng := a.wiggle + orbitDir*t*slotSpeed
						sign := math.Copysign(1, wrapAngle(slotAng-curAng))
						// 沿椭圆切线走，而不是直线奔向轮廓上的某点（那样会横穿蛋糕）
						tanX := -rimX * math.Sin(curAng) * sign
						tanY := rimY * math.Cos(curAng) * sign
						nX, nY := math.Cos(curAng)/rimX, math.Sin(curAng)/rimY
						nLen := math.Hypot(nX, nY)
						if nLen > 1e-6 {
							nX, nY = nX/nLen, nY/nLen
						}
						ring := 1.04 + 0.05*(0.5+0.5*math.Sin(a.wiggle*3.1))
						rb := clampAbs((ring-nd)*2.5, 0.9)
						desired = math.Atan2(tanY+nY*rb, tanX+nX*rb)
						speed *= 0.7
					}
					a.angle += clampAbs(wrapAngle(desired-a.angle), 3.0*dt)
					a.angle += math.Sin(t*a.wiggleFreq+a.wiggle)*0.25*dt
				} else {
					// 游走蚁保留满屏闻路爬行；只在离得很远时极轻地往中间带一点，
					// 免得它们也全都聚到蛋糕边上把「进食蚁围着啃」的层次冲淡。
					a.angle += (math.Sin(t*a.wiggleFreq+a.wiggle)*0.9 + a.turnBias) * dt
					if dist > 3.0*math.Max(rimX, rimY) {
						a.angle += clampAbs(wrapAngle(toCake-a.angle), 0.25*dt)
					}
				}
			}
		} else {
			// 闻路式前进：低频摆动 + 每只蚂蚁自己的一点偏心
			a.angle += (math.Sin(t*a.wiggleFreq+a.wiggle)*0.9 + a.turnBias) * dt
		}
		a.x += math.Cos(a.angle) * speed * dt
		a.y += math.Sin(a.angle) * speed * dt
		a.gait += dt * (5.5 + speed*0.05)

		// 硬约束：万一某一步跨进了蛋糕内部，轻轻推回外沿，保证牌匾文字始终干净
		if hasTarget && rimX > 1 && rimY > 1 {
			tgt := target[0]
			nd := ellipseNorm(a.x-tgt.x, a.y-tgt.y, rimX, rimY)
			if nd < 0.98 && nd > 1e-6 {
				push := 0.99/nd - 1
				a.x += (a.x - tgt.x) * push
				a.y += (a.y - tgt.y) * push
			}
		}

		if !a.entered {
			// 还在屏幕外往里爬，先别把出生点当成「越界」弹回边缘
			if a.x >= 0 && a.x <= float64(w) && a.y >= 0 && a.y <= float64(h) {
				a.entered = true
			}
			continue
		}
		if a.x < -band || a.x > float64(w)+band || a.y < -band || a.y > float64(h)+band {
			// 掉头回蛋糕/屏幕中央，再加一点随机偏角，避免所有蚂蚁走同一条线
			a.angle = math.Atan2(cy-a.y, cx-a.x) + (rng.Float64()-0.5)*0.9
			a.x = math.Max(-band, math.Min(float64(w)+band, a.x))
			a.y = math.Max(-band, math.Min(float64(h)+band, a.y))
		}
	}
}

// ellipseNorm 是点到椭圆的归一化距离：1 = 正好在蛋糕外沿，<1 = 在蛋糕内。
func ellipseNorm(dx, dy, rx, ry float64) float64 {
	if rx <= 0 || ry <= 0 {
		return 1e9
	}
	return math.Hypot(dx/rx, dy/ry)
}

func clampAbs(v, lim float64) float64 {
	if v > lim {
		return lim
	}
	if v < -lim {
		return -lim
	}
	return v
}

// wrapAngle 把角度差归一化到 [-PI, PI]，避免转向时绕远路。
func wrapAngle(a float64) float64 {
	const twoPi = 2 * math.Pi
	a = math.Mod(a+math.Pi, twoPi)
	if a < 0 {
		a += twoPi
	}
	return a - math.Pi
}

// antAngleBin 把朝向映射到 antDirs 个预渲染方向之一。
// 用整数而不是每帧旋转贴图，是 25fps 全屏动画不卡的关键。
func antAngleBin(angle float64, dirs int) int {
	const twoPi = 2 * math.Pi
	a := math.Mod(angle, twoPi)
	if a < 0 {
		a += twoPi
	}
	step := twoPi / float64(dirs)
	bin := int(math.Floor(a/step + 0.5))
	if bin >= dirs {
		bin = 0
	}
	return bin
}

// antGaitFrame 在两组腿的位置之间来回切，做出"爬"的步态。
func antGaitFrame(gait float64) int {
	if math.Mod(math.Floor(gait), 2) == 0 {
		return 0
	}
	return 1
}

// fadeAlpha 按当前时间算整层透明度：淡入 → 全亮 → 淡出。
// 用整层 alpha（UpdateLayeredWindow 的 sourceConstantAlpha）而不是
// 逐只蚂蚁改颜色，淡出时几百个字节的写入就能搞定。
func fadeAlpha(elapsed, total time.Duration) byte {
	if elapsed <= 0 || total <= 0 {
		return 0
	}
	if elapsed > total {
		elapsed = total
	}
	a := float64(antMaxAlpha)
	if in := time.Duration(antFadeInMS) * time.Millisecond; elapsed < in {
		a = float64(elapsed) / float64(in) * antMaxAlpha
	}
	if left := total - elapsed; left < time.Duration(antFadeOutMS)*time.Millisecond {
		if left < 0 {
			left = 0
		}
		a = math.Min(a, float64(left)/float64(time.Duration(antFadeOutMS)*time.Millisecond)*antMaxAlpha)
	}
	if a < 0 {
		a = 0
	}
	if a > antMaxAlpha {
		a = antMaxAlpha
	}
	return byte(a + 0.5)
}
