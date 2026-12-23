package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func TestAntCountAndSpawnEdges(t *testing.T) {
	const w, h = 1920, 1080
	ants := newAnts(w, h, 1, rand.New(rand.NewSource(42)), 8)
	if len(ants) != antCount {
		t.Fatalf("蚂蚁数量 = %d，期望 %d", len(ants), antCount)
	}

	inside, ready := 0, 0
	for _, a := range ants {
		// 出生点都在屏幕之外（四边 + 出生带）
		if a.x > 0 && a.x < w && a.y > 0 && a.y < h {
			inside++
		}
		if a.born || a.entered || a.delay < 0 {
			ready++
		}
	}
	if inside > 0 {
		t.Fatalf("有 %d 只蚂蚁出生在屏幕内，应该是从四边爬进来", inside)
	}
	if ready != antFirstWave {
		t.Fatalf("开场出场 %d 只，期望先遣队 %d 只", ready, antFirstWave)
	}
}

func TestAntsSpawnGradually(t *testing.T) {
	const w, h = 1920, 1080
	const spawnWindow = 8.0
	rng := rand.New(rand.NewSource(99))
	ants := newAnts(w, h, 1, rng, spawnWindow)
	const dt = float64(antFrameMS) / 1000

	visible := func() int {
		n := 0
		for _, a := range ants {
			if a.born {
				n++
			}
		}
		return n
	}

	// 开场只应有先遣队，不能一下全冒出来
	if n := visible(); n != antFirstWave {
		t.Fatalf("开场出场 %d 只，期望先遣队 %d 只", n, antFirstWave)
	}

	prev := visible()
	for frame := 1; frame <= int(spawnWindow/dt)+20; frame++ {
		tSec := float64(frame) * dt
		stepAnts(ants, dt, tSec, w, h, rng)
		n := visible()
		if n < prev {
			t.Fatalf("第 %d 帧出场数从 %d 倒退到 %d", frame, prev, n)
		}
		prev = n
	}
	if prev != antCount {
		t.Fatalf("进场窗口结束后只出场 %d 只，期望 %d 只", prev, antCount)
	}

	// 前 1 秒里绝大多数蚂蚁还没到场，后半段才陆续爬满
	rng2 := rand.New(rand.NewSource(99))
	ants2 := newAnts(w, h, 1, rng2, spawnWindow)
	for frame := 0; frame < int(1.0/dt); frame++ {
		stepAnts(ants2, dt, float64(frame)*dt, w, h, rng2)
	}
	early := 0
	for _, a := range ants2 {
		if a.born {
			early++
		}
	}
	if early >= antCount/3 {
		t.Fatalf("第 1 秒就出场了 %d/%d 只，太突然，不像从四边慢慢爬出", early, antCount)
	}
}

func TestAntsStayNearScreen(t *testing.T) {
	const w, h = 1280, 720
	rng := rand.New(rand.NewSource(7))
	ants := newAnts(w, h, 1, rng, 6)

	// 模拟 60 秒，每帧 40ms
	for frame := 0; frame < 1500; frame++ {
		tSec := float64(frame) * float64(antFrameMS) / 1000
		stepAnts(ants, float64(antFrameMS)/1000, tSec, w, h, rng)
		for i, a := range ants {
			if math.IsNaN(a.x) || math.IsNaN(a.y) || math.IsNaN(a.angle) {
				t.Fatalf("第 %d 帧第 %d 只蚂蚁出现 NaN", frame, i)
			}
			if !a.born || !a.entered {
				// 还没进场的蚂蚁在出生带附近游走，允许比出生带稍远一点
				const slack = 100.0
				if a.x < -antSpawnPadMax-slack || a.x > w+antSpawnPadMax+slack ||
					a.y < -antSpawnPadMax-slack || a.y > h+antSpawnPadMax+slack {
					t.Fatalf("第 %d 帧第 %d 只未进场蚂蚁跑得太远：(%.1f, %.1f)", frame, i, a.x, a.y)
				}
				continue
			}
			if a.x < -antEdgeBand-1 || a.x > w+antEdgeBand+1 ||
				a.y < -antEdgeBand-1 || a.y > h+antEdgeBand+1 {
				t.Fatalf("第 %d 帧第 %d 只蚂蚁跑出屏幕太远：(%.1f, %.1f)", frame, i, a.x, a.y)
			}
		}
	}
}

func TestSpawnWindowFor(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want float64
	}{
		{time.Second, 1.2},
		{6 * time.Second, 2.7},
		{10 * time.Second, 4.5},
		{60 * time.Second, antSpawnWindowMax},
		{300 * time.Second, antSpawnWindowMax},
	}
	for _, c := range cases {
		if got := spawnWindowFor(c.d); math.Abs(got-c.want) > 1e-6 {
			t.Fatalf("spawnWindowFor(%v) = %.3f，期望 %.3f", c.d, got, c.want)
		}
	}
}

func TestAntAngleBin(t *testing.T) {
	cases := []struct {
		angle float64
		want  int
	}{
		{0, 0},
		{math.Pi / 2, antDirs / 4},
		{math.Pi, antDirs / 2},
		{-math.Pi / 2, 3 * antDirs / 4},
		{2 * math.Pi, 0},
	}
	for _, c := range cases {
		if got := antAngleBin(c.angle, antDirs); got != c.want {
			t.Fatalf("antAngleBin(%.3f) = %d，期望 %d", c.angle, got, c.want)
		}
	}
}

func TestFadeAlpha(t *testing.T) {
	total := 6 * time.Second
	cases := []struct {
		elapsed time.Duration
		want    byte
	}{
		{0, 0},
		{time.Duration(antFadeInMS/2) * time.Millisecond, 128},
		{time.Second, 255},
		{total - time.Second, 255},
		{total - time.Duration(antFadeOutMS/2)*time.Millisecond, 128},
		{total, 0},
		{total + time.Second, 0},
	}
	for _, c := range cases {
		if got := fadeAlpha(c.elapsed, total); got != c.want {
			t.Fatalf("fadeAlpha(%v) = %d，期望 %d", c.elapsed, got, c.want)
		}
	}
}

func TestAntSpritesRendered(t *testing.T) {
	sprites := buildAntSprites(1)
	if len(sprites) != antDirs*antGaitFrames {
		t.Fatalf("贴图数量 = %d，期望 %d", len(sprites), antDirs*antGaitFrames)
	}
	for i, sp := range sprites {
		opaque := 0
		for p := 3; p < len(sp.px); p += 4 {
			if sp.px[p] > 0 {
				opaque++
			}
		}
		if opaque < 100 {
			t.Fatalf("第 %d 张贴图只有 %d 个不透明像素，蚂蚁没画出来", i, opaque)
		}
		if opaque > sp.w*sp.h/2 {
			t.Fatalf("第 %d 张贴图有 %d 个不透明像素，蚂蚁糊成一团了", i, opaque)
		}
	}

	// 朝向 0（头朝右）时，像素重心的 x 应该偏在画布右侧一点——
	// 蚂蚁头大而圆，重心天然靠前。这能挡住"角度旋转方向写反"这类错误。
	sp := sprites[0]
	cx := float64(sp.w-1) / 2
	var sumX, sumW float64
	for y := 0; y < sp.h; y++ {
		for x := 0; x < sp.w; x++ {
			a := float64(sp.px[(y*sp.w+x)*4+3]) / 255
			sumX += float64(x) * a
			sumW += a
		}
	}
	if sumW == 0 || sumX/sumW <= cx {
		t.Fatalf("朝右的蚂蚁重心没有偏右：%.2f vs 中心 %.2f", sumX/sumW, cx)
	}
}
