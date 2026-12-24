# Uma janela que conta o que recebe: cliques, rolagem e texto.
import gi, sys
gi.require_version("Gtk", sys.argv[1] if len(sys.argv) > 1 else "3.0")
from gi.repository import Gtk, Gdk
L = open("/tmp/eventos.txt", "w", buffering=1)
if Gtk.get_major_version() == 3:
    w = Gtk.Window(title="Teste da tela")
    w.set_default_size(700, 420)
    cx = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
    e = Gtk.TextView(); e.set_size_request(600, 200)
    b = e.get_buffer()
    b.connect("changed", lambda *_: L.write("texto=" + b.get_text(b.get_start_iter(), b.get_end_iter(), False).replace("\n", "|") + "\n"))
    a = Gtk.EventBox(); a.set_size_request(600, 200); a.add(Gtk.Label(label="área dos cliques"))
    a.add_events(Gdk.EventMask.SCROLL_MASK | Gdk.EventMask.SMOOTH_SCROLL_MASK | Gdk.EventMask.BUTTON_PRESS_MASK)
    a.connect("button-press-event", lambda _w, ev: L.write(f"botao={ev.button} tipo={ev.type.value_nick} raiz={ev.x_root:.0f},{ev.y_root:.0f} aqui={ev.x:.0f},{ev.y:.0f}\n"))
    a.connect("scroll-event", lambda _w, ev: L.write(f"rola={ev.direction.value_nick} {ev.get_scroll_deltas()}\n"))
    w.connect("key-press-event", lambda _w, ev: L.write(f"tecla={Gdk.keyval_name(ev.keyval)} estado={int(ev.state)}\n") and False)
    cx.pack_start(e, True, True, 0); cx.pack_start(a, True, True, 0); w.add(cx); w.connect("destroy", Gtk.main_quit); w.show_all(); w.maximize()
    L.write("pronta\n"); Gtk.main()
