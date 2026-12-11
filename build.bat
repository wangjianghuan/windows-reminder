@echo off
rem Build restreminder.exe (Windows amd64).
rem Requires Go 1.20+. See go.mod for why the language version is pinned.
rem
rem -H windowsgui 是关键：不加它 exe 是控制台程序，会挂一个黑窗口，
rem 而关掉那个窗口会让 Windows 发出 CTRL_CLOSE_EVENT，
rem Go 运行时把它当成 SIGTERM，程序就跟着退出了 —— 提醒随之停止。
rem 加了它就没有控制台窗口可关，日志照旧写 restreminder.log。
setlocal
set GOOS=windows
set GOARCH=amd64
go build -trimpath -ldflags="-s -w -H windowsgui" -o restreminder.exe .
if errorlevel 1 (
    echo.
    echo [FAILED] build error, see output above.
    pause
    exit /b 1
)
echo.
echo [OK] restreminder.exe generated.
echo      Log file: restreminder.log (next to the exe)
