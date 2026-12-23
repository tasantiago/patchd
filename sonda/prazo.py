#!/usr/bin/env python3
# prazo.py SEGUNDOS comando...: roda com a entrada dada, num grupo próprio, e mata o grupo inteiro no fim do prazo.
import os, signal, subprocess, sys
seg = float(sys.argv[1]); p = subprocess.Popen(sys.argv[2:], stdin=sys.stdin.buffer, start_new_session=True)
try: sys.exit(p.wait(seg))
except subprocess.TimeoutExpired:
    print(f'[PRAZO de {seg:.0f} s: {" ".join(sys.argv[2:4])}]', flush=True); os.killpg(p.pid, signal.SIGKILL); sys.exit(124)
