# Que maneira de digitar um sinal fora do teclado este GNOME aceita. teclas.py
import time, sys
from gi.repository import Gio, GLib
b = Gio.bus_get_sync(Gio.BusType.SESSION, None); N = "org.gnome.Mutter.RemoteDesktop"
def chama(p, i, m, a=None): return b.call_sync(N, p, i, m, a, None, 0, 5000, None)
s = chama("/org/gnome/Mutter/RemoteDesktop", N, "CreateSession").unpack()[0]; chama(s, N + ".Session", "Start")
def t(k, e): chama(s, N + ".Session", "NotifyKeyboardKeysym", GLib.Variant("(ub)", (k, e)))
def toca(*ks):
    for k in ks: t(k, True)
    for k in reversed(ks): t(k, False)
    time.sleep(0.004)
C, H, ESP = 0xffe3, 0xffe1, 0x20
toca(H); time.sleep(0.3)
def dig(c): return [ord(x) for x in "%x" % ord(c)]
def a(c): toca(C, H, ord("u")); [toca(d) for d in dig(c)]; toca(ESP)
def c_(c):
    t(C, True); t(H, True); toca(ord("u")); [toca(d) for d in dig(c)]; t(H, False); t(C, False); time.sleep(0.004)
def d(c): a(c); time.sleep(0.08)
def f(c): a(c); toca(H)
def g(c): toca(C, H, ord("u")); [toca(x) for x in dig(c)]; time.sleep(0.08); toca(ESP)
def h(c): # solta o Ctrl+Shift só depois do último número, com o Shift solto antes dos números
    t(C, True); t(H, True); toca(ord("u")); t(H, False); [toca(x) for x in dig(c)]; t(C, False); time.sleep(0.004)
def z(c): toca(C, H, ord("u")); [toca(ord(x)) for x in "%06x" % ord(c)]; toca(ESP)
T = "€ ẽ – “x” ≥ 😀 ő ç fim"
def lido():
    l = [x for x in open("/tmp/eventos.txt") if x.startswith("texto=")]; return l[-1][6:].rstrip("\n") if l else ""
for nome, m in (("espaço", a), ("segurando os dois", c_), ("espaço e pausa", d), ("espaço e shift", f), ("pausa antes do espaço", g), ("segurando o ctrl", h), ("com zeros", z)):
    toca(C, ord("a")); time.sleep(0.2); toca(0xffff); time.sleep(0.2)
    for ch in T:
        if ord(ch) < 0x80: toca(ord(ch))
        else: m(ch)
    time.sleep(0.9); r = lido(); print(("IGUAL    " if r == T else "DIFERENTE") + " " + nome + ("" if r == T else ": " + r), flush=True)
    toca(0xff1b); time.sleep(0.1)
