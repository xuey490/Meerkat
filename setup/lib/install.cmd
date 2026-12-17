@echo off
rem Meerkat Monitor one-click installer launcher (server and agent packages both use this file).
rem Double-clicking it requests administrator rights (UAC) and runs install.ps1 in a new window that stays open
rem so the installation log and the final summary remain visible.
rem Arguments are passed through, for example:  install.cmd -ServerAddress 192.168.1.10
setlocal
set ARGS=%*
rem Escape embedded double quotes so they survive the PowerShell command line below.
set ARGS=%ARGS:"=\"%
net session >nul 2>&1
if errorlevel 1 (
    echo Requesting administrator privileges...
    powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath powershell.exe -Verb RunAs -WorkingDirectory '%~dp0' -ArgumentList '-NoExit','-NoProfile','-ExecutionPolicy','Bypass','-File','\"%~dp0install.ps1\"','%ARGS%'"
    exit /b 1
)
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
exit /b %ERRORLEVEL%
