import os,pty,select,time,re,sys
def abre(*a):
    pid,fd=pty.fork()
    if pid==0: os.execvp(a[0],a)
    return pid,fd
def le(fd,ate,t=8):
    b=b""; fim=time.time()+t
    while time.time()<fim:
        r,_,_=select.select([fd],[],[],0.3)
        if r:
            try: b+=os.read(fd,4096)
            except OSError: break
            if re.search(ate,b): break
    return b.decode(errors="replace")
p1,f1=abre("runuser","-u","ana","--","bash","--norc"); time.sleep(.5); os.write(f1,b"echo PID=$$\n"); s=le(f1,rb"PID=\d+\r"); pid=re.search(r"PID=(\d+)",s)[1]
p2,f2=abre("runuser","-u","ana","--","pkttyagent","--process",pid); time.sleep(1)
os.write(f1,b"pkexec /usr/bin/id\n"); s=le(f2,rb"Password: |\(1-\d+\): ")
if "Choose identity" in s:
    n=re.findall(r"(\d+)\.\s+ana\b",s); os.write(f2,(n[0] if n else "1").encode()+b"\n"); s+=le(f2,rb"Password: "); s+="\n[na lista: "+("ana, "+n[0] if n else "ana nao aparece")+"]"
print("agente:",re.sub(r"\x1b\[[0-9;]*m","",s).replace("\r","").strip()[-420:]); os.write(f2,b"Senha-da-ana-42\n"); s=le(f2,rb"COMPLETE|FAILED"); print("resposta:", "COMPLETE" if "COMPLETE" in s else s[-200:]); print("pkexec:",le(f1,rb"uid=0|Not authorized",5).replace("\r","")[-120:])
os.kill(p1,9); os.kill(p2,9)
