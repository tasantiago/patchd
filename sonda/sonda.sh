#!/bin/bash
# Sonda temporária dos fatos do macOS sem MDM (décima nona leva): o runtime protegido. Sai antes da PR.
bash sonda/dyld.sh 2>&1
python3 - <<'Y'
import plistlib, pathlib
for r in ['/System/Library/ExtensionKit/Extensions', '/System/Library/PreferencePanes', '/System/Library/CoreServices']:
    for f in pathlib.Path(r).rglob('*.loctable'):
        try: t = plistlib.loads(f.read_bytes())
        except Exception: continue
        en, pt = t.get('en') or {}, t.get('pt_BR') or {}
        for k, v in en.items():
            if isinstance(v, str) and 'Erase All Content' in v and len(v) < 90: print(' ', v, '=>', pt.get(k), '|', f.name)
Y
