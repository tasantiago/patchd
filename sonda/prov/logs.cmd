@echo off
set U=
for %%d in (C D E F G H I) do if exist %%d:\logs.cmd set U=%%d:
md %U%\diag
md %U%\diag\%1
xcopy /y /s X:\Windows\Panther\*.* %U%\diag\%1\x\
xcopy /y /s /h X:\$WINDOWS.~BT\Sources\Panther\*.* %U%\diag\%1\xbt\
for %%d in (C D E F G) do if exist %%d:\$WINDOWS.~BT\Sources\Panther\setupact.log xcopy /y /s /h %%d:\$WINDOWS.~BT\Sources\Panther\*.log %U%\diag\%1\%%dbt\
for %%d in (C D E F G) do if exist %%d:\Windows\Panther\setupact.log xcopy /y /s /h %%d:\Windows\Panther\*.log %U%\diag\%1\%%dwin\
echo fim > %U%\diag\%1\fim.txt
