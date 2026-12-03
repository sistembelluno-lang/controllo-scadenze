@echo off
setlocal
rem Crea sul desktop di questo PC il collegamento al programma che si trova sul server
set "EXE=%~dp0ControlloScadenze.exe"
powershell -NoProfile -ExecutionPolicy Bypass -Command "$s=(New-Object -ComObject WScript.Shell).CreateShortcut([Environment]::GetFolderPath('Desktop')+'\Controllo Scadenze.lnk'); $s.TargetPath=$env:EXE; $s.WorkingDirectory=(Split-Path $env:EXE); $s.Description='CONTROLLO_SISTEM - Gestione scadenze'; $s.Save()"
echo.
echo Collegamento "Controllo Scadenze" creato sul desktop.
echo Programma: %EXE%
echo.
pause
