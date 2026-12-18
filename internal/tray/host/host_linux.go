// SPDX-License-Identifier: MIT

package host

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// New returns the tray of this OS: a StatusNotifierItem on the session bus.
func New() Host { return &sniHost{connect: sessionBus} }

// The names of the D-Bus interfaces used here.
const (
	watcherName  = "org.kde.StatusNotifierWatcher"
	watcherPath  = "/StatusNotifierWatcher"
	itemIface    = "org.kde.StatusNotifierItem"
	itemPath     = "/StatusNotifierItem"
	menuIface    = "com.canonical.dbusmenu"
	menuPath     = "/MenuBar"
	callWait     = 2 * time.Second
	appIndicator = "On GNOME, install and turn on the extension \"AppIndicator and KStatusNotifierItem Support\", then run: agentbell tray"

	// The Tray's own service of D9.
	TrayName  = "io.github.astro05.AgentBell.Tray"
	TrayPath  = "/io/github/astro05/AgentBell/Tray"
	TrayIface = "io.github.astro05.AgentBell.Tray1"

	notifyName  = "org.freedesktop.Notifications"
	notifyPath  = "/org/freedesktop/Notifications"
	notifyIface = "org.freedesktop.Notifications"
)

// sessionBus opens a private connection to the session bus.
func sessionBus() (*dbus.Conn, error) {
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return nil, err
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// pixmap is one image of the StatusNotifierItem: ARGB32, network byte order.
type pixmap struct {
	W, H int32
	Data []byte
}

// tooltip is the StatusNotifierItem's ToolTip.
type tooltip struct {
	IconName   string
	IconPixmap []pixmap
	Title      string
	Text       string
}

// layout is one node of com.canonical.dbusmenu's GetLayout.
type layout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

// sniHost is the StatusNotifierItem with its dbusmenu.
type sniHost struct {
	connect func() (*dbus.Conn, error)

	mu       sync.Mutex
	conn     *dbus.Conn
	props    *properties
	look     Look
	ev       Events
	revision uint32
	nodes    map[int32]Item // the menu's entries by their dbusmenu id
}

func (h *sniHost) Run(ctx context.Context, look Look, ev Events, ready func()) error {
	conn, err := h.connect()
	if err != nil {
		return &Unavailable{Reason: "there is no D-Bus session bus: " + err.Error(), Hint: appIndicator}
	}
	defer conn.Close() //nolint:errcheck // the Tray is ending
	var owned bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, watcherName).Store(&owned); err != nil || !owned {
		return &Unavailable{Reason: "no StatusNotifierWatcher on the session bus", Hint: appIndicator}
	}
	h.mu.Lock()
	h.conn, h.look, h.ev = conn, look, ev
	h.mu.Unlock()

	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	if reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		return &Unavailable{Reason: "the item's name can't be owned on the session bus"}
	}
	if err := h.export(conn); err != nil {
		return &Unavailable{Reason: err.Error()}
	}
	call, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	if err := conn.Object(watcherName, watcherPath).CallWithContext(call, watcherName+".RegisterStatusNotifierItem", 0, name).Err; err != nil {
		return &Unavailable{Reason: "the StatusNotifierWatcher refused the item: " + err.Error(), Hint: appIndicator}
	}
	ready()
	<-ctx.Done()
	return nil
}

// export puts the item and the menu on the bus. Everything is exported as method tables of
// funcs: godbus's Export (and its prop and introspect packages) find methods by reflection, which
// keeps every exported method of the program in the binary (SPEC-001 INV-08's size).
func (h *sniHost) export(conn *dbus.Conn) error {
	look := h.look
	props, err := exportProperties(conn, itemPath, itemIface, map[string]any{
		"Category":            "ApplicationStatus",
		"Id":                  "agentbell",
		"Title":               "AgentBell",
		"Status":              "Active",
		"WindowId":            int32(0),
		"IconName":            "",
		"IconPixmap":          pixmaps(look),
		"OverlayIconName":     "",
		"OverlayIconPixmap":   []pixmap{},
		"AttentionIconName":   "",
		"AttentionIconPixmap": []pixmap{},
		"AttentionMovieName":  "",
		"ToolTip":             tooltip{Title: look.Tooltip, IconPixmap: []pixmap{}},
		"ItemIsMenu":          true,
		"Menu":                dbus.ObjectPath(menuPath),
	})
	if err != nil {
		return err
	}
	h.props = props
	// Every click opens the menu (D5): the item's own methods do nothing.
	none := func(int32, int32) *dbus.Error { return nil }
	if err := conn.ExportMethodTable(map[string]any{
		"Activate": none, "SecondaryActivate": none, "ContextMenu": none,
		"Scroll": func(int32, string) *dbus.Error { return nil },
	}, itemPath, itemIface); err != nil {
		return err
	}
	if _, err := exportProperties(conn, menuPath, menuIface, map[string]any{
		"Version":       uint32(3),
		"TextDirection": "ltr",
		"Status":        "normal",
		"IconThemePath": []string{},
	}); err != nil {
		return err
	}
	m := menuMethods{h}
	if err := conn.ExportMethodTable(map[string]any{
		"GetLayout": m.GetLayout, "GetGroupProperties": m.GetGroupProperties, "GetProperty": m.GetProperty,
		"Event": m.Event, "EventGroup": m.EventGroup, "AboutToShow": m.AboutToShow, "AboutToShowGroup": m.AboutToShowGroup,
	}, menuPath, menuIface); err != nil {
		return err
	}
	for path, xml := range map[dbus.ObjectPath]string{itemPath: itemXML, menuPath: menuXML} {
		if err := conn.ExportMethodTable(map[string]any{
			"Introspect": func() (string, *dbus.Error) { return xml, nil },
		}, path, "org.freedesktop.DBus.Introspectable"); err != nil {
			return err
		}
	}
	return nil
}

// properties is org.freedesktop.DBus.Properties of one object with one interface, read-only to
// other programs.
type properties struct {
	conn  *dbus.Conn
	path  dbus.ObjectPath
	iface string

	mu     sync.Mutex
	values map[string]dbus.Variant
}

func exportProperties(conn *dbus.Conn, path dbus.ObjectPath, iface string, values map[string]any) (*properties, error) {
	p := &properties{conn: conn, path: path, iface: iface, values: map[string]dbus.Variant{}}
	for name, v := range values {
		p.values[name] = dbus.MakeVariant(v)
	}
	unknown := func(name string) *dbus.Error {
		return dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{"no property " + name})
	}
	err := conn.ExportMethodTable(map[string]any{
		"Get": func(iface, name string) (dbus.Variant, *dbus.Error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			v, ok := p.values[name]
			if iface != p.iface || !ok {
				return dbus.Variant{}, unknown(name)
			}
			return v, nil
		},
		"GetAll": func(iface string) (map[string]dbus.Variant, *dbus.Error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			out := map[string]dbus.Variant{}
			if iface == p.iface {
				for name, v := range p.values {
					out[name] = v
				}
			}
			return out, nil
		},
		"Set": func(_, name string, _ dbus.Variant) *dbus.Error {
			return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name + " is read-only"})
		},
	}, path, "org.freedesktop.DBus.Properties")
	return p, err
}

// set changes a property and tells the bus.
func (p *properties) set(name string, v any) {
	variant := dbus.MakeVariant(v)
	p.mu.Lock()
	p.values[name] = variant
	p.mu.Unlock()
	_ = p.conn.Emit(p.path, "org.freedesktop.DBus.Properties.PropertiesChanged", p.iface,
		map[string]dbus.Variant{name: variant}, []string{})
}

// The introspection data of the item and the menu, for hosts that read it.
const (
	propsXML = `<interface name="org.freedesktop.DBus.Properties">
<method name="Get"><arg name="interface" type="s" direction="in"/><arg name="property" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
<method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="props" type="a{sv}" direction="out"/></method>
<method name="Set"><arg name="interface" type="s" direction="in"/><arg name="property" type="s" direction="in"/><arg name="value" type="v" direction="in"/></method>
<signal name="PropertiesChanged"><arg type="s"/><arg type="a{sv}"/><arg type="as"/></signal>
</interface>
<interface name="org.freedesktop.DBus.Introspectable"><method name="Introspect"><arg name="data" type="s" direction="out"/></method></interface>`
	itemXML = `<node>
<interface name="org.kde.StatusNotifierItem">
<property name="Category" type="s" access="read"/><property name="Id" type="s" access="read"/>
<property name="Title" type="s" access="read"/><property name="Status" type="s" access="read"/>
<property name="WindowId" type="i" access="read"/><property name="IconName" type="s" access="read"/>
<property name="IconPixmap" type="a(iiay)" access="read"/><property name="OverlayIconName" type="s" access="read"/>
<property name="OverlayIconPixmap" type="a(iiay)" access="read"/><property name="AttentionIconName" type="s" access="read"/>
<property name="AttentionIconPixmap" type="a(iiay)" access="read"/><property name="AttentionMovieName" type="s" access="read"/>
<property name="ToolTip" type="(sa(iiay)ss)" access="read"/><property name="ItemIsMenu" type="b" access="read"/>
<property name="Menu" type="o" access="read"/>
<method name="Activate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="SecondaryActivate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="ContextMenu"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="Scroll"><arg name="delta" type="i" direction="in"/><arg name="orientation" type="s" direction="in"/></method>
<signal name="NewIcon"/><signal name="NewToolTip"/><signal name="NewStatus"><arg type="s"/></signal>
</interface>
` + propsXML + `
</node>`
	menuXML = `<node>
<interface name="com.canonical.dbusmenu">
<property name="Version" type="u" access="read"/><property name="TextDirection" type="s" access="read"/>
<property name="Status" type="s" access="read"/><property name="IconThemePath" type="as" access="read"/>
<method name="GetLayout"><arg type="i" direction="in"/><arg type="i" direction="in"/><arg type="as" direction="in"/><arg type="u" direction="out"/><arg type="(ia{sv}av)" direction="out"/></method>
<method name="GetGroupProperties"><arg type="ai" direction="in"/><arg type="as" direction="in"/><arg type="a(ia{sv})" direction="out"/></method>
<method name="GetProperty"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="out"/></method>
<method name="Event"><arg type="i" direction="in"/><arg type="s" direction="in"/><arg type="v" direction="in"/><arg type="u" direction="in"/></method>
<method name="EventGroup"><arg type="a(isvu)" direction="in"/><arg type="ai" direction="out"/></method>
<method name="AboutToShow"><arg type="i" direction="in"/><arg type="b" direction="out"/></method>
<method name="AboutToShowGroup"><arg type="ai" direction="in"/><arg type="ai" direction="out"/><arg type="ai" direction="out"/></method>
<signal name="ItemsPropertiesUpdated"><arg type="a(ia{sv})"/><arg type="a(ias)"/></signal>
<signal name="LayoutUpdated"><arg type="u"/><arg type="i"/></signal>
</interface>
` + propsXML + `
</node>`
)

func (h *sniHost) Show(look Look) {
	h.mu.Lock()
	h.look = look
	h.revision++
	conn, props, revision := h.conn, h.props, h.revision
	h.mu.Unlock()
	if conn == nil || props == nil {
		return
	}
	props.set("IconPixmap", pixmaps(look))
	props.set("ToolTip", tooltip{Title: look.Tooltip, IconPixmap: []pixmap{}})
	_ = conn.Emit(itemPath, itemIface+".NewIcon")
	_ = conn.Emit(itemPath, itemIface+".NewToolTip")
	_ = conn.Emit(menuPath, menuIface+".LayoutUpdated", revision, int32(0))
}

// pixmaps are the icon in the sizes a panel picks from.
func pixmaps(look Look) []pixmap {
	var out []pixmap
	if look.Icon == nil {
		return []pixmap{}
	}
	for _, size := range []int{16, 22, 24, 32} {
		img := look.Icon(size)
		if img == nil {
			continue
		}
		w, hgt := img.Bounds().Dx(), img.Bounds().Dy()
		data := make([]byte, 0, w*hgt*4)
		for y := range hgt {
			for x := range w {
				c := img.NRGBAAt(x, y)
				data = append(data, c.A, c.R, c.G, c.B)
			}
		}
		out = append(out, pixmap{W: int32(w), H: int32(hgt), Data: data})
	}
	return out
}

// menuMethods are com.canonical.dbusmenu's methods.
type menuMethods struct{ h *sniHost }

// firstNode is the first dbusmenu id given to an entry that can't be clicked.
const firstNode = 1 << 24

// tree is the menu as dbusmenu lays it out, with the entries by id.
func (h *sniHost) tree() (layout, map[int32]Item) {
	h.mu.Lock()
	items := h.look.Menu
	h.mu.Unlock()
	nodes := map[int32]Item{}
	next := int32(firstNode)
	var build func(id int32, items []Item) layout
	build = func(id int32, items []Item) layout {
		node := layout{ID: id, Props: map[string]dbus.Variant{}, Children: []dbus.Variant{}}
		if id == 0 {
			node.Props["children-display"] = dbus.MakeVariant("submenu")
		}
		for _, it := range items {
			cid := int32(it.ID)
			if cid == 0 || len(it.Children) > 0 {
				cid = next
				next++
			}
			nodes[cid] = it
			child := build(cid, it.Children)
			child.Props = itemProps(it)
			node.Children = append(node.Children, dbus.MakeVariant(child))
		}
		return node
	}
	return build(0, items), nodes
}

// itemProps are one entry's dbusmenu properties.
func itemProps(it Item) map[string]dbus.Variant {
	if it.Separator {
		return map[string]dbus.Variant{"type": dbus.MakeVariant("separator")}
	}
	p := map[string]dbus.Variant{
		"label":   dbus.MakeVariant(it.Label),
		"enabled": dbus.MakeVariant(!it.Disabled),
		"visible": dbus.MakeVariant(true),
	}
	if it.Checkable {
		p["toggle-type"] = dbus.MakeVariant("checkmark")
		state := int32(0)
		if it.Checked {
			state = 1
		}
		p["toggle-state"] = dbus.MakeVariant(state)
	}
	if len(it.Children) > 0 {
		p["children-display"] = dbus.MakeVariant("submenu")
	}
	return p
}

// find is the node id within l.
func find(l layout, id int32) (layout, bool) {
	if l.ID == id {
		return l, true
	}
	for _, c := range l.Children {
		if child, ok := c.Value().(layout); ok {
			if found, ok := find(child, id); ok {
				return found, true
			}
		}
	}
	return layout{}, false
}

func (m menuMethods) GetLayout(parent int32, depth int32, _ []string) (uint32, layout, *dbus.Error) {
	root, nodes := m.h.tree()
	m.h.mu.Lock()
	m.h.nodes = nodes
	revision := m.h.revision
	m.h.mu.Unlock()
	node, ok := find(root, parent)
	if !ok {
		return revision, layout{ID: parent, Props: map[string]dbus.Variant{}, Children: []dbus.Variant{}}, nil
	}
	if depth == 0 {
		node.Children = []dbus.Variant{}
	}
	return revision, node, nil
}

type idProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

func (m menuMethods) GetGroupProperties(ids []int32, _ []string) ([]idProps, *dbus.Error) {
	root, _ := m.h.tree()
	var out []idProps
	for _, id := range ids {
		if node, ok := find(root, id); ok {
			out = append(out, idProps{ID: id, Props: node.Props})
		}
	}
	return out, nil
}

func (m menuMethods) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	root, _ := m.h.tree()
	if node, ok := find(root, id); ok {
		if v, ok := node.Props[name]; ok {
			return v, nil
		}
	}
	return dbus.MakeVariant(""), nil
}

func (m menuMethods) Event(id int32, event string, _ dbus.Variant, _ uint32) *dbus.Error {
	switch event {
	case "clicked":
		m.h.mu.Lock()
		it, ok := m.h.nodes[id]
		clicked := m.h.ev.Clicked
		m.h.mu.Unlock()
		if ok && it.ID != 0 && !it.Disabled && clicked != nil {
			go clicked(it.ID)
		}
	case "opened":
		if id == 0 && m.h.ev.Opening != nil {
			m.h.ev.Opening()
		}
	}
	return nil
}

type menuEvent struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

func (m menuMethods) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		_ = m.Event(e.ID, e.EventID, e.Data, e.Timestamp)
	}
	return []int32{}, nil
}

func (m menuMethods) AboutToShow(id int32) (bool, *dbus.Error) {
	if id == 0 && m.h.ev.Opening != nil {
		m.h.ev.Opening()
		return true, nil
	}
	return false, nil
}

func (m menuMethods) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	for _, id := range ids {
		if id == 0 && m.h.ev.Opening != nil {
			m.h.ev.Opening()
			return []int32{0}, []int32{}, nil
		}
	}
	return []int32{}, []int32{}, nil
}

// ServeNotifications owns the Tray's D-Bus name and offers ShowNotification (D9). A click on a
// notification's default action calls goTo with its Session key.
func (h *sniHost) ServeNotifications(goTo func(session string)) error {
	h.mu.Lock()
	conn := h.conn
	h.mu.Unlock()
	if conn == nil {
		return fmt.Errorf("the tray isn't on the bus")
	}
	return serveNotifications(conn, goTo)
}

// trayService is the object of D9.
type trayService struct {
	conn *dbus.Conn

	mu       sync.Mutex
	byKey    map[string]uint32 // the last notification id of each replacement key
	sessions map[uint32]string // the Session of each notification id
}

func serveNotifications(conn *dbus.Conn, goTo func(string)) error {
	s := &trayService{conn: conn, byKey: map[string]uint32{}, sessions: map[uint32]string{}}
	if err := conn.ExportMethodTable(map[string]any{"ShowNotification": s.ShowNotification}, TrayPath, TrayIface); err != nil {
		return err
	}
	if err := conn.AddMatchSignal(dbus.WithMatchInterface(notifyIface), dbus.WithMatchMember("ActionInvoked")); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	go func() {
		for sig := range signals {
			if sig.Name != notifyIface+".ActionInvoked" || len(sig.Body) != 2 {
				continue
			}
			id, _ := sig.Body[0].(uint32)
			action, _ := sig.Body[1].(string)
			s.mu.Lock()
			session := s.sessions[id]
			s.mu.Unlock()
			if action == "default" && session != "" {
				go goTo(session)
			}
		}
	}()
	reply, err := conn.RequestName(TrayName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("%s is owned by another process", TrayName)
	}
	return nil
}

// ShowNotification sends a Desktop notification whose click is Go to (D9). ok is false when the
// notification service refused it.
func (s *trayService) ShowNotification(title, body, replacementKey, session string) (bool, *dbus.Error) {
	s.mu.Lock()
	replaces := s.byKey[replacementKey]
	s.mu.Unlock()
	actions := []string{}
	if isSessionKey(session) {
		actions = []string{"default", "Go to"}
	} else {
		session = ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	var id uint32
	err := s.conn.Object(notifyName, notifyPath).CallWithContext(ctx, notifyIface+".Notify", 0,
		"AgentBell", replaces, "", title, body, actions,
		map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(1))}, int32(-1)).Store(&id)
	if err != nil {
		return false, nil
	}
	s.mu.Lock()
	if replacementKey != "" {
		s.byKey[replacementKey] = id
	}
	if session != "" {
		s.sessions[id] = session
	}
	s.mu.Unlock()
	return true, nil
}

// isSessionKey reports whether s is 16 lower-case hex characters.
func isSessionKey(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
