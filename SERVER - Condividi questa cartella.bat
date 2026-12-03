@echo off
rem ================================================================
rem  CONTROLLO_SISTEM - DA ESEGUIRE SOLO SUL SERVER
rem  Condivide in rete questa cartella con il nome "ControlloScadenze"
rem ================================================================
net session >nul 2>&1
if errorlevel 1 (
  echo Richiesta dei permessi di amministratore...
  powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup_server.ps1"
echo.
pause
