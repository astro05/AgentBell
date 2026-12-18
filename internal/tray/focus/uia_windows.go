// SPDX-License-Identifier: MIT

package focus

import (
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// UI Automation through its COM interfaces (UIAutomationClient.h), without cgo: just enough to
// find a pane of Windows Terminal by its name, and the tab that holds it, and bring both to the
// front (D21).

var (
	ole32DLL             = windows.NewLazySystemDLL("ole32.dll")
	oleaut32DLL          = windows.NewLazySystemDLL("oleaut32.dll")
	procCoInitializeEx   = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance = ole32DLL.NewProc("CoCreateInstance")
	procSysAllocString   = oleaut32DLL.NewProc("SysAllocString")
	procSysFreeString    = oleaut32DLL.NewProc("SysFreeString")

	clsidCUIAutomation = windows.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201,
		Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation = windows.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a,
		Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	// CUIAutomation8 (Windows 8 and later) offers IUIAutomation2, whose AutoSetFocus is turned
	// off: with it on, UI Automation moves the keyboard focus to a tab before selecting it, which
	// a window in the background answers only after 2 s.
	clsidCUIAutomation8 = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c,
		Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidIUIAutomation2 = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0,
		Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
)

const (
	coinitMultithreaded  = 0
	clsctxInprocServer   = 1
	treeScopeDescendants = 4
	propControlType      = 30003 // UIA_ControlTypePropertyId
	propClassName        = 30012 // UIA_ClassNamePropertyId
	controlTypeTab       = 50018 // UIA_TabControlTypeId
	controlTypeTabItem   = 50019 // UIA_TabItemControlTypeId
	patternSelectionItem = 10010 // UIA_SelectionItemPatternId
	patternText          = 10014 // UIA_TextPatternId
	vtI4                 = 3
	vtBSTR               = 8

	// paneClass is the class of a pane's terminal in Windows Terminal. Its name is not kept up
	// to date with its console's title; the name of its tab is, while it is the tab's active
	// pane. Only the panes of the selected tab are in the tree.
	paneClass = "TermControl"
)

// The vtable slots used, after IUnknown's QueryInterface, AddRef and Release (0 to 2).
const (
	slotRelease = 2

	slotQueryInterface = 0

	slotCompareElements         = 3  // IUIAutomation
	slotElementFromHandle       = 6  // IUIAutomation
	slotCreatePropertyCondition = 23 // IUIAutomation
	slotPutAutoSetFocus         = 59 // IUIAutomation2

	slotSetFocus          = 3  // IUIAutomationElement
	slotFindFirst         = 5  // IUIAutomationElement
	slotFindAll           = 6  // IUIAutomationElement
	slotGetCurrentPattern = 16 // IUIAutomationElement
	slotCurrentName       = 23 // IUIAutomationElement
	slotHasKeyboardFocus  = 26 // IUIAutomationElement

	slotLength     = 3 // IUIAutomationElementArray
	slotGetElement = 4 // IUIAutomationElementArray

	slotGetVisibleRanges = 6  // IUIAutomationTextPattern
	slotRangesLength     = 3  // IUIAutomationTextRangeArray
	slotRangesGetElement = 4  // IUIAutomationTextRangeArray
	slotGetText          = 12 // IUIAutomationTextRange

	slotSelect            = 3 // IUIAutomationSelectionItemPattern
	slotCurrentIsSelected = 6 // IUIAutomationSelectionItemPattern
)

// comObject is a COM interface pointer: its first word is its vtable.
type comObject struct{ vtbl *[64]uintptr }

// call calls the method in slot with the object as its first argument, and returns its HRESULT.
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) int32 {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(r)
}

func (o *comObject) release() {
	if o != nil {
		o.call(slotRelease)
	}
}

// variant is a VARIANT holding a VT_I4 or a VT_BSTR: 24 bytes on 64-bit Windows, where a VARIANT
// parameter is passed by its address (amd64 and arm64).
type variant struct {
	vt  uint16
	_   [3]uint16
	val uintptr
	_   uintptr
}

// selectPaneNamed brings to the front the pane called name in the window win: it selects the
// pane's tab and makes the pane the tab's active one, which may take making each pane active
// in turn. Before each look it calls mark, which
// gives the pane that name. console is what the pane's console shows, by which the pane is
// looked for first. It says whether it found the pane.
func selectPaneNamed(win windows.HWND, name string, console screen, mark func()) bool {
	found := make(chan bool, 1)
	go func() {
		// COM is set up for this thread only; the thread ends with the goroutine, as it is
		// never unlocked.
		runtime.LockOSThread()
		found <- uiaSelect(win, name, console, mark)
	}()
	return <-found
}

// uia is UI Automation on the window of one Windows Terminal, with the two conditions used.
// The tabs are looked for in the tab strip, tabs: in a tenth of the time the whole window takes.
type uia struct {
	auto, window, tabs, isTab, isPane *comObject
	console                           screen // what the Agent's console shows
}

// How long Windows Terminal is given to show a title on a tab, and a tab's panes, before the
// search moves on. Both take 5 to 40 ms; the search looks again as soon as it can. Once a pane
// is made active, its tab's name changes at once to that pane's title: a name other than the
// marker ends the wait early.
const (
	titleWait = 100 * time.Millisecond
	paneWait  = 150 * time.Millisecond
	tabWait   = 200 * time.Millisecond
)

// within looks, by ok, as often as it can until ok says yes or the time is up. Before each
// look it calls mark: the Agent may change its title meanwhile.
func within(d time.Duration, mark func(), ok func() bool) bool {
	for end := time.Now().Add(d); ; {
		mark()
		if ok() {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// newAutomation is UI Automation with AutoSetFocus off where Windows has it; nil when there is
// none. The caller releases it.
func newAutomation() *comObject {
	for _, clsid := range []*windows.GUID{&clsidCUIAutomation8, &clsidCUIAutomation} {
		var auto *comObject
		hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(clsid)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&auto)))
		if int32(hr) < 0 || auto == nil {
			continue
		}
		var auto2 *comObject
		if auto.call(slotQueryInterface, uintptr(unsafe.Pointer(&iidIUIAutomation2)), uintptr(unsafe.Pointer(&auto2))) >= 0 && auto2 != nil {
			auto2.call(slotPutAutoSetFocus, 0)
			auto2.release()
		}
		return auto
	}
	return nil
}

func uiaSelect(win windows.HWND, name string, console screen, mark func()) bool {
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		return false
	}
	defer func() { _, _, _ = procCoUninitialize.Call() }()
	auto := newAutomation()
	if auto == nil {
		return false
	}
	defer auto.release()
	u := uia{auto: auto, console: console}
	if auto.call(slotElementFromHandle, uintptr(win), uintptr(unsafe.Pointer(&u.window))) < 0 || u.window == nil {
		return false
	}
	defer u.window.release()
	tabItem := variant{vt: vtI4, val: controlTypeTabItem}
	if auto.call(slotCreatePropertyCondition, propControlType, uintptr(unsafe.Pointer(&tabItem)), uintptr(unsafe.Pointer(&u.isTab))) < 0 || u.isTab == nil {
		return false
	}
	defer u.isTab.release()
	class, _ := windows.UTF16PtrFromString(paneClass)
	bstr, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(class)))
	if bstr == 0 {
		return false
	}
	defer func() { _, _, _ = procSysFreeString.Call(bstr) }()
	pane := variant{vt: vtBSTR, val: bstr}
	if auto.call(slotCreatePropertyCondition, propClassName, uintptr(unsafe.Pointer(&pane)), uintptr(unsafe.Pointer(&u.isPane))) < 0 || u.isPane == nil {
		return false
	}
	defer u.isPane.release()
	u.tabs = u.window
	tabView := variant{vt: vtI4, val: controlTypeTab}
	var isTabView, strip *comObject
	if auto.call(slotCreatePropertyCondition, propControlType, uintptr(unsafe.Pointer(&tabView)), uintptr(unsafe.Pointer(&isTabView))) >= 0 && isTabView != nil {
		if u.window.call(slotFindFirst, treeScopeDescendants, uintptr(unsafe.Pointer(isTabView)), uintptr(unsafe.Pointer(&strip))) >= 0 && strip != nil {
			u.tabs = strip
			defer strip.release()
		}
		isTabView.release()
	}

	// A pane of the selected tab, behind its active one, that shows exactly what the Agent's
	// console shows is made active at once: no pane is tried, and no wait for a title.
	if u.selectShowing(name, mark) {
		return true
	}
	// The pane is the active one of its tab, whose name is then the pane's: it shows up within
	// a moment of being marked.
	if within(titleWait, mark, func() bool { return u.selectTab(name) }) {
		return true
	}
	// Otherwise it is behind the active pane of its tab.
	return u.searchTabs(name, mark)
}

// tabNamed says whether a tab is called name.
func (u uia) tabNamed(name string) bool {
	tab := findNamed(u.tabs, u.isTab, name)
	tab.release()
	return tab != nil
}

// selectTab selects the tab called name: the tab whose active pane is called name.
func (u uia) selectTab(name string) bool {
	tab := findNamed(u.tabs, u.isTab, name)
	if tab == nil {
		return false
	}
	defer tab.release()
	return selectItem(tab)
}

// searchTabs looks for the pane called name in the tabs, the selected one first: only the
// selected tab's panes can be seen, so each other tab is selected in turn. The tab that was
// selected is selected again when none holds the pane.
func (u uia) searchTabs(name string, mark func()) bool {
	tabs := findAll(u.tabs, u.isTab)
	defer releaseAll(tabs)
	var was *comObject
	for _, t := range tabs {
		if isSelected(t) {
			was = t
			break
		}
	}
	if was != nil && u.searchPanes(was, name, mark) {
		return true
	}
	for _, t := range tabs {
		if t == was {
			continue
		}
		before := u.firstPane()
		if !selectItem(t) {
			before.release()
			continue
		}
		// The tab's panes come into the tree in place of the last tab's.
		within(tabWait, func() {}, func() bool {
			p := u.firstPane()
			defer p.release()
			return p != nil && !u.same(p, before)
		})
		before.release()
		if u.tabNamed(name) || u.searchPanes(t, name, mark) {
			return true
		}
	}
	if was != nil {
		selectItem(was)
	}
	return false
}

// selectShowing makes active the pane of the selected tab that shows exactly what the Agent's
// console shows, when it isn't the active one already, and says whether the tab is then called
// name. A pane made active in vain is made inactive again.
func (u uia) selectShowing(name string, mark func()) bool {
	if u.console.cols == 0 {
		return false
	}
	var tab *comObject
	tabs := findAll(u.tabs, u.isTab)
	defer releaseAll(tabs)
	for _, t := range tabs {
		if isSelected(t) {
			tab = t
			break
		}
	}
	if tab == nil {
		return false
	}
	panes := findAll(u.window, u.isPane)
	defer releaseAll(panes)
	if len(panes) < 2 {
		return false
	}
	var active *comObject
	for _, p := range panes {
		if hasFocus(p) {
			active = p
		}
	}
	if active != nil && screenOf(active).shows(u.console) {
		return false // the active pane: its tab shows the marker
	}
	tried := false
	for _, p := range panes {
		if p == active || !screenOf(p).shows(u.console) {
			continue
		}
		tried = true
		if u.makeActive(tab, p, name, mark) {
			return true
		}
	}
	if tried && active != nil {
		active.call(slotSetFocus)
	}
	return false
}

// searchPanes makes each pane of the selected tab, tab, its active one in turn, until the tab
// is called name: first the panes that show what the Agent's console shows, then the others of
// its size, then the rest (panesFor). When none is, the pane that was active is made active
// again.
func (u uia) searchPanes(tab *comObject, name string, mark func()) bool {
	panes := findAll(u.window, u.isPane)
	defer releaseAll(panes)
	if len(panes) < 2 {
		return false // the tab's only pane is its active one, which was looked for already
	}
	var active *comObject
	screens := make([]screen, len(panes))
	for i, p := range panes {
		if hasFocus(p) {
			active = p
		}
		screens[i] = screenOf(p)
	}
	for _, i := range panesFor(u.console, screens) {
		if panes[i] != active && u.makeActive(tab, panes[i], name, mark) {
			return true
		}
	}
	if active != nil {
		active.call(slotSetFocus)
	}
	return false
}

// makeActive makes p the active pane of the selected tab, tab, and says whether the tab is then
// called name. Windows Terminal renames the tab within a moment; a name other than name, or the
// same name for paneWait, means p isn't the pane.
func (u uia) makeActive(tab, p *comObject, name string, mark func()) bool {
	was := nameOf(tab)
	if was == name {
		return true
	}
	if p.call(slotSetFocus) < 0 {
		return false
	}
	moved := false
	within(paneWait, mark, func() bool {
		moved = nameOf(tab) != was
		return moved
	})
	return moved && nameOf(tab) == name
}

// screenOf is what a pane shows, read through its text pattern; empty when it can't be read.
func screenOf(p *comObject) screen {
	var text *comObject
	if p.call(slotGetCurrentPattern, patternText, uintptr(unsafe.Pointer(&text))) < 0 || text == nil {
		return screen{}
	}
	defer text.release()
	var ranges *comObject
	if text.call(slotGetVisibleRanges, uintptr(unsafe.Pointer(&ranges))) < 0 || ranges == nil {
		return screen{}
	}
	defer ranges.release()
	var n int32
	if ranges.call(slotRangesLength, uintptr(unsafe.Pointer(&n))) < 0 {
		return screen{}
	}
	var all strings.Builder
	for i := range n {
		var r *comObject
		if ranges.call(slotRangesGetElement, uintptr(i), uintptr(unsafe.Pointer(&r))) < 0 || r == nil {
			continue
		}
		var b *uint16
		if r.call(slotGetText, ^uintptr(0), uintptr(unsafe.Pointer(&b))) >= 0 && b != nil {
			all.WriteString(windows.UTF16PtrToString(b))
			_, _, _ = procSysFreeString.Call(uintptr(unsafe.Pointer(b)))
		}
		r.release()
	}
	return screenOfText(all.String())
}

// firstPane is the first pane in the tree; nil when none. The caller releases it.
func (u uia) firstPane() *comObject {
	var p *comObject
	if u.window.call(slotFindFirst, treeScopeDescendants, uintptr(unsafe.Pointer(u.isPane)), uintptr(unsafe.Pointer(&p))) < 0 {
		return nil
	}
	return p
}

// same says whether a and b are the same element; b may be nil.
func (u uia) same(a, b *comObject) bool {
	if b == nil {
		return false
	}
	var eq int32
	return u.auto.call(slotCompareElements, uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(&eq))) >= 0 && eq != 0
}

// selectItem selects a tab.
func selectItem(tab *comObject) bool {
	var pattern *comObject
	if tab.call(slotGetCurrentPattern, patternSelectionItem, uintptr(unsafe.Pointer(&pattern))) < 0 || pattern == nil {
		return false
	}
	defer pattern.release()
	return pattern.call(slotSelect) >= 0
}

// isSelected says whether a tab is the selected one.
func isSelected(tab *comObject) bool {
	var pattern *comObject
	if tab.call(slotGetCurrentPattern, patternSelectionItem, uintptr(unsafe.Pointer(&pattern))) < 0 || pattern == nil {
		return false
	}
	defer pattern.release()
	var b int32
	return pattern.call(slotCurrentIsSelected, uintptr(unsafe.Pointer(&b))) >= 0 && b != 0
}

// hasFocus says whether an element has the keyboard focus within its window.
func hasFocus(e *comObject) bool {
	var b int32
	return e.call(slotHasKeyboardFocus, uintptr(unsafe.Pointer(&b))) >= 0 && b != 0
}

// findNamed is the first element below window that meets cond and is called name; nil when none.
// The caller releases it.
func findNamed(window, cond *comObject, name string) *comObject {
	var found *comObject
	for _, e := range findAll(window, cond) {
		if found == nil && nameOf(e) == name {
			found = e
			continue
		}
		e.release()
	}
	return found
}

func releaseAll(all []*comObject) {
	for _, e := range all {
		e.release()
	}
}

// findAll is every element below window that meets cond, in the tree's order. The caller
// releases them.
func findAll(window, cond *comObject) []*comObject {
	var all *comObject
	if window.call(slotFindAll, treeScopeDescendants, uintptr(unsafe.Pointer(cond)), uintptr(unsafe.Pointer(&all))) < 0 || all == nil {
		return nil
	}
	defer all.release()
	var n int32
	if all.call(slotLength, uintptr(unsafe.Pointer(&n))) < 0 {
		return nil
	}
	var out []*comObject
	for i := range n {
		var e *comObject
		if all.call(slotGetElement, uintptr(i), uintptr(unsafe.Pointer(&e))) >= 0 && e != nil {
			out = append(out, e)
		}
	}
	return out
}

func nameOf(e *comObject) string {
	var b *uint16
	if e.call(slotCurrentName, uintptr(unsafe.Pointer(&b))) < 0 || b == nil {
		return ""
	}
	defer func() { _, _, _ = procSysFreeString.Call(uintptr(unsafe.Pointer(b))) }()
	return windows.UTF16PtrToString(b)
}
