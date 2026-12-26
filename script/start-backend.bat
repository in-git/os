@echo off
setlocal
set "GOPROXY=https://goproxy.cn,direct"
if exist "D:\data\go\bin\go.exe" (
  set "GO=D:\data\go\bin\go.exe"
  set "PATH=D:\data\go\bin;%PATH%"
) else (
  set "GO=go"
)
for /f "usebackq delims=" %%G in (`"%GO%" env GOPATH`) do set "GOPATH=%%G"
set "AIR=%GOPATH%\bin\air.exe"
start "os-frontend" /D "%~dp0..\frontend" npm run dev
if not exist "%AIR%" (
  "%GO%" install github.com/air-verse/air@latest
  if errorlevel 1 goto fallback
)
if not exist "%AIR%" goto fallback
cd /d "%~dp0..\backend"
"%AIR%" -c .air.toml
if errorlevel 1 pause
exit /b

:fallback
cd /d "%~dp0..\backend"
"%GO%" run .
if errorlevel 1 pause
