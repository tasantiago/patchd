# Dentro de um serviço com as proteções do agente: por onde a saída do systemd-run passa com o SELinux ligado.
import os, socket, subprocess, sys, threading, time
R = '/run/patchd-prova'
os.makedirs(R, exist_ok=True)
def diz(nome, r, saida=b'', erro=b''):
    print('FATO %-34s saiu %s | saida %r | erro %r' % (nome, r, saida[:80], erro[-150:]), flush=True)
BASE = ['/usr/bin/systemd-run', '--quiet', '--wait', '--collect', '--property=TimeoutStopSec=5']
CMD = ['--', '/bin/sh', '-c', 'read x; echo "li [$x]"; echo erro >&2; id -Z; exit 3']
def corre(nome, extra, **k):
    try:
        p = subprocess.run(BASE + extra + CMD, timeout=30, **k)
        return p
    except Exception as e:
        diz(nome, 'EXC ' + repr(e))
# 1. canos (como o Go faz)
p = corre('pipe: canos', ['--pipe'], input=b'oi\n', stdout=subprocess.PIPE, stderr=subprocess.PIPE); p and diz('pipe: canos', p.returncode, p.stdout, p.stderr)
# 2. socketpair
def pares(nome, extra):
    a, b = socket.socketpair(); c, d = socket.socketpair()
    q = subprocess.Popen(BASE + extra + CMD, stdin=b, stdout=b, stderr=d); b.close(); d.close()
    a.sendall(b'oi\n'); time.sleep(3); a.setblocking(False); c.setblocking(False)
    try: s = a.recv(4096)
    except BlockingIOError: s = b'(nada)'
    try: e = c.recv(4096)
    except BlockingIOError: e = b'(nada)'
    try: r = q.wait(20)
    except Exception as x: r = repr(x); q.kill()
    diz(nome, r, s, e)
pares('pipe: pares de soquetes', ['--pipe'])
# 3. arquivos em /run
with open(R + '/in', 'wb') as f: f.write(b'oi\n')
p = corre('pipe: arquivos em /run', ['--pipe'], stdin=open(R + '/in', 'rb'), stdout=open(R + '/out', 'wb'), stderr=open(R + '/err', 'wb')); p and diz('pipe: arquivos em /run', p.returncode, open(R + '/out', 'rb').read(), open(R + '/err', 'rb').read())
# 4. sem --pipe, com o systemd abrindo os arquivos
for f in ('o2', 'e2'):
    try: os.unlink(R + '/' + f)
    except OSError: pass
p = corre('propriedade: arquivos', ['--property=StandardInput=file:' + R + '/in', '--property=StandardOutput=file:' + R + '/o2', '--property=StandardError=file:' + R + '/e2'], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
if p:
    le = lambda n: open(R + '/' + n, 'rb').read() if os.path.exists(R + '/' + n) else b'(nao existe)'
    diz('propriedade: arquivos', p.returncode, le('o2'), le('e2') + b' / ' + p.stderr)
# 5. sem --pipe, com o systemd ligando em soquetes nossos
def escuta(n):
    c = R + '/' + n
    try: os.unlink(c)
    except OSError: pass
    s = socket.socket(socket.AF_UNIX); s.bind(c); os.chmod(c, 0o600); s.listen(1); return c, s
def soquetes(nome, extra=()):
    ci, si = escuta('io.sock'); ce, se = escuta('err.sock'); g = {}
    def aceita(k, s):
        s.settimeout(15)
        try:
            c, _ = s.accept(); c.settimeout(15)
            if k == 'io': c.sendall(b'oi\n')
            b = b''
            while True:
                x = c.recv(4096)
                if not x: break
                b += x
            g[k] = b
        except Exception as x: g[k] = repr(x).encode()
    ts = [threading.Thread(target=aceita, args=a) for a in (('io', si), ('err', se))]; [t.start() for t in ts]
    p = corre(nome, ['--property=StandardInput=file:' + ci, '--property=StandardOutput=file:' + ci, '--property=StandardError=file:' + ce, *extra], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    [t.join() for t in ts]
    p and diz(nome, p.returncode, g.get('io', b''), g.get('err', b'') + b' / ' + p.stderr)
soquetes('propriedade: soquetes')
# 6. canos com nome
for n in ('fi', 'fo', 'fe'):
    try: os.unlink(R + '/' + n)
    except OSError: pass
    os.mkfifo(R + '/' + n, 0o600)
fi = os.open(R + '/fi', os.O_RDWR); fo = os.open(R + '/fo', os.O_RDWR | os.O_NONBLOCK); fe = os.open(R + '/fe', os.O_RDWR | os.O_NONBLOCK); os.write(fi, b'oi\n')
p = corre('propriedade: canos com nome', ['--property=StandardInput=file:' + R + '/fi', '--property=StandardOutput=file:' + R + '/fo', '--property=StandardError=file:' + R + '/fe'], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
def tira(fd):
    try: return os.read(fd, 4096)
    except BlockingIOError: return b'(nada)'
p and diz('propriedade: canos com nome', p.returncode, tira(fo), tira(fe) + b' / ' + p.stderr)
