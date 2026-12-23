# Os textos em português do próprio macOS, para o guia dizer o nome certo dos botões.
import os, plistlib, re, sys
want = {s.lower() for s in ["Update Now", "Check for Updates", "Check for Updates…", "Your Mac is up to date", "Restart Now", "Upgrade Now", "Software Update", "General", "Privacy & Security",
  "Full Disk Access", "App Management", "Login Items & Extensions", "Login Items", "Allow in the Background", "App Background Activity", "Automatic Updates", "Automatic updates", "Update Tonight", "Restart Tonight", "More Info…", "More info…",
  "Screen Recording", "Screen & System Audio Recording", "Accessibility", "Local Network", "FileVault", "Turn On FileVault", "Turn On…", "Files & Folders", "Automation", "Lock Screen", "Users & Groups", "Security",
  "Install macOS updates", "Download new updates when available", "Install Security Responses and system files", "Other Updates", "Also Available", "Storage", "Battery"]}
roots = ["/System/Library/ExtensionKit/Extensions", "/System/Library/PrivateFrameworks", "/System/Applications/System Settings.app", "/System/Library/PreferencePanes", "/System/Library/CoreServices/Software Update.app"]
def tables():
    for r in roots:
        for d, _, fs in os.walk(r):
            for f in fs:
                if f.endswith(".loctable"): yield os.path.join(d, f)
n = 0; seen = set()
for p in tables():
    n += 1
    try: t = plistlib.load(open(p, "rb"))
    except Exception: continue
    pt = next((t[k] for k in ("pt_BR", "pt-BR", "pt") if isinstance(t.get(k), dict)), None); en = t.get("en")
    if not isinstance(pt, dict) or not isinstance(en, dict): continue
    full = re.search(r"SoftwareUpdateSettings|Software Update\.app", p) is not None
    short = p.replace("/System/Library/", "")
    for k, v in en.items():
        if not isinstance(v, str) or not isinstance(pt.get(k), str): continue
        if full or v.lower() in want:
            line = f"{v!r} => {pt[k]!r}"
            if line in seen: continue
            seen.add(line); print(f"[{short.split('/')[1] if '/' in short else short}] {line}"[:400])
print("tabelas lidas:", n)
