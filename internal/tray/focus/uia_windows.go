// SPDX-License-Identifier: MIT

package focus

import (
	"runtime"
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
)

const (
	coinitMultithreaded  = 0
	clsctxInprocServer   = 1
	treeScopeDescendants = 4
	propControlType      = 30003 // UIA_ControlTypePropertyId
	propClassName        = 30012 // UIA_ClassNamePropertyId
	controlTypeTabItem   = 50019 // UIA_TabItemControlTypeId
	patternSelectionItem = 10010 // UIA_SelectionItemPatternId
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

	slotElementFromHandle       = 6  // IUIAutomation
	slotCreatePropertyCondition = 23 // IUIAutomation

	slotSetFocus          = 3  // IUIAutomationElement
	slotFindAll           = 6  // IUIAutomationElement
	slotGetCurrentPattern = 16 // IUIAutomationElement
	slotCurrentName       = 23 // IUIAutomationElement
	slotHasKeyboardFocus  = 26 // IUIAutomationElement

	slotLength     = 3 // IUIAutomationElementArray
	slotGetElement = 4 // IUIAutomationElementArray

	slotSelect            = 3 // IUIAutomationSelectionItemPattern
	slotCurrentIsSelected = 6 // IUIAutomationSelectionItemPattern
)

// comObject is a COM interface pointer: its first word is its vtable.
type comObject struct{ vtbl *[32]uintptr }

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
// gives the pane that name. It says whether it found the pane.
func selectPaneNamed(win windows.HWND, name string, mark func()) bool {
	found := make(chan bool, 1)
	go func() {
		// COM is set up for this thread only; the thread ends with the goroutine, as it is
		// never unlocked.
		runtime.LockOSThread()
		found <- uiaSelect(win, name, mark)
	}()
	return <-found
}

// uia is UI Automation on the window of one Windows Terminal, with the two conditions used.
type uia struct {
	window, isTab, isPane *comObject
}

func uiaSelect(win windows.HWND, name string, mark func()) bool {
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		return false
	}
	defer func() { _, _, _ = procCoUninitialize.Call() }()
	var auto *comObject
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&auto)))
	if int32(hr) < 0 || auto == nil {
		return false
	}
	defer auto.release()
	var u uia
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

	// The pane is the active one of its tab, whose name is then the pane's: it shows up within
	// a moment of being marked.
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
		mark() // again each time: the Agent may change its title meanwhile
		time.Sleep(50 * time.Millisecond)
		if u.selectTab(name) {
			return true
		}
	}
	// Otherwise it is behind the active pane of its tab.
	return u.searchTabs(name, mark)
}

// selectTab selects the tab called name: the tab whose active pane is called name.
func (u uia) selectTab(name string) bool {
	tab := findNamed(u.window, u.isTab, name)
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
	tabs := findAll(u.window, u.isTab)
	defer releaseAll(tabs)
	var was *comObject
	for _, t := range tabs {
		if isSelected(t) {
			was = t
			break
		}
	}
	if was != nil && u.searchPanes(name, mark) {
		return true
	}
	for _, t := range tabs {
		if t == was || !selectItem(t) {
			continue
		}
		time.Sleep(100 * time.Millisecond) // for the tab's panes to come into the tree
		if u.searchPanes(name, mark) {
			return true
		}
	}
	if was != nil {
		selectItem(was)
	}
	return false
}

// searchPanes makes each pane of the selected tab its active one in turn, until the tab is
// called name. When none is, the pane that was active is made active again.
func (u uia) searchPanes(name string, mark func()) bool {
	panes := findAll(u.window, u.isPane)
	defer releaseAll(panes)
	if len(panes) < 2 {
		return false // the tab's only pane is its active one, which was looked for already
	}
	var active *comObject
	for _, p := range panes {
		if hasFocus(p) {
			active = p
		}
	}
	for _, p := range panes {
		if p == active || p.call(slotSetFocus) < 0 {
			continue
		}
		for range 3 {
			mark()
			time.Sleep(50 * time.Millisecond)
			if tab := findNamed(u.window, u.isTab, name); tab != nil {
				tab.release()
				return true
			}
		}
	}
	if active != nil {
		active.call(slotSetFocus)
	}
	return false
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
