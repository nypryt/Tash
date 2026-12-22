@echo off
rem Tash installer wrapper for Windows. Delegates to install.ps1 with the same
rem arguments, for example:
rem   install.cmd -AcceptTerms -SkipTailscale
setlocal
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0install.ps1" %*
exit /b %ERRORLEVEL%
