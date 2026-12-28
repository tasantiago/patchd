#!/bin/bash
# midia.sh: o que há no boot.wim da mídia oficial: qual setup roda, e qual é o anterior.
. sonda/prov/vmwin.sh; prepara; cd /mnt/vm; baixa_iso "$ISO_PRO"; sudo apt-get install -y -qq wimtools libhivex-bin exiftool >/dev/null 2>&1
mkdir -p iso b; sudo mount -o loop,ro win.iso iso; ls -la iso iso/sources/setup*.exe iso/sources/*.dll 2>/dev/null | head -40 | sed 's/^/FATO midia: /'
wimlib-imagex dir iso/sources/boot.wim 2 | grep -iE '^/setup|^/sources/[^/]*(setup|host|prep)[^/]*$|system32/(tasklist|start|wpeinit|winpeshl|cscript|mshta)[^/]*$' | sed 's/^/FATO boot.wim: /'
wimlib-imagex extract iso/sources/boot.wim 2 /setup.exe /sources/setup.exe /sources/setupprep.exe /sources/setuphost.exe /sources/winsetup.dll /Windows/System32/config/SYSTEM /Windows/System32/winpeshl.ini --dest-dir=b --no-acls --nullglob 2>&1 | tail -2; ls -la b
wimlib-imagex dir iso/sources/boot.wim 2 --path=/sources | wc -l
echo "FATO CmdLine: $(hivexget b/SYSTEM 'Setup' CmdLine)"; hivexget b/SYSTEM Setup | sed 's/^/FATO Setup: /'
for f in b/*.exe b/*.dll; do echo "FATO $f: $(exiftool -s3 -FileVersion -FileDescription -OriginalFileName $f | paste -sd'|')"; done; cat b/winpeshl.ini
mkdir -p b1; wimlib-imagex extract iso/sources/boot.wim 2 /setup.exe --dest-dir=b1 --no-acls; exiftool -s3 -FileVersion -FileDescription -OriginalFileName b1/setup.exe | paste -sd'|' | sed 's/^/FATO setup da raiz: /'
mkdir -p b2; wimlib-imagex extract iso/sources/boot.wim 2 /sources/setup.exe --dest-dir=b2 --no-acls; exiftool -s3 -FileVersion -FileDescription -OriginalFileName b2/setup.exe | paste -sd'|' | sed 's/^/FATO setup de sources: /'
strings -el b1/setup.exe | grep -iE 'setup|sources|\\|unattend|legacy' | head -60 | sed 's/^/FATO texto da raiz: /'
strings -el b2/setup.exe | grep -iE 'setup|sources|\\|unattend|legacy' | head -60 | sed 's/^/FATO texto de sources: /'
