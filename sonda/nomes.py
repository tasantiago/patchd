# Os nomes em português que a documentação cita, tirados dos textos do próprio sistema.
import plistlib, pathlib, re
quer = re.compile(r'^(Find My Mac|Find My|Activation Lock|Activation Lock Status:?|Transfer or Reset|Erase All Content and Settings(…|\.\.\.)?|Sign Out(…|\.\.\.)?|Apple Account|Turn Off(…|\.\.\.)?|Turn Off Find My.*|Erase Assistant|Saved to iCloud|See All|Show More.*|.*Activation Lock.*)$')
raizes = ['/System/Library/ExtensionKit/Extensions', '/System/Library/PreferencePanes', '/System/Applications/System Settings.app', '/System/Library/CoreServices', '/System/Library/PrivateFrameworks', '/System/Applications/FindMy.app', '/System/Applications/Utilities/System Information.app', '/System/Library/SystemProfiler']
visto = {}
for r in raizes:
    for f in pathlib.Path(r).rglob('*.loctable'):
        try: t = plistlib.loads(f.read_bytes())
        except Exception: continue
        en, pt = t.get('en') or {}, t.get('pt_BR') or t.get('pt') or {}
        for k, v in en.items():
            if isinstance(v, str) and len(v) < 160 and quer.match(v.strip()) and isinstance(pt.get(k), str):
                visto.setdefault((v, pt[k]), []).append(f.parts[-4] if len(f.parts) > 4 else f.name)
for (v, p), onde in sorted(visto.items()): print(' ', v, '=>', p, '|', len(onde), onde[0])
