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
// find a tab of Windows Terminal by its name and select it (D21).

var (
	ole32DLL             = windows.NewLazySystemDLL("ole32.dll")
	oleaut32DLL          = windows.NewLazySystemDLL("oleaut32.dll")
	procCoInitializeEx   = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance = ole32DLL.NewProc("CoCreateInstance")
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
	controlTypeTabItem   = 50019 // UIA_TabItemControlTypeId
	patternSelectionItem = 10010 // UIA_SelectionItemPatternId
	vtI4                 = 3
)

// The vtable slots used, after IUnknown's QueryInterface, AddRef and Release (0 to 2).
const (
	slotRelease = 2

	slotElementFromHandle       = 6  // IUIAutomation
	slotCreatePropertyCondition = 23 // IUIAutomation

	slotFindAll           = 6  // IUIAutomationElement
	slotGetCurrentPattern = 16 // IUIAutomationElement
	slotCurrentName       = 23 // IUIAutomationElement

	slotLength     = 3 // IUIAutomationElementArray
	slotGetElement = 4 // IUIAutomationElementArray

	slotSelect = 3 // IUIAutomationSelectionItemPattern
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

// variant is a VARIANT holding a VT_I4: 24 bytes on 64-bit Windows, where a VARIANT parameter
// is passed by its address (amd64 and arm64).
type variant struct {
	vt  uint16
	_   [3]uint16
	val int64
	_   int64
}

// selectTabNamed selects the tab called name in the window win. Before each look, for up to a
// second, it calls mark, which gives the tab that name.
func selectTabNamed(win windows.HWND, name string, mark func()) bool {
	found := make(chan bool, 1)
	go func() {
		// COM is set up for this thread only; the thread ends with the goroutine, as it is
		// never unlocked.
		runtime.LockOSThread()
		found <- uiaSelect(win, name, mark)
	}()
	return <-found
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
	var window *comObject
	if auto.call(slotElementFromHandle, uintptr(win), uintptr(unsafe.Pointer(&window))) < 0 || window == nil {
		return false
	}
	defer window.release()
	v := variant{vt: vtI4, val: controlTypeTabItem}
	var isTab *comObject
	if auto.call(slotCreatePropertyCondition, propControlType, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&isTab))) < 0 || isTab == nil {
		return false
	}
	defer isTab.release()

	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		mark() // again each time: the Agent may change its title meanwhile
		time.Sleep(50 * time.Millisecond)
		tab := findNamed(window, isTab, name)
		if tab == nil {
			continue
		}
		defer tab.release()
		var pattern *comObject
		if tab.call(slotGetCurrentPattern, patternSelectionItem, uintptr(unsafe.Pointer(&pattern))) < 0 || pattern == nil {
			return false
		}
		defer pattern.release()
		return pattern.call(slotSelect) >= 0
	}
	return false
}

// findNamed is the first element below window that meets cond and is called name; nil when none.
// The caller releases it.
func findNamed(window, cond *comObject, name string) *comObject {
	var all *comObject
	if window.call(slotFindAll, treeScopeDescendants, uintptr(unsafe.Pointer(cond)), uintptr(unsafe.Pointer(&all))) < 0 || all == nil {
		return nil
	}
	defer all.release()
	var n int32
	if all.call(slotLength, uintptr(unsafe.Pointer(&n))) < 0 {
		return nil
	}
	for i := range n {
		var e *comObject
		if all.call(slotGetElement, uintptr(i), uintptr(unsafe.Pointer(&e))) < 0 || e == nil {
			continue
		}
		var b *uint16
		got := ""
		if e.call(slotCurrentName, uintptr(unsafe.Pointer(&b))) >= 0 && b != nil {
			got = windows.UTF16PtrToString(b)
			_, _, _ = procSysFreeString.Call(uintptr(unsafe.Pointer(b)))
		}
		if got == name {
			return e
		}
		e.release()
	}
	return nil
}
