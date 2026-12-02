@echo off
cd /d "%~dp0"
set POKER_PORT=28083
echo.
echo   Texas Holdem table
echo   Local : http://localhost:28083/
echo   LAN   : http://THIS-PC-IP:28083/
echo.
echo   Keep this window open while playing.
echo   Press Ctrl+C to stop the server.
echo.
holdem.exe
pause
