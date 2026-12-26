@echo off
setlocal
set "GOPROXY=https://goproxy.cn,direct"
if exist "D:\data\go\bin\go.exe" (
  set "GO=D:\data\go\bin\go.exe"
) else (
  set "GO=go"
)
cd /d "%~dp0..\backend"
%GO% run .
if errorlevel 1 pause
