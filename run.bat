@echo off
setlocal
cd /d "%~dp0"

if not exist "%~dp0bin\imgr-tray.exe" (
  echo bin\imgr-tray.exe doesn't exist yet. Run build-run.bat first.
  echo Press a key to close...
  pause >nul
  exit /b 1
)

tasklist /FI "IMAGENAME eq imgr-tray.exe" /NH | "%SystemRoot%\System32\find.exe" /I "imgr-tray.exe" >nul
if not errorlevel 1 (
  echo Intent Manager's tray app is already running; not starting a second one.
  echo Press a key to close...
  pause >nul
  exit /b 1
)

start "" "%~dp0bin\imgr-tray.exe" tray
exit /b 0
