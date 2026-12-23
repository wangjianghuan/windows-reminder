package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func TestCakeEatProgress(t *testing.T) {
	const total = 60 * time.Second
	cases := []struct {
		elapsed time.Duration
		want    float64
	}{
		{0, 0},
		{4 * time.Second, 0},  // 前 8% 蚂蚁还在路上，蛋糕完好
		{4_800 * time.Millisecond, 0},
		{total, 1},            // 到点正好吃光
		{total + time.Second, 1},
	}
	for _, c := range cases {
		if got := cakeEatProgress(c.elapsed, total); math.Abs(got-c.want) > 1e-6 {
			t.Fatalf("cakeEatProgress(%v) = %.4f，期望 %.4f", c.elapsed, got, c.want)
		}
	}
	// 中间必须单调递增，且最后几秒仍在缓慢啃、不是突然一口吞掉
	prev := 0.0
	for s := 5; s <= 60; s++ {
		got := cakeEatProgress(time.Duration(s)*time.Second, total)
		if got < prev-1e-9 {
			t.Fatalf("第 %d 秒吃掉的进度从 %.4f 倒退到 %.4f", s, prev, got)
		}
		prev = got
	}
	if last := cakeEatProgress(59*time.Second, total); last > 0.995 || last < 0.94 {
		t.Fatalf("最后一秒前吃掉 %.4f，应该还剩一小块慢慢啃完", last)
	}
}

func TestCakeShrinksToNothing(t *testing.T) {
	l := newCakeLayout(1, true, true)
	bites := buildCakeBites(l)

	countOpaque := func(eat float64) int {
		pix, _, _ := l.renderCake(eat, bites)
		n := 0
		for i := 3; i < len(pix); i += 4 {
			if pix[i] > 20 {
				n++
			}
		}
		return n
	}

	full := countOpaque(0)
	if full < 10000 {
		t.Fatalf("完整蛋糕只有 %d 个不透明像素，蛋糕没画出来", full)
	}
	mid := countOpaque(0.5)
	late := countOpaque(0.85)
	if !(mid < full && late < mid) {
		t.Fatalf("蛋糕没有随进度变小：full=%d mid=%d late=%d", full, mid, late)
	}
	if got := countOpaque(1); got != 0 {
		t.Fatalf("eat=1 时还剩 %d 个像素，应该正好吃光", got)
	}
}

func TestFeederAntsConvergeOnCake(t *testing.T) {
	const w, h = 1920, 1080
	rng := rand.New(rand.NewSource(31))
	ants := newAnts(w, h, 1, rng, 6, defaultAntCount)
	tgt := cakeTarget{x: w / 2, y: h / 2, r: 120}

	feeders := 0
	for _, a := range ants {
		if a.feeder {
			feeders++
		}
	}
	if feeders == 0 || feeders >= len(ants)/2 {
		t.Fatalf("进食蚁数量 %d/%d 不合理", feeders, len(ants))
	}

	const dt = float64(antFrameMS) / 1000
	for frame := 0; frame < int(40/dt); frame++ {
		stepAnts(ants, dt, float64(frame)*dt, w, h, rng, &tgt)
	}
	near, far := 0, 0
	for _, a := range ants {
		d := math.Hypot(a.x-tgt.x, a.y-tgt.y)
		if a.feeder {
			if d < tgt.r*1.6 {
				near++
			}
		} else if d > tgt.r*1.6 {
			far++
		}
	}
	if near < feeders/2 {
		t.Fatalf("只有 %d/%d 只进食蚁靠近蛋糕", near, feeders)
	}
	// 其余蚂蚁不该全部糊在蛋糕上
	if far < len(ants)/4 {
		t.Fatalf("只有 %d 只游走蚁留在蛋糕外，蛋糕会被盖住", far)
	}
}

func TestAntsStayOutsideCakeRim(t *testing.T) {
	const w, h = 1920, 1080
	rng := rand.New(rand.NewSource(77))
	ants := newAnts(w, h, 1, rng, 6, defaultAntCount)
	tgt := cakeTarget{x: w / 2, y: h / 2, rx: 134, ry: 62}

	const dt = float64(antFrameMS) / 1000
	for frame := 0; frame < int(45/dt); frame++ {
		stepAnts(ants, dt, float64(frame)*dt, w, h, rng, &tgt)
		for i, a := range ants {
			if !a.born || !a.entered {
				continue
			}
			nd := ellipseNorm(a.x-tgt.x, a.y-tgt.y, tgt.rx, tgt.ry)
			if nd < 0.96 {
				t.Fatalf("第 %d 帧第 %d 只蚂蚁爬进蛋糕内部：nd=%.3f", frame, i, nd)
			}
		}
	}
}
