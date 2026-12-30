@echo off
setlocal
cd /d "%~dp0"
if /i not "%~1"=="fixture-only" (
  echo This test briefly uses the real mouse and keyboard inside a disposable test field.
  echo Close sensitive windows first. Start with test-windows.cmd fixture-only on an idle desktop.
  exit /b 2
)
if exist "%LOCALAPPDATA%\Programs\go\bin\go.exe" set "PATH=%LOCALAPPDATA%\Programs\go\bin;%PATH%"
set "MINISKYDIVE_TEST_INPUT=fixture-only"
echo Starting in 4 seconds. Leave the mouse and keyboard idle, or press Ctrl+C to cancel.
timeout /t 4 /nobreak >nul
if errorlevel 1 exit /b 2
go test -v -count=1 -tags wininput -timeout 25s -run "^TestWin32InputLoop$" ./internal/desktop
exit /b %ERRORLEVEL%
