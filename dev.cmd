@echo off
cd /d "%~dp0"
wails3 dev
if errorlevel 1 pause
