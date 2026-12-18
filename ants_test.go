package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

func TestAntCountAndSpawnEdges(t *testing.T) {
	const w, h = 1920, 1080
	ants := newAnts(w, h, 1, rand.New(rand.NewSource(42)))
	if len(ants) != antCount {
		t.Fatalf("蚂蚁数量 = %d，期望 %d", len(ants), antCount)
	}

	inside := 0
	for _, a := range ants {
		// 出生点都在屏幕之外（四边 + 24px）
		if a.x > 0 && a.x < w && a.y > 0 && a.y < h {
			inside++
		}
	}
	if inside > 0 {
		t.Fatalf("有 %d 只蚂蚁出生在屏幕内，应该是从四边爬进来", inside)
	}
}

func TestAntsStayNearScreen(t *testing.T) {
	const w, h = 1280, 720
	rng := rand.New(rand.NewSource(7))
	ants := newAnts(w, h, 1, rng)

	// 模拟 60 秒，每帧 40ms
	for frame := 0; frame < 1500; frame++ {
		tSec := float64(frame) * float64(antFrameMS) / 1000
		stepAnts(ants, float64(antFrameMS)/1000, tSec, w, h, rng)
		for i, a := range ants {
			if math.IsNaN(a.x) || math.IsNaN(a.y) || math.IsNaN(a.angle) {
				t.Fatalf("第 %d 帧第 %d 只蚂蚁出现 NaN", frame, i)
			}
			if a.x < -antEdgeBand-1 || a.x > w+antEdgeBand+1 ||
				a.y < -antEdgeBand-1 || a.y > h+antEdgeBand+1 {
				t.Fatalf("第 %d 帧第 %d 只蚂蚁跑出屏幕太远：(%.1f, %.1f)", frame, i, a.x, a.y)
			}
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
