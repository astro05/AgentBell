// SPDX-License-Identifier: MIT

package host

import (
	"runtime"
	"slices"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows 11 draws its taskbar in one window (XAML): the app buttons and the Widgets button have
// no window of their own, and the task list's window (MSTaskSwWClass) no longer follows the app
// buttons. UI Automation says where each button is, so the strip keeps off them (D16).

// xamlTaskbarClass is the child of Shell_TrayWnd that holds Windows 11's taskbar.
const xamlTaskbarClass = "Windows.UI.Composition.DesktopWindowContentBridge"

var (
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidCUIAutomation = windows.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201,
		Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation = windows.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a,
		Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
)

const (
	coinitMultithreaded  = 0
	clsctxInprocServer   = 1
	treeScopeDescendants = 4
	propBoundingRect     = 30001 // UIA_BoundingRectanglePropertyId
	propControlType      = 30003 // UIA_ControlTypePropertyId
	controlTypeButton    = 50000 // UIA_ButtonControlTypeId

	// The vtable slots used, after IUnknown's QueryInterface, AddRef and Release (0 to 2).
	slotRelease                 = 2
	slotElementFromHandle       = 6  // IUIAutomation
	slotCreateCacheRequest      = 20 // IUIAutomation
	slotCreatePropertyCondition = 23 // IUIAutomation
	slotAddProperty             = 3  // IUIAutomationCacheRequest
	slotFindAllBuildCache       = 8  // IUIAutomationElement
	slotCachedBoundingRectangle = 75 // IUIAutomationElement
	slotLength                  = 3  // IUIAutomationElementArray
	slotGetElement              = 4  // IUIAutomationElementArray

	// buttonsEvery is how often the buttons are read again. A read takes Explorer some 25 ms
	// (measured on Windows 11, 23 buttons), so not on every placing of the strip.
	buttonsEvery = 1900 * time.Millisecond
)

func (o *comObject) release() {
	if o != nil {
		o.call(slotRelease)
	}
}

// taskbarButtons is where the buttons of a Windows 11 taskbar are, read in the background: UI
// Automation asks Explorer, and the strip, itself in the taskbar's tree, must be free to answer.
type taskbarButtons struct {
	once sync.Once
	ask  chan buttonsAsk

	mu      sync.Mutex
	asked   time.Time
	taskbar uintptr // the taskbar boxes was read for
	boxes   []box
}

// buttonsAsk asks for the buttons of taskbar, which are below its window content (read from
// there, a read takes half the time it takes from the taskbar); tell is the window that gets
// wmStripSync when they are not where they were.
type buttonsAsk struct {
	taskbar, content uintptr
	tell             windows.HWND
}

// get is every button of taskbar as last read, and asks for a new read of them, below its
// window content, once the last is buttonsEvery old. known is false until taskbar was read once; tell then gets wmStripSync, as it
// does whenever a read finds the buttons changed. No buttons with known means they can't be read.
func (t *taskbarButtons) get(taskbar, content uintptr, tell windows.HWND) (buttons []box, known bool) {
	t.once.Do(func() {
		t.ask = make(chan buttonsAsk, 1)
		go t.serve()
	})
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Since(t.asked) >= buttonsEvery {
		select {
		case t.ask <- buttonsAsk{taskbar, content, tell}:
			t.asked = time.Now()
		default: // a read is still under way
		}
	}
	if t.taskbar != taskbar {
		return nil, false
	}
	return t.boxes, true
}

// serve answers every ask, for as long as the Tray runs.
func (t *taskbarButtons) serve() {
	// COM is set up for this thread only.
	runtime.LockOSThread()
	var auto, isButton, cache *comObject
	if hr, _, _ := pCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) >= 0 {
		auto, isButton, cache = buttonReader()
	}
	for a := range t.ask {
		boxes := readButtons(auto, isButton, cache, a.content)
		t.mu.Lock()
		changed := t.taskbar != a.taskbar || !slices.Equal(t.boxes, boxes)
		t.taskbar, t.boxes = a.taskbar, boxes
		t.mu.Unlock()
		if changed {
			_, _, _ = pPostMessage.Call(uintptr(a.tell), wmStripSync, 0, 0)
		}
	}
}

// buttonReader is UI Automation, its condition "is a button" and a request that brings each
// element's rectangle along with the search, so a read is one call to Explorer. All nil when
// Windows has no UI Automation.
func buttonReader() (auto, isButton, cache *comObject) {
	hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&auto)))
	if int32(hr) < 0 || auto == nil {
		return nil, nil, nil
	}
	button := variantI4{vt: vtI4, val: controlTypeButton}
	if auto.call(slotCreatePropertyCondition, propControlType, uintptr(unsafe.Pointer(&button)), uintptr(unsafe.Pointer(&isButton))) < 0 || isButton == nil {
		auto.release()
		return nil, nil, nil
	}
	if auto.call(slotCreateCacheRequest, uintptr(unsafe.Pointer(&cache))) < 0 || cache == nil ||
		cache.call(slotAddProperty, propBoundingRect) < 0 {
		cache.release()
		isButton.release()
		auto.release()
		return nil, nil, nil
	}
	return auto, isButton, cache
}

// readButtons is the rectangle of every button below window that has a size; nil when they can't
// be read.
func readButtons(auto, isButton, cache *comObject, window uintptr) []box {
	if auto == nil {
		return nil
	}
	var root *comObject
	if auto.call(slotElementFromHandle, window, uintptr(unsafe.Pointer(&root))) < 0 || root == nil {
		return nil
	}
	defer root.release()
	var all *comObject
	if root.call(slotFindAllBuildCache, treeScopeDescendants, uintptr(unsafe.Pointer(isButton)),
		uintptr(unsafe.Pointer(cache)), uintptr(unsafe.Pointer(&all))) < 0 || all == nil {
		return nil
	}
	defer all.release()
	var n int32
	if all.call(slotLength, uintptr(unsafe.Pointer(&n))) < 0 {
		return nil
	}
	var boxes []box
	for i := range n {
		var e *comObject
		if all.call(slotGetElement, uintptr(i), uintptr(unsafe.Pointer(&e))) < 0 || e == nil {
			continue
		}
		var r rectW
		if e.call(slotCachedBoundingRectangle, uintptr(unsafe.Pointer(&r))) >= 0 && r.R > r.L && r.B > r.T {
			boxes = append(boxes, r.box())
		}
		e.release()
	}
	return boxes
}
