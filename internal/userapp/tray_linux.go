package userapp

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// O ícone do Linux: um StatusNotifierItem (a especificação do freedesktop que o KDE, o XFCE, o
// Cinnamon e o Ubuntu mostram; no GNOME puro, com a extensão AppIndicator) no barramento D-Bus
// da sessão, com o menu pelo com.canonical.dbusmenu. Clique abre a página; o menu tem "Abrir"
// e "Fechar este ícone", como no Windows. Os avisos vão para org.freedesktop.Notifications, e
// o clique no aviso abre a aba dele. Sem área de notificação (ninguém dono do
// StatusNotifierWatcher), ErrNoTray: a Central segue sem ícone.

const (
	sniWatcher     = "org.kde.StatusNotifierWatcher"
	sniWatcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
	sniIface       = "org.kde.StatusNotifierItem"
	sniPath        = dbus.ObjectPath("/StatusNotifierItem")
	menuIface      = "com.canonical.dbusmenu"
	menuPath       = dbus.ObjectPath("/MenuBar")
	notifyName     = "org.freedesktop.Notifications"
	notifyPath     = dbus.ObjectPath("/org/freedesktop/Notifications")
	trayIconName   = "patchd-central" // o ícone que o serviço instala em hicolor
)

// Os itens do menu.
const (
	menuOpen int32 = 1 + iota
	menuSep
	menuQuit
)

// quitGrace: o tempo para a resposta do "Fechar este ícone" sair antes de a conexão fechar.
const quitGrace = 250 * time.Millisecond

// sessionBus: o barramento da sessão (variável para os testes).
var sessionBus = func() (*dbus.Conn, error) { return dbus.ConnectSessionBus() }

type sniTray struct {
	conn   *dbus.Conn
	opts   TrayOptions
	name   string
	props  *prop.Properties
	events chan int32 // os cliques: menuOpen, menuQuit
	mu     sync.Mutex
	tabs   map[uint32]string // o id do aviso → a aba que o clique abre
}

func runTray(ctx context.Context, opts TrayOptions) error {
	conn, err := sessionBus()
	if err != nil {
		return ErrNoTray
	}
	defer conn.Close()
	if !sniHostReady(conn) {
		return ErrNoTray
	}
	t := &sniTray{conn: conn, opts: opts, events: make(chan int32, 4), tabs: map[uint32]string{},
		name: fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())}
	if err := t.export(); err != nil {
		return fmt.Errorf("ícone: %w", err)
	}
	sig := make(chan *dbus.Signal, 16)
	conn.Signal(sig)
	_ = conn.AddMatchSignal(dbus.WithMatchInterface(notifyName), dbus.WithMatchMember("ActionInvoked"))
	_ = conn.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, sniWatcher))
	if err := t.register(); err != nil {
		return ErrNoTray
	}
	return t.loop(ctx, sig)
}

// sniHostReady: há um observador de ícones e alguém mostrando os ícones.
func sniHostReady(conn *dbus.Conn) bool {
	var owner string
	if err := conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, sniWatcher).Store(&owner); err != nil || owner == "" {
		return false
	}
	v, err := conn.Object(sniWatcher, sniWatcherPath).GetProperty(sniWatcher + ".IsStatusNotifierHostRegistered")
	if err != nil {
		return true // observador sem a propriedade: tenta assim mesmo
	}
	b, ok := v.Value().(bool)
	return !ok || b
}

func (t *sniTray) register() error {
	return t.conn.Object(sniWatcher, sniWatcherPath).Call(sniWatcher+".RegisterStatusNotifierItem", 0, t.name).Err
}

func (t *sniTray) title() string {
	if t.opts.Tooltip != "" {
		return t.opts.Tooltip
	}
	return Title
}

// pixmap: um ícone ARGB32 (largura, altura, bytes em ordem de rede).
type pixmap struct {
	W, H int32
	Data []byte
}

type toolTip struct {
	IconName    string
	IconPixmap  []pixmap
	Title, Text string
}

func (t *sniTray) export() error {
	if reply, err := t.conn.RequestName(t.name, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("o nome %s no barramento: %v", t.name, err)
	}
	icons := shieldPixmaps()
	props, err := prop.Export(t.conn, sniPath, prop.Map{
		sniIface: {
			"Category":          {Value: "ApplicationStatus", Emit: prop.EmitFalse},
			"Id":                {Value: "patchd-central", Emit: prop.EmitFalse},
			"Title":             {Value: t.title(), Emit: prop.EmitTrue},
			"Status":            {Value: "Active", Emit: prop.EmitTrue},
			"WindowId":          {Value: int32(0), Emit: prop.EmitFalse},
			"IconName":          {Value: trayIconName, Emit: prop.EmitFalse},
			"IconPixmap":        {Value: icons, Emit: prop.EmitFalse},
			"OverlayIconName":   {Value: "", Emit: prop.EmitFalse},
			"AttentionIconName": {Value: "", Emit: prop.EmitFalse},
			"ToolTip":           {Value: toolTip{IconName: trayIconName, IconPixmap: icons, Title: t.title()}, Emit: prop.EmitTrue},
			"ItemIsMenu":        {Value: false, Emit: prop.EmitFalse},
			"Menu":              {Value: menuPath, Emit: prop.EmitFalse},
		},
	})
	if err != nil {
		return err
	}
	t.props = props
	if err := t.conn.Export(sniItem{t}, sniPath, sniIface); err != nil {
		return err
	}
	if _, err := prop.Export(t.conn, menuPath, prop.Map{menuIface: {
		"Version":       {Value: uint32(3), Emit: prop.EmitFalse},
		"TextDirection": {Value: "ltr", Emit: prop.EmitFalse},
		"Status":        {Value: "normal", Emit: prop.EmitFalse},
		"IconThemePath": {Value: []string{}, Emit: prop.EmitFalse},
	}}); err != nil {
		return err
	}
	if err := t.conn.Export(dbusMenu{t}, menuPath, menuIface); err != nil {
		return err
	}
	if err := t.conn.Export(introspect.Introspectable(sniIntrospect), sniPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return err
	}
	return t.conn.Export(introspect.Introspectable(menuIntrospect), menuPath, "org.freedesktop.DBus.Introspectable")
}

func (t *sniTray) click(id int32) {
	select {
	case t.events <- id:
	default:
	}
}

func (t *sniTray) open(tab string) {
	if t.opts.Open != nil {
		t.opts.Open(tab)
	}
}

func (t *sniTray) loop(ctx context.Context, sig <-chan *dbus.Signal) error {
	notices := t.opts.Notices
	for {
		select {
		case <-ctx.Done():
			return nil
		case id := <-t.events:
			switch id {
			case menuOpen:
				t.open("")
			case menuQuit:
				// A resposta do clique sai pela conexão depois que o método volta: fechar já a
				// deixaria sem resposta para o painel.
				time.Sleep(quitGrace)
				return nil
			}
		case n, ok := <-notices:
			if !ok {
				notices = nil
				continue
			}
			t.notice(ctx, n)
		case s, ok := <-sig:
			if !ok {
				return nil
			}
			t.signal(s)
		}
	}
}

func (t *sniTray) signal(s *dbus.Signal) {
	switch s.Name {
	case notifyName + ".ActionInvoked":
		if len(s.Body) == 2 {
			id, _ := s.Body[0].(uint32)
			t.mu.Lock()
			tab, ok := t.tabs[id]
			delete(t.tabs, id)
			t.mu.Unlock()
			if ok {
				t.open(tab)
			}
		}
	case "org.freedesktop.DBus.NameOwnerChanged":
		// O painel (ou o observador) reiniciou: o ícone se registra de novo.
		if len(s.Body) == 3 {
			if name, _ := s.Body[0].(string); name == sniWatcher {
				if owner, _ := s.Body[2].(string); owner != "" {
					_ = t.register()
				}
			}
		}
	}
}

// notice: o texto do ícone (Shield) e o aviso.
func (t *sniTray) notice(ctx context.Context, n Notice) {
	if n.Tip != "" {
		t.props.SetMust(sniIface, "ToolTip", toolTip{IconName: trayIconName, IconPixmap: shieldPixmaps(), Title: t.title(), Text: n.Tip})
		_ = t.conn.Emit(sniPath, sniIface+".NewToolTip")
	}
	title, text := noticeText(n)
	if text == "" {
		return
	}
	var id uint32
	err := t.conn.Object(notifyName, notifyPath).Call(notifyName+".Notify", 0, Title, uint32(0), trayIconName, title,
		notifyBody(text), []string{"default", "Abrir"}, map[string]dbus.Variant{}, int32(-1)).Store(&id)
	if err != nil {
		desktopNotify(ctx, title, text) // sem servidor de notificações no barramento: o notify-send
		return
	}
	t.mu.Lock()
	t.tabs[id] = n.Tab()
	if len(t.tabs) > 50 { // avisos que ninguém clicou
		for k := range t.tabs {
			if k != id {
				delete(t.tabs, k)
				break
			}
		}
	}
	t.mu.Unlock()
}

// notifyBody: o corpo do aviso aceita marcação em alguns servidores: o texto vai escapado.
func notifyBody(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// sniItem: os métodos do org.kde.StatusNotifierItem.
type sniItem struct{ t *sniTray }

func (i sniItem) Activate(x, y int32) *dbus.Error          { i.t.click(menuOpen); return nil }
func (i sniItem) SecondaryActivate(x, y int32) *dbus.Error { i.t.click(menuOpen); return nil }
func (i sniItem) ContextMenu(x, y int32) *dbus.Error       { return nil }
func (i sniItem) Scroll(delta int32, orientation string) *dbus.Error {
	return nil
}

// O menu (com.canonical.dbusmenu): a árvore com a raiz 0 e os três itens.
type menuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type menuItemProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

type dbusMenu struct{ t *sniTray }

func (m dbusMenu) items() []menuItemProps {
	return []menuItemProps{
		{menuOpen, map[string]dbus.Variant{"label": dbus.MakeVariant("Abrir " + Title), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true)}},
		{menuSep, map[string]dbus.Variant{"type": dbus.MakeVariant("separator"), "visible": dbus.MakeVariant(true)}},
		{menuQuit, map[string]dbus.Variant{"label": dbus.MakeVariant("Fechar este ícone"), "enabled": dbus.MakeVariant(true), "visible": dbus.MakeVariant(true)}},
	}
}

func (m dbusMenu) GetLayout(parent, depth int32, names []string) (uint32, menuLayout, *dbus.Error) {
	root := menuLayout{ID: 0, Props: map[string]dbus.Variant{"children-display": dbus.MakeVariant("submenu")}}
	if parent != 0 {
		for _, it := range m.items() {
			if it.ID == parent {
				return 1, menuLayout{ID: it.ID, Props: it.Props, Children: []dbus.Variant{}}, nil
			}
		}
	}
	for _, it := range m.items() {
		root.Children = append(root.Children, dbus.MakeVariant(menuLayout{ID: it.ID, Props: it.Props, Children: []dbus.Variant{}}))
	}
	return 1, root, nil
}

func (m dbusMenu) GetGroupProperties(ids []int32, names []string) ([]menuItemProps, *dbus.Error) {
	out := []menuItemProps{}
	for _, it := range m.items() {
		if len(ids) == 0 || containsID(ids, it.ID) {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m dbusMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	for _, it := range m.items() {
		if v, ok := it.Props[name]; ok && it.ID == id {
			return v, nil
		}
	}
	return dbus.MakeVariant(""), nil
}

func (m dbusMenu) Event(id int32, eventID string, data dbus.Variant, ts uint32) *dbus.Error {
	if eventID == "clicked" {
		m.t.click(id)
	}
	return nil
}

func (m dbusMenu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		_ = m.Event(e.ID, e.EventID, e.Data, e.Timestamp)
	}
	return []int32{}, nil
}

func (m dbusMenu) AboutToShow(id int32) (bool, *dbus.Error) { return false, nil }

func (m dbusMenu) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}

func containsID(ids []int32, id int32) bool {
	for _, i := range ids {
		if i == id {
			return true
		}
	}
	return false
}

// A introspecção (o GNOME, com a extensão AppIndicator, lê as interfaces por ela).
const sniIntrospect = `<node><interface name="org.kde.StatusNotifierItem">
<method name="Activate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="SecondaryActivate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="ContextMenu"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="Scroll"><arg name="delta" type="i" direction="in"/><arg name="orientation" type="s" direction="in"/></method>
<signal name="NewTitle"/><signal name="NewIcon"/><signal name="NewToolTip"/><signal name="NewStatus"><arg type="s"/></signal>
<property name="Category" type="s" access="read"/><property name="Id" type="s" access="read"/><property name="Title" type="s" access="read"/>
<property name="Status" type="s" access="read"/><property name="WindowId" type="i" access="read"/><property name="IconName" type="s" access="read"/>
<property name="IconPixmap" type="a(iiay)" access="read"/><property name="OverlayIconName" type="s" access="read"/>
<property name="AttentionIconName" type="s" access="read"/><property name="ToolTip" type="(sa(iiay)ss)" access="read"/>
<property name="ItemIsMenu" type="b" access="read"/><property name="Menu" type="o" access="read"/>
</interface>` + introspect.IntrospectDataString + `</node>`

const menuIntrospect = `<node><interface name="com.canonical.dbusmenu">
<method name="GetLayout"><arg type="i" direction="in"/><arg type="i" direction="in"/><arg type="as" direction="in"/><arg type="u" direction="out"/><arg type="(ia{sv}av)" direction="out"/></method>
<method name="GetGroupProperties"><arg type="ai" direction="in"/><arg type="as" direction="in"/><arg type="a(ia{sv})" direction="out"/></method>
<method name="GetProperty"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="out"/></method>
<method name="Event"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="in"/><arg type="u" direction="in"/></method>
<method name="EventGroup"><arg type="a(isvu)" direction="in"/><arg type="ai" direction="out"/></method>
<method name="AboutToShow"><arg type="i" direction="in"/><arg type="b" direction="out"/></method>
<method name="AboutToShowGroup"><arg type="ai" direction="in"/><arg type="ai" direction="out"/><arg type="ai" direction="out"/></method>
<signal name="ItemsPropertiesUpdated"><arg type="a(ia{sv})"/><arg type="a(ias)"/></signal>
<signal name="LayoutUpdated"><arg type="u"/><arg type="i"/></signal>
<property name="Version" type="u" access="read"/><property name="TextDirection" type="s" access="read"/>
<property name="Status" type="s" access="read"/><property name="IconThemePath" type="as" access="read"/>
</interface>` + introspect.IntrospectDataString + `</node>`
