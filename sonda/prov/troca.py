import re,sys
modo=sys.argv[1]; p='/tmp/k/autounattend.xml'; s=open(p,encoding='utf-8',newline='').read(); L='D E F G H I J K L M N O P Q R S T U V W Y Z C'
if modo=='dentro':
    open('/tmp/k/patchd/resposta.xml','w',encoding='utf-8',newline='').write(s)
    i=s.index('<component name="Microsoft-Windows-Setup"'); intl=s[s.index('<component name="Microsoft-Windows-International-Core-WinPE"'):i]
    cab=s[:s.index('<settings pass="windowsPE">')]; abre=s[i:s.index('>',i)+1]
    open(p,'w',encoding='utf-8',newline='').write(cab+'<settings pass="windowsPE">\r\n'+intl+abre+'<RunSynchronous><RunSynchronousCommand wcm:action="add"><Order>1</Order><Path>cmd /q /c for %d in ('+L+') do if exist %d:\\patchd\\escolhe.cmd call %d:\\patchd\\escolhe.cmd %d:</Path></RunSynchronousCommand></RunSynchronous><UserData><AcceptEula>true</AcceptEula><ProductKey><WillShowUI>Never</WillShowUI></ProductKey></UserData></component></settings></unattend>\r\n')
    open('/tmp/k/patchd/escolhe.cmd','w',newline='').write('@echo off\r\necho %date% %time% escolhe >> %1\\patchd\\diario.txt\r\ndir /b X:\\ X:\\sources >> %1\\patchd\\diario.txt\r\nset EU=X:\\sources\\setup.exe\r\nif exist X:\\setup.exe set EU=X:\\setup.exe\r\n%EU% /unattend:%1\\patchd\\resposta.xml\r\necho voltou %errorlevel% >> %1\\patchd\\diario.txt\r\n:fica\r\npause >nul\r\ngoto fica\r\n')
else:
    f=s; open('/tmp/k/patchd/resposta.xml','w',encoding='utf-8',newline='').write(f)
    s=s.replace('<ComputerName>PC-041200</ComputerName>','<ComputerName>PROVISORIO</ComputerName>')
    i=s.index('<settings pass="oobeSystem">'); s=s[:i]+'</unattend>\r\n'; open(p,'w',encoding='utf-8',newline='').write(s)
    a='/tmp/k/patchd/agente.cmd'; t=open(a,newline='').read(); fim='exit /b 0'; assert fim in t; k=t.rindex(fim)
    nome='PC-041200'; c=r'HKLM\SYSTEM\CurrentControlSet'
    t=t[:k]+'\r\n'.join(['dir %WINDIR%\\Panther\\*.xml >> %1\\patchd\\diario.txt','copy /y %1\\patchd\\resposta.xml %WINDIR%\\Panther\\unattend.xml >> %1\\patchd\\diario.txt',
      f'reg add {c}\\Control\\ComputerName\\ComputerName /v ComputerName /d {nome} /f >> %1\\patchd\\diario.txt',f'reg add {c}\\Services\\Tcpip\\Parameters /v "NV Hostname" /d {nome} /f >nul',f'reg add {c}\\Services\\Tcpip\\Parameters /v Hostname /d {nome} /f >nul',''])+t[k:]
    open(a,'w',newline='').write(t)
print(open(p).read())
