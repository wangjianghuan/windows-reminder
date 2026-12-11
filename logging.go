package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
)

// 日志文件超过这个大小就轮转一次，只保留上一份，避免长期运行后无限变大。
const maxLogBytes = 1 << 20 // 1MB

// setupLog 让日志同时写控制台和 exe 同目录的 restreminder.log。
//
// 为什么必须有文件日志：exe 是 GUI 子系统编的（没有控制台窗口），
// 命令行运行时也可能没有终端。这时候 log 只往 stderr 写等于写进了黑洞。
// 一旦程序在后台悄悄退出、或者某个环节卡住不再提醒，
// 用户手上什么线索都没有，只能靠猜。
func setupLog() {
	log.SetFlags(log.Ltime | log.Lmsgprefix)
	log.SetPrefix("[提醒] ")

	p := filepath.Join(filepath.Dir(configPath()), "restreminder.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > maxLogBytes {
		_ = os.Remove(p + ".1")
		_ = os.Rename(p, p+".1")
	}

	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return // 目录不可写就只打控制台，不因为这个拦住启动
	}
	// 文件放在第一位，stderr 包一层吞掉错误：
	// io.MultiWriter 遇到第一个 writer 报错就会中止，后面的也就不写了。
	// GUI 版（-H windowsgui）没有控制台，os.Stderr 写入必然失败，
	// 如果顺序反了或者不兜底，日志会连文件都进不去。
	log.SetOutput(io.MultiWriter(f, ignoreErrWriter{os.Stderr}))
}

// ignoreErrWriter 包一层，把底层写入错误当成成功。
// 控制台不存在时向 stderr 写会失败，但那是预期情况，不该影响文件日志。
type ignoreErrWriter struct{ w io.Writer }

func (x ignoreErrWriter) Write(p []byte) (int, error) {
	_, _ = x.w.Write(p)
	return len(p), nil
}

// mustWd 返回当前工作目录，拿不到就返回 "?"。
// 启动日志里记它，是为了区分「手动双击/命令行启动」和「开机自启」——
// 后者的工作目录通常是 C:\Windows\System32，一眼就能认出来。
func mustWd() string {
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "?"
}
