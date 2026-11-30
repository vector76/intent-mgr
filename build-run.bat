@echo off
setlocal
cd /d "%~dp0"

:check
tasklist /FI "IMAGENAME eq imgr-tray.exe" /NH | "%SystemRoot%\System32\find.exe" /I "imgr-tray.exe" >nul
if not errorlevel 1 (
  echo Intent Manager's tray app is running.
  echo Wait until its runs are idle, then right-click the tray icon and quit it.
  echo Press a key once it has closed...
  pause >nul
  goto check
)

go install ./cmd/imgr || goto failed
if exist bin\imgr.exe del bin\imgr.exe
go build -ldflags=-H=windowsgui -o bin\imgr-tray.exe ./cmd/imgr || goto failed
start "" "%~dp0bin\imgr-tray.exe" tray
exit /b 0

:failed
echo Build failed; the tray app was not restarted.
pause
exit /b 1