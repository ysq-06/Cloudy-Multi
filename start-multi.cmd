@echo off
rem Launch the multi-source Cloudy build from this folder.
cd /d "%~dp0"

if not exist "Cloudy-multi.exe" (
  echo [ERROR] Cloudy-multi.exe not found next to this script.
  pause
  exit /b 1
)

tasklist /FI "IMAGENAME eq Cloudy-multi.exe" | find /I "Cloudy-multi.exe" >nul 2>&1
if %errorlevel%==0 (
  echo [WARN] Cloudy-multi.exe is already running.
  echo Close the old instance first, otherwise you may still see the old build.
  echo.
)

start "" "Cloudy-multi.exe"
echo Started Cloudy-multi.exe
