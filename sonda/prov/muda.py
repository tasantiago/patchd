# muda.py <raiz|volta|xpe>: três jeitos de a resposta da ficha tomar o lugar da comum, sobre o pacote que o painel gera.
import re,sys
m=sys.argv[1]; K='/tmp/k/'
def le(p): return open(K+p,encoding='utf-8',newline='').read()
def grava(p,s): open(K+p,'w',encoding='utf-8',newline='').write(s)
def troca(p,o,n):
    s=le(p); assert s.count(o)==1,(p,o,s.count(o)); grava(p,s.replace(o,n))
c='call %1\\patchd\\fichas\\%F%\\patchd\\confere.cmd %1\\patchd\\fichas\\%F%\r\n'
a=le('patchd/agente.cmd'); i=a.index('copy /y %P%'); j=a.index('call %P%'); meio=a[i:j]
if m=='raiz':
    s=le('autounattend.xml'); grava('autounattend.xml',s[:s.index('<settings pass="specialize">')].rstrip()+'\r\n</unattend>\r\n')
    troca('patchd/confere.cmd',c,c+'copy /y %1\\patchd\\fichas\\%F%\\autounattend.xml %1\\Unattend.xml >> %1\\patchd\\diario.txt 2>&1\r\n')
    grava('patchd/agente.cmd',a[:i]+a[j:])
elif m=='propria': # a da raiz vira a da ficha, e volta a ser a comum depois
    s=le('autounattend.xml'); s=s[:s.index('<settings pass="specialize">')].rstrip()+'\r\n</unattend>\r\n'; grava('autounattend.xml',s); grava('patchd/comum.xml',s)
    troca('patchd/confere.cmd',c,c+'copy /y %1\\patchd\\fichas\\%F%\\autounattend.xml %1\\autounattend.xml >> %1\\patchd\\diario.txt 2>&1\r\n')
    grava('patchd/agente.cmd',a[:i]+'copy /y %1\\patchd\\comum.xml %1\\autounattend.xml >nul\r\n'+a[j:])
elif m=='volta':
    laco='@echo off\r\n:de_novo\r\ncopy /y %WINDIR%\\Setup\\Scripts\\ficha.xml %WINDIR%\\Panther\\unattend.xml >nul 2>&1\r\n'+meio[meio.index('reg add'):].replace('%NOME%','%1').replace('%C%','HKLM\\SYSTEM\\CurrentControlSet')+'ping -n 2 127.0.0.1 >nul\r\ngoto de_novo\r\n'
    grava('patchd/laco.cmd',laco)
    grava('patchd/agente.cmd',a[:i]+'md %WINDIR%\\Setup\\Scripts 2>nul\r\ncopy /y %P%\\autounattend.xml %WINDIR%\\Setup\\Scripts\\ficha.xml >nul\r\ncopy /y %1\\patchd\\laco.cmd %WINDIR%\\Setup\\Scripts\\laco.cmd >nul\r\nset /p NOME=<%P%\\patchd\\nome.txt\r\nreg add HKLM\\SYSTEM\\Setup /v UnattendFile /d %WINDIR%\\Setup\\Scripts\\ficha.xml /f >nul\r\nstart "" /b cmd /q /c %WINDIR%\\Setup\\Scripts\\laco.cmd %NOME%\r\n'+a[j:])
else:
    troca('patchd/confere.cmd',c,c+'dir /s /b X:\\*attend*.xml X:\\*.panther >> %1\\patchd\\diario.txt 2>&1\r\nfor /f "delims=" %%x in (\'dir /s /b X:\\*attend*.xml\') do copy /y %1\\patchd\\fichas\\%F%\\autounattend.xml "%%x" >> %1\\patchd\\diario.txt 2>&1\r\n')
    grava('patchd/agente.cmd',a[:i]+a[j:])
print(le('patchd/confere.cmd')); print(le('patchd/agente.cmd'))
