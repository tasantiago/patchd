# Vê a tela pelo Mutter e o gst-launch, e mexe nela pelo RemoteDesktop.
import gi, subprocess, sys, time, os
gi.require_version('Gio','2.0')
from gi.repository import Gio, GLib
bus=Gio.bus_get_sync(Gio.BusType.SESSION,None)
def call(d,p,i,m,args=None,rt=None): return bus.call_sync(d,p,i,m,args,None,0,10000,None)
RD,SC='org.gnome.Mutter.RemoteDesktop','org.gnome.Mutter.ScreenCast'
r=call(RD,'/org/gnome/Mutter/RemoteDesktop',RD,'CreateSession').unpack()[0]
sid=call(RD,r,'org.freedesktop.DBus.Properties','Get',GLib.Variant('(ss)',(RD+'.Session','SessionId'))).unpack()[0]
s=call(SC,'/org/gnome/Mutter/ScreenCast',SC,'CreateSession',GLib.Variant('(a{sv})',({'remote-desktop-session-id':GLib.Variant('s',sid)},))).unpack()[0]
st=call(SC,s,SC+'.Session','RecordMonitor',GLib.Variant('(sa{sv})',('',{'cursor-mode':GLib.Variant('u',1)}))).unpack()[0]
print('sessão',r,s,st)
node=[]
loop=GLib.MainLoop()
bus.signal_subscribe(None,SC+'.Stream','PipeWireStreamAdded',st,None,0,lambda *a:(node.append(a[5].unpack()[0]),loop.quit()))
bus.signal_subscribe(None,RD+'.Session','Closed',r,None,0,lambda *a:print('fechou'))
call(RD,r,RD+'.Session','Start')
GLib.timeout_add_seconds(8,loop.quit); loop.run()
try: print('parâmetros',call(SC,st,'org.freedesktop.DBus.Properties','GetAll',GLib.Variant('(s)',(SC+'.Stream',))).unpack())
except Exception as e: print('sem parâmetros',e)
print('nó',node)
if not node: sys.exit(1)
for nome,fim in (('png',['videoconvert','!','pngenc','snapshot=true','!','filesink','location=/tmp/q.png']),):
    t=time.time(); p=subprocess.run(['gst-launch-1.0','-q','pipewiresrc','path=%d'%node[0],'num-buffers=1','!']+fim,capture_output=True,text=True,timeout=20); print(nome,p.returncode,round(time.time()-t,2),p.stderr[-300:],os.path.getsize('/tmp/q.png') if os.path.exists('/tmp/q.png') else 0)
def rd(m,sig,*a): 
    try: call(RD,r,RD+'.Session',m,GLib.Variant(sig,a)); return 'ok'
    except Exception as e: return str(e)[:160]
print('mover',rd('NotifyPointerMotionAbsolute','(sdd)',st,300.0,200.0),'clique',rd('NotifyPointerButton','(ib)',272,True),rd('NotifyPointerButton','(ib)',272,False),'tecla',rd('NotifyKeyboardKeysym','(ub)',0xffeb,True),rd('NotifyKeyboardKeysym','(ub)',0xffeb,False),'roda',rd('NotifyPointerAxisDiscrete','(ui)',0,1))
