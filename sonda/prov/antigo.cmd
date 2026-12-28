@echo off
for %%d in (C D E F G H I) do if exist %%d:\autounattend.xml start "" X:\sources\setup.exe /unattend:%%d:\autounattend.xml
