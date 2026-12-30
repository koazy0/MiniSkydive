@echo off
cd /d "%~dp0"
wails3 build
if errorlevel 1 (pause) else (echo bin\MiniSkydive-Go.exe)
