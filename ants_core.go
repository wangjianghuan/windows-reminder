package main

import (
	"math"
	"math/rand"
	"time"
)

// 蚂蚁爬屏的运动模型。这里只做纯数学计算，不碰 Win32，
// 所以能在任何平台上跑单测；渲染部分放在 ants_render.go。
//
// 每只蚂蚁有位置、朝向、速度和一个自己的摆动频率。它不会走直线：
// 朝向会随一条低频正弦缓慢摆动，再叠一点固定偏置，看起来像在"闻路"。
// 走到边缘就掉头回屏幕中央，所以蚂蚁会在屏幕里持续游走而不是爬出去就不见了。

const (
	antCount = 120 // 同时爬行的蚂蚁数量

	antSpawnPad = 24.0 // 从屏幕外这么远的地方爬进来
	antEdgeBand = 6.0  // 进入屏幕后允许超出边界的余量（超出就掉头）

	antSpeedMin = 60.0 // 逻辑像素/秒，实际还要乘 DPI 和屏幕宽度系数
	antSpeedMax = 130.0

	antFrameMS = 40 // 动画帧间隔，25fps：够顺滑，又不至于把 CPU 吃满

	antFadeInMS  = 350  // 刚出现时淡入
	antFadeOutMS = 900  // 消失前淡出，避免"唰"一下没了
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
}

// newAnts 在屏幕四边之外撒下 antCount 只蚂蚁，朝向屏幕内部。
// rng 由调用方传入，预览模式可以固定种子，保证每次预览图一样。
func newAnts(w, h int, scale float64, rng *rand.Rand) []ant {
	ants := make([]ant, antCount)
	fw, fh := float64(w), float64(h)

	// 速度跟着屏幕宽度走：6 秒的提醒里，蚂蚁要在 1080p 和笔记本 1366 上
	// 都能从边缘爬到中间。固定 px/s 会让大屏上永远只爬满一圈边。
	motion := float64(w) / 1200
	if motion < 0.6 {
		motion = 0.6
	}
	if motion > 2.2 {
		motion = 2.2
	}
	for i := range ants {
		edge := rng.Intn(4)
		var x, y, angle float64
		pad := antSpawnPad * scale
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
		ants[i] = ant{
			x: x, y: y, angle: angle,
			speed:      (antSpeedMin + rng.Float64()*(antSpeedMax-antSpeedMin)) * scale * motion,
			wiggle:     rng.Float64() * math.Pi * 2,
			wiggleFreq: 0.7 + rng.Float64()*1.5,
			turnBias:   (rng.Float64() - 0.5) * 0.35,
			gait:       rng.Float64() * 10,
		}
	}
	return ants
}

// stepAnts 推进所有蚂蚁一帧。dt 是秒，t 是从动画开始算的秒数。
// w/h 是屏幕（工作区）的像素尺寸；蚂蚁越界就掉头回中心。
func stepAnts(ants []ant, dt, t float64, w, h int, rng *rand.Rand) {
	cx, cy := float64(w)/2, float64(h)/2
	band := antEdgeBand

	for i := range ants {
		a := &ants[i]

		// 偶尔停一下，触角动一动。暂停时腿还在慢慢倒腾。
		if a.pause > 0 {
			a.pause -= dt
			a.gait += dt * 1.2
			continue
		}
		if rng.Float64() < dt*0.12 {
			a.pause = 0.15 + rng.Float64()*0.5
		}

		// 闻路式前进：低频摆动 + 每只蚂蚁自己的一点偏心
		a.angle += (math.Sin(t*a.wiggleFreq+a.wiggle)*0.9 + a.turnBias) * dt
		a.x += math.Cos(a.angle) * a.speed * dt
		a.y += math.Sin(a.angle) * a.speed * dt
		a.gait += dt * (5.5 + a.speed*0.05)

		if a.x < -band || a.x > float64(w)+band || a.y < -band || a.y > float64(h)+band {
			// 掉头回屏幕中央，再加一点随机偏角，避免所有蚂蚁走同一条线
			a.angle = math.Atan2(cy-a.y, cx-a.x) + (rng.Float64()-0.5)*0.9
			a.x = math.Max(-band, math.Min(float64(w)+band, a.x))
			a.y = math.Max(-band, math.Min(float64(h)+band, a.y))
		}
	}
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
