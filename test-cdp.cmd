@echo off
setlocal
cd /d "%~dp0"
if not defined MINI_CHROME if exist "%ProgramFiles%\Google\Chrome\Application\chrome.exe" set "MINI_CHROME=%ProgramFiles%\Google\Chrome\Application\chrome.exe"
if not defined MINI_CHROME if exist "%ProgramFiles(x86)%\Google\Chrome\Application\chrome.exe" set "MINI_CHROME=%ProgramFiles(x86)%\Google\Chrome\Application\chrome.exe"
if not defined MINI_CHROME if exist "%LOCALAPPDATA%\Google\Chrome\Application\chrome.exe" set "MINI_CHROME=%LOCALAPPDATA%\Google\Chrome\Application\chrome.exe"
if not defined MINI_CHROME (
  echo Set MINI_CHROME to the absolute path of chrome.exe first.
  exit /b 1
)
if exist "%LOCALAPPDATA%\Programs\go\bin\go.exe" set "PATH=%LOCALAPPDATA%\Programs\go\bin;%PATH%"
go test -v -count=1 -timeout 120s -tags integration ./internal/browser ./internal/cdplab ./internal/wire
exit /b %ERRORLEVEL%
