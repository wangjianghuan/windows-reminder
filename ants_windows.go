//go:build windows

package main

import (
	"fmt"
	"log"
	"math/rand"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// 蚂蚁层是一个铺满「工作区」的分层窗口，叠在提醒卡片之上：
//
//   - WS_EX_TRANSPARENT 让所有鼠标事件穿透到下面，可以继续打字办公；
//   - WS_EX_NOACTIVATE / WS_EX_TOOLWINDOW 保证不抢焦点、不进任务栏；
//   - 每帧用 UpdateLayeredWindow 提交一张全屏 32 位 BGRA 位图，
//     sourceConstantAlpha 同时承担淡入淡出，省掉逐蚂蚁改颜色。
//
// 生命周期完全跟随卡片：卡片到点关闭 / 被点击关闭 / 被新提醒顶替时，
// 蚂蚁层一起销毁。它自己没有定时器之外的存活理由。

const (
	wsExTransparent = 0x00000020 // 鼠标事件穿透
	timerAnts       = 3         // 动画定时器 ID（卡片用了 1 关闭、2 心跳）

	antClassName = "XiaoBuAntsLayerWnd"
)

var (
	antClassPtr = utf16Ptr(antClassName)

	antHwnd uintptr // 原子访问，0 = 没有蚂蚁层

	// 只在 UI 线程内读写，无并发问题
	antScreenDC                 syscall.Handle
	antDC, antBitmap, antOldObj syscall.Handle
	antBits                     []byte
	antX, antY, antW, antH      int
	antSprites                  []antSprite
	antAnts                     []ant
	antRng                      *rand.Rand
	antStart                    time.Time
	antDuration                 time.Duration
	antTargetX, antTargetY      float64 // 蛋糕中心在蚂蚁层位图中的坐标
	antCakeR                    float64 // 完整蛋糕的近似半径（兼容）
	antRimX, antRimY            float64 // 完整蛋糕外沿椭圆半径
)

// showAnts 在蛋糕卡片之上铺一层全屏透明蚂蚁窗口。
// duration 用卡片的停留秒数，两者同时消失；target 告诉蚂蚁往哪块蛋糕聚拢；
// count 由页面配置决定，决定这次爬来多少只蚂蚁。
func showAnts(duration time.Duration, target cakeTarget, count int) error {
	if duration <= 0 {
		duration = time.Duration(defaultCloseAfter) * time.Second
	}
	if atomic.LoadUintptr(&antHwnd) != 0 {
		return nil // 已经在爬了，不重复铺一层
	}

	// 工作区已排除任务栏，和卡片用同一个来源。
	var wa smallRect
	pSystemParametersInfoW.Call(spiGetWorkAre, 0, uintptr(unsafe.Pointer(&wa)), 0)
	antX, antY = int(wa.left), int(wa.top)
	antW, antH = int(wa.right-wa.left), int(wa.bottom-wa.top)
	if antW <= 0 || antH <= 0 {
		return fmt.Errorf("取不到工作区尺寸，无法铺蚂蚁层")
	}

	hwnd, _, err := pCreateWindowExW.Call(
		wsExTopmost|wsExToolWnd|wsExNoActive|wsExLayered|wsExTransparent,
		uintptr(unsafe.Pointer(antClassPtr)),
		0, wsPopup,
		uintptr(antX), uintptr(antY), uintptr(antW), uintptr(antH),
		0, 0, 0, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("创建蚂蚁层窗口失败：%v", err)
	}

	// 屏幕 DC 和兼容 DC 常驻到蚂蚁层销毁，避免每帧 GetDC/CreateDIBSection。
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		pDestroyWindow.Call(hwnd)
		return fmt.Errorf("获取屏幕 DC 失败")
	}
	antScreenDC = syscall.Handle(screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	if mem == 0 {
		cleanupAnts()
		pDestroyWindow.Call(hwnd)
		return fmt.Errorf("创建蚂蚁层内存 DC 失败")
	}
	bi := bitmapInfoHeader{
		biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		biWidth:       int32(antW),
		biHeight:      -int32(antH), // 自上而下，和 drawAnts 的行序一致
		biPlanes:      1,
		biBitCount:    32,
		biCompression: 0,
	}
	var bits unsafe.Pointer
	hbm, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), 0,
		uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		pDeleteDC.Call(mem)
		cleanupAnts()
		pDestroyWindow.Call(hwnd)
		return fmt.Errorf("创建蚂蚁层位图失败")
	}
	antDC = syscall.Handle(mem)
	antBitmap = syscall.Handle(hbm)
	antBits = unsafe.Slice((*byte)(bits), antW*antH*4)
	oldObj, _, _ := pSelectObject.Call(mem, hbm)
	antOldObj = syscall.Handle(oldObj)

	antSprites = buildAntSprites(curScale)
	antRng = rand.New(rand.NewSource(time.Now().UnixNano()))
	antAnts = newAnts(antW, antH, curScale, antRng, spawnWindowFor(duration), count)
	antStart = time.Now()
	antDuration = duration
	antTargetX = target.x - float64(antX)
	antTargetY = target.y - float64(antY)
	antCakeR, antRimX, antRimY = target.r, target.rx, target.ry

	// 先画第一帧再显示，避免闪一下空白窗口
	drawAnts(antBits, antW, antH, antSprites, antAnts)
	paintAnts(hwnd)

	pSetTimer.Call(hwnd, timerAnts, antFrameMS, 0)
	atomic.StoreUintptr(&antHwnd, hwnd)
	pShowWindow.Call(hwnd, swShowNoActiv)
	return nil
}

// tickAnts 推进一帧：更新位置 → 重画整张位图 → 提交到屏幕。
// 蛋糕被啃得越小，蚂蚁的聚集半径也跟着缩小，始终贴着蛋糕边缘吃。
func tickAnts(hwnd uintptr) {
	elapsed := time.Since(antStart)
	eat := cakeEatProgress(elapsed, antDuration)
	k := cakeScaleFor(eat)
	tgt := cakeTarget{
		x: antTargetX, y: antTargetY,
		r: antCakeR * k, rx: antRimX * k, ry: antRimY * k,
	}
	stepAnts(antAnts, float64(antFrameMS)/1000, elapsed.Seconds(), antW, antH, antRng, &tgt)
	drawAnts(antBits, antW, antH, antSprites, antAnts)
	paintAnts(hwnd)
	// 到点后由卡片的关闭定时器负责销毁；这里只把透明度降到 0，衔接得更自然。
}

// paintAnts 把全屏位图贴到分层窗口，alpha 同时控制整层淡入淡出。
func paintAnts(hwnd uintptr) {
	a := fadeAlpha(time.Since(antStart), antDuration)
	dstPt := pointT{int32(antX), int32(antY)}
	sz := sizeT{int32(antW), int32(antH)}
	var srcPt pointT
	blend := blendFunction{blendOp: 0, sourceConstantAlpha: a, alphaFormat: 1}
	ok, _, err := pUpdateLayeredWindow.Call(hwnd, uintptr(antScreenDC),
		uintptr(unsafe.Pointer(&dstPt)), uintptr(unsafe.Pointer(&sz)),
		uintptr(antDC), uintptr(unsafe.Pointer(&srcPt)), 0,
		uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
	if ok == 0 {
		log.Printf("[蚂蚁层] 绘制失败：%v", err)
	}
}

// stopAnts 销毁蚂蚁层。卡片关闭、被顶替、进程退出时都要走到这里。
func stopAnts() {
	h := atomic.SwapUintptr(&antHwnd, 0)
	if h == 0 {
		return
	}
	pKillTimer.Call(h, timerAnts)
	pDestroyWindow.Call(h)
	cleanupAnts()
}

// raiseAnts 把蚂蚁层重新抬到最上层。
// 强制休息的心跳每 500ms 会把卡片抬到顶，紧接着再抬一次蚂蚁，
// 否则卡片会把蚂蚁压在下面（两者都是 TOPMOST，后抬的在上）。
func raiseAnts() {
	if h := atomic.LoadUintptr(&antHwnd); h != 0 {
		pSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
}

// cleanupAnts 释放 GDI 资源。wmDestroy 和 stopAnts 都会调，靠句柄置 0 防重复。
func cleanupAnts() {
	if antScreenDC != 0 {
		pReleaseDC.Call(0, uintptr(antScreenDC))
		antScreenDC = 0
	}
	if antDC == 0 {
		return
	}
	if antOldObj != 0 {
		pSelectObject.Call(uintptr(antDC), uintptr(antOldObj))
		antOldObj = 0
	}
	if antBitmap != 0 {
		pDeleteObject.Call(uintptr(antBitmap))
		antBitmap = 0
	}
	pDeleteDC.Call(uintptr(antDC))
	antDC = 0
	antBits = nil
	antSprites = nil
	antAnts = nil
}

// registerAntClass 注册蚂蚁层的独立窗口类。
// 用独立类而不是复用卡片类，是为了让两边消息处理彻底分开：
// 卡片的 wmClose/wmLButtonUp 有自己的强制休息逻辑，蚂蚁层必须一概忽略。
func registerAntClass() {
	instance, _, _ := pGetModuleHandleW.Call(0)
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		style:         0x0020, // CS_OWNDC
		lpfnWndProc:   syscall.NewCallback(antsWndProc),
		hInstance:     syscall.Handle(instance),
		lpszClassName: antClassPtr,
	}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

func antsWndProc(hwnd syscall.Handle, msg uint32, wParam, lParam uintptr) uintptr {
	defer func() {
		if r := recover(); r != nil {
			// 回调里 panic 会直接崩进程，必须兜住并打日志（见 notify_windows.go 的说明）
			log.Printf("[antsWndProc] msg=0x%X panic：%v", msg, r)
			pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
		}
	}()

	switch msg {
	case wmTimer:
		if wParam == timerAnts {
			tickAnts(uintptr(hwnd))
		}
		return 0
	case wmPaint:
		var ps paintStruct
		pBeginPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmEraseBkgnd:
		return 1
	case wmDestroy:
		cleanupAnts()
		return 0
	case wmClose, wmLButtonUp, wmSupersede:
		// 鼠标本来就穿透，这类消息只可能来自程序内部。
		// 蚂蚁层跟着卡片走，不自己决定什么时候消失。
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}
