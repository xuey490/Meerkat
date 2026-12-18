@echo off
rem Meerkat Monitor management entry: forwards all arguments to monitor.ps1 in the install directory.
rem Every command needs administrator rights (the install directory is readable by SYSTEM and administrators only),
rem so when started without elevation this launcher re-runs itself elevated in a new window that stays open.
setlocal
set "SCRIPT=%~dp0monitor.ps1"
if not exist "%SCRIPT%" set "SCRIPT=%~dp0app\lib\monitor.ps1"
if not exist "%SCRIPT%" (
    echo monitor.ps1 not found next to monitor.cmd. Run monitor.cmd from the Meerkat Monitor install directory.
    exit /b 1
)
set ARGS=%*
rem Escape embedded double quotes so they survive the PowerShell command line below.
set ARGS=%ARGS:"=\"%
net session >nul 2>&1
if errorlevel 1 (
    echo Requesting administrator privileges...
    powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath powershell.exe -Verb RunAs -WorkingDirectory '%~dp0' -ArgumentList '-NoExit','-NoProfile','-ExecutionPolicy','Bypass','-File','\"%SCRIPT%\"','%ARGS%'"
    exit /b 1
)
powershell -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT%" %*
exit /b %ERRORLEVEL%
