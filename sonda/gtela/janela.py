# Uma janela que conta o que recebe: cliques, rolagem e texto. janela.py [3.0|4.0]
import gi, os, sys
V = sys.argv[1] if len(sys.argv) > 1 else "3.0"
if V == "4.0": os.environ.setdefault("GSK_RENDERER", "cairo")
gi.require_version("Gtk", V)
from gi.repository import Gtk, Gdk
L = open("/tmp/eventos.txt", "w", buffering=1)
def mudou(b): L.write("texto=" + b.get_text(b.get_start_iter(), b.get_end_iter(), False).replace("\n", "|") + "\n")
if V == "3.0":
    w = Gtk.Window(title="Teste da tela")
    w.set_default_size(700, 420)
    cx = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
    e = Gtk.TextView(); e.set_size_request(600, 200)
    e.get_buffer().connect("changed", mudou)
    a = Gtk.EventBox(); a.set_size_request(600, 200); a.add(Gtk.Label(label="área dos cliques"))
    a.add_events(Gdk.EventMask.SCROLL_MASK | Gdk.EventMask.SMOOTH_SCROLL_MASK | Gdk.EventMask.BUTTON_PRESS_MASK)
    a.connect("button-press-event", lambda _w, ev: L.write(f"botao={ev.button} tipo={ev.type.value_nick} raiz={ev.x_root:.0f},{ev.y_root:.0f} aqui={ev.x:.0f},{ev.y:.0f}\n"))
    a.connect("scroll-event", lambda _w, ev: L.write(f"rola={ev.direction.value_nick} {ev.get_scroll_deltas()}\n"))
    w.connect("key-press-event", lambda _w, ev: L.write(f"tecla={Gdk.keyval_name(ev.keyval)} estado={int(ev.state)}\n") and False)
    cx.pack_start(e, True, True, 0); cx.pack_start(a, True, True, 0); w.add(cx); w.connect("destroy", Gtk.main_quit); w.show_all(); w.maximize()
    L.write("pronta\n"); Gtk.main()
else:
    def ativa(app):
        w = Gtk.ApplicationWindow(application=app, title="Teste da tela", default_width=700, default_height=420)
        cx = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, homogeneous=True)
        e = Gtk.TextView(vexpand=True, hexpand=True); e.get_buffer().connect("changed", mudou)
        a = Gtk.Label(label="área dos cliques", vexpand=True, hexpand=True)
        g = Gtk.GestureClick(button=0); g.connect("pressed", lambda g, n, x, y: L.write(f"botao={g.get_current_button()} vez={n} aqui={x:.0f},{y:.0f}\n")); a.add_controller(g)
        s = Gtk.EventControllerScroll(flags=Gtk.EventControllerScrollFlags.BOTH_AXES); s.connect("scroll", lambda c, dx, dy: L.write(f"rola {dx},{dy}\n") and False); a.add_controller(s)
        cx.append(e); cx.append(a); w.set_child(cx); w.maximize(); w.present(); e.grab_focus(); L.write("pronta\n")
    app = Gtk.Application(application_id="local.teste.tela"); app.connect("activate", ativa); app.run()
