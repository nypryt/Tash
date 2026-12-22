@echo off
setlocal
set "TASH_HOME=%~dp0tash-home"
"%~dp0tash.exe" %*
exit /b %ERRORLEVEL%
