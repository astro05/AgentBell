// SPDX-License-Identifier: MIT

// Package activator takes the clicks on AgentBell's Windows notifications straight from Windows
// (SPEC-Tray-001 D24): a COM class that Windows' notification platform calls, through the
// INotificationActivationCallback interface, in the process that registered it. No program is
// started for a click while the Tray runs.
package activator

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// CLSID is the COM class of AgentBell's notification activator; SPEC-Alert-001 registers it as
// the app ID's CustomActivator.
var CLSID = windows.GUID{Data1: 0x50bc79f7, Data2: 0xa2ed, Data3: 0x4168,
	Data4: [8]byte{0xbb, 0xd3, 0xa9, 0x64, 0x6e, 0x65, 0xa7, 0xa3}}

var (
	iidIUnknown      = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIClassFactory = windows.GUID{Data1: 1, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	// INotificationActivationCallback (notificationactivationcallback.h).
	iidActivationCallback = windows.GUID{Data1: 0x53e31837, Data2: 0x6600, Data3: 0x4a81,
		Data4: [8]byte{0x93, 0x95, 0x75, 0xcf, 0xfe, 0x74, 0x6f, 0x94}}

	ole32                     = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx        = ole32.NewProc("CoInitializeEx")
	procCoUninitialize        = ole32.NewProc("CoUninitialize")
	procCoRegisterClassObject = ole32.NewProc("CoRegisterClassObject")
	procCoRevokeClassObject   = ole32.NewProc("CoRevokeClassObject")
)

const (
	coinitMultithreaded = 0
	clsctxLocalServer   = 4
	regclsMultipleUse   = 1

	sOK                 = 0
	eNoInterface        = 0x80004002
	classENoAggregation = 0x80040110
)

// object is a COM object whose only field is its vtable. The two objects are package variables,
// which never move, and live as long as the process: their reference counts are not kept.
type object struct{ vtbl *[5]uintptr }

var (
	factoryVtbl, callbackVtbl [5]uintptr
	factory, callback         object
	callbacksOnce             sync.Once

	mu      sync.Mutex
	handler func(args string) // what a click is handed to; nil while none is served
)

func makeCallbacks() {
	addRef := syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	release := syscall.NewCallback(func(this uintptr) uintptr { return 1 })
	queryInterface := func(iid windows.GUID) uintptr {
		return syscall.NewCallback(func(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
			if ppv == nil {
				return eNoInterface
			}
			if *riid == iidIUnknown || *riid == iid {
				*ppv = this
				return sOK
			}
			*ppv = 0
			return eNoInterface
		})
	}
	factoryVtbl = [5]uintptr{
		queryInterface(iidIClassFactory), addRef, release,
		// CreateInstance(outer, riid, ppv): the one activation callback.
		syscall.NewCallback(func(this, outer uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
			if ppv == nil {
				return eNoInterface
			}
			*ppv = 0
			if outer != 0 {
				return classENoAggregation
			}
			if *riid != iidIUnknown && *riid != iidActivationCallback {
				return eNoInterface
			}
			*ppv = uintptr(unsafe.Pointer(&callback))
			return sOK
		}),
		// LockServer(lock)
		syscall.NewCallback(func(this, lock uintptr) uintptr { return sOK }),
	}
	callbackVtbl = [5]uintptr{
		queryInterface(iidActivationCallback), addRef, release,
		// Activate(appUserModelId, invokedArgs, data, count): the toast's launch arguments.
		syscall.NewCallback(func(this uintptr, appID, args *uint16, data, count uintptr) uintptr {
			s := ""
			if args != nil {
				s = windows.UTF16PtrToString(args)
			}
			mu.Lock()
			h := handler
			mu.Unlock()
			if h != nil {
				go h(s) // Windows waits for Activate to return
			}
			return sOK
		}),
	}
	factory.vtbl, callback.vtbl = &factoryVtbl, &callbackVtbl
}

// ErrServing is Serve's error while another Serve runs in this process.
var ErrServing = errors.New("the notification activator is already served")

// Serve registers the activator with COM and hands each click's launch arguments to h, until
// stop is called. Windows then calls this process, not the program registered for the class,
// for a click on a notification of the app ID whose CustomActivator is CLSID.
func Serve(h func(args string)) (stop func(), err error) {
	mu.Lock()
	if handler != nil {
		mu.Unlock()
		return nil, ErrServing
	}
	handler = h
	mu.Unlock()
	callbacksOnce.Do(makeCallbacks)

	started := make(chan error, 1)
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		// COM is set up for this thread; the class stays registered while it is.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
			started <- syscall.Errno(hr)
			return
		}
		defer func() { _, _, _ = procCoUninitialize.Call() }()
		var cookie uint32
		hr, _, _ := procCoRegisterClassObject.Call(uintptr(unsafe.Pointer(&CLSID)), uintptr(unsafe.Pointer(&factory)),
			clsctxLocalServer, regclsMultipleUse, uintptr(unsafe.Pointer(&cookie)))
		if int32(hr) < 0 {
			started <- syscall.Errno(hr)
			return
		}
		started <- nil
		<-quit
		_, _, _ = procCoRevokeClassObject.Call(uintptr(cookie))
	}()
	if err := <-started; err != nil {
		mu.Lock()
		handler = nil
		mu.Unlock()
		<-done
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			<-done
			mu.Lock()
			handler = nil
			mu.Unlock()
		})
	}, nil
}
