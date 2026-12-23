# term.py CONTA: roda o fdesetup changerecovery com a saída num arquivo e o resto num terminal de verdade (pty), e responde às
# perguntas. A senha vem da entrada. Mostra o que apareceu no terminal e o que foi para o arquivo, sem a chave.
import os, pty, re, select, sys, time
conta = sys.argv[1]; senha = sys.stdin.readline().rstrip('\n'); args = sys.argv[2:]
arq = '/private/tmp/sonda/term.out'
f = os.open(arq, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
pid, fd = pty.fork()
if pid == 0:
    os.dup2(f, 1); os.execv(args[0], args)
visto = ''; fim = time.time() + 60; mandou = []
while time.time() < fim:
    r, _, _ = select.select([fd], [], [], 1)
    if r:
        try: b = os.read(fd, 4096)
        except OSError: break
        if not b: break
        visto += b.decode('utf-8', 'replace')
    arqtxt = open(arq, encoding='utf-8', errors='replace').read()
    for onde, txt in (('terminal', visto), ('arquivo', arqtxt)):
        if re.search(r'user name.*:\s*$', txt, re.I | re.S) and 'nome' not in mandou:
            mandou.append('nome'); print('pergunta do nome no', onde); os.write(fd, (conta + '\n').encode())
        elif re.search(r'password.*:\s*$', txt, re.I | re.S) and 'senha' not in mandou and ('nome' in mandou or 'nome' not in txt):
            if 'nome' not in mandou and re.search(r'user name', txt, re.I): continue
            mandou.append('senha'); print('pergunta da senha no', onde); os.write(fd, (senha + '\n').encode())
pid2, st = os.waitpid(pid, os.WNOHANG)
if pid2 == 0: os.kill(pid, 9); print('PRAZO')
limpa = lambda s: re.sub(r'[A-Z0-9]{4}(-[A-Z0-9]{4}){5}', 'CHAVE', s).replace(senha, 'SENHA')
print('estado', st, 'mandou', mandou); print('--- terminal'); print(limpa(visto)); print('--- arquivo'); print(limpa(open(arq, encoding='utf-8', errors='replace').read()))
