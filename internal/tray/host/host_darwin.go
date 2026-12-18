// SPDX-License-Identifier: MIT

package host

import (
	"context"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// AppKit must run on the process's main thread: the main goroutine is kept on it, and the
// `tray --foreground` command runs on the main goroutine.
func init() { runtime.LockOSThread() }

// New returns the tray of this OS: a status item in the menu bar.
func New() Host { return &macHost{} }

type nsSize struct{ Width, Height float64 }

// macHost is the status item. There is one per process: the target's methods find it through
// current.
type macHost struct {
	mu    sync.Mutex
	look  Look
	ev    Events
	dirty bool

	item, menu, target objc.ID
}

var current *macHost

// The selectors used here.
var (
	selAlloc        = objc.RegisterName("alloc")
	selNew          = objc.RegisterName("new")
	selRelease      = objc.RegisterName("release")
	selShared       = objc.RegisterName("sharedApplication")
	selPolicy       = objc.RegisterName("setActivationPolicy:")
	selFinish       = objc.RegisterName("finishLaunching")
	selNextEvent    = objc.RegisterName("nextEventMatchingMask:untilDate:inMode:dequeue:")
	selSendEvent    = objc.RegisterName("sendEvent:")
	selUpdateWins   = objc.RegisterName("updateWindows")
	selDateSince    = objc.RegisterName("dateWithTimeIntervalSinceNow:")
	selSystemBar    = objc.RegisterName("systemStatusBar")
	selStatusItem   = objc.RegisterName("statusItemWithLength:")
	selRemoveItem   = objc.RegisterName("removeStatusItem:")
	selButton       = objc.RegisterName("button")
	selSetImage     = objc.RegisterName("setImage:")
	selSetTitle     = objc.RegisterName("setTitle:")
	selSetToolTip   = objc.RegisterName("setToolTip:")
	selSetMenu      = objc.RegisterName("setMenu:")
	selSetDelegate  = objc.RegisterName("setDelegate:")
	selRemoveAll    = objc.RegisterName("removeAllItems")
	selAddItem      = objc.RegisterName("addItem:")
	selAutoEnable   = objc.RegisterName("setAutoenablesItems:")
	selInitItem     = objc.RegisterName("initWithTitle:action:keyEquivalent:")
	selSeparator    = objc.RegisterName("separatorItem")
	selSetTarget    = objc.RegisterName("setTarget:")
	selSetTag       = objc.RegisterName("setTag:")
	selTag          = objc.RegisterName("tag")
	selSetEnabled   = objc.RegisterName("setEnabled:")
	selSetState     = objc.RegisterName("setState:")
	selSetSubmenu   = objc.RegisterName("setSubmenu:")
	selStringUTF8   = objc.RegisterName("stringWithUTF8String:")
	selInitBitmap   = objc.RegisterName("initWithBitmapDataPlanes:pixelsWide:pixelsHigh:bitsPerSample:samplesPerPixel:hasAlpha:isPlanar:colorSpaceName:bitmapFormat:bytesPerRow:bitsPerPixel:")
	selBitmapData   = objc.RegisterName("bitmapData")
	selInitWithSize = objc.RegisterName("initWithSize:")
	selAddRep       = objc.RegisterName("addRepresentation:")
	selSetTemplate  = objc.RegisterName("setTemplate:")
	selClicked      = objc.RegisterName("agentbellClicked:")
	selWillOpen     = objc.RegisterName("menuWillOpen:")
)

const (
	activationAccessory    = 1          // no Dock icon
	variableLength         = -1.0       // NSVariableStatusItemLength
	anyEvent               = ^uint64(0) // NSEventMaskAny
	pollEvery              = 0.25       // seconds the loop waits for an event
	iconPoints             = 18.0       // the status item's image, in points
	dotPoints              = 14.0       // a Card row's state dot, in points
	bitmapNonpremultiplied = 1 << 1     // NSBitmapFormatAlphaNonpremultiplied
	runLoopMode            = "kCFRunLoopDefaultMode"
)

var (
	appKitOnce sync.Once
	appKitErr  error
	target     objc.Class
)

// loadAppKit loads AppKit and registers the class that receives the menu's clicks.
func loadAppKit() error {
	appKitOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			appKitErr = err
			return
		}
		target, appKitErr = objc.RegisterClass("AgentBellTarget", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
			{Cmd: selClicked, Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
				if h := current; h != nil && h.ev.Clicked != nil {
					id := int(objc.Send[int64](sender, selTag))
					go h.ev.Clicked(id)
				}
			}},
			{Cmd: selWillOpen, Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
				if h := current; h != nil {
					if h.ev.Opening != nil {
						h.ev.Opening()
					}
					h.apply()
				}
			}},
		})
	})
	return appKitErr
}

// nsString is an autoreleased NSString of s.
func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	id := objc.ID(objc.GetClass("NSString")).Send(selStringUTF8, unsafe.Pointer(&b[0]))
	runtime.KeepAlive(b)
	return id
}

func (h *macHost) Show(look Look) {
	h.mu.Lock()
	h.look, h.dirty = look, true
	h.mu.Unlock()
}

func (h *macHost) Run(ctx context.Context, look Look, ev Events, ready func()) error {
	if err := loadAppKit(); err != nil {
		return &Unavailable{Reason: "AppKit can't be loaded: " + err.Error()}
	}
	h.look, h.ev = look, ev
	current = h
	app := objc.ID(objc.GetClass("NSApplication")).Send(selShared)
	if app == 0 {
		return &Unavailable{Reason: "there is no NSApplication"}
	}
	app.Send(selPolicy, int64(activationAccessory))
	app.Send(selFinish)

	bar := objc.ID(objc.GetClass("NSStatusBar")).Send(selSystemBar)
	h.item = bar.Send(selStatusItem, float64(variableLength))
	if h.item == 0 {
		return &Unavailable{Reason: "the menu bar refused the status item"}
	}
	h.target = objc.ID(target).Send(selNew)
	h.menu = objc.ID(objc.GetClass("NSMenu")).Send(selNew)
	h.menu.Send(selAutoEnable, false)
	h.menu.Send(selSetDelegate, h.target)
	h.item.Send(selSetMenu, h.menu)
	h.apply()
	ready()

	mode := nsString(runLoopMode)
	for ctx.Err() == nil {
		until := objc.ID(objc.GetClass("NSDate")).Send(selDateSince, float64(pollEvery))
		if e := app.Send(selNextEvent, anyEvent, until, mode, true); e != 0 {
			app.Send(selSendEvent, e)
		}
		app.Send(selUpdateWins)
		h.mu.Lock()
		dirty := h.dirty
		h.mu.Unlock()
		if dirty {
			h.apply()
		}
	}
	bar.Send(selRemoveItem, h.item)
	return nil
}

// apply shows the current look: the image, the title (the waiting count), the tooltip and the
// menu. It runs on the main thread.
func (h *macHost) apply() {
	h.mu.Lock()
	look := h.look
	h.dirty = false
	h.mu.Unlock()
	button := h.item.Send(selButton)
	if button != 0 {
		if img := nsImage(look.Icon(32), iconPoints); img != 0 {
			button.Send(selSetImage, img)
			img.Send(selRelease)
		}
		button.Send(selSetTitle, nsString(look.Title))
		button.Send(selSetToolTip, nsString(look.Tooltip))
	}
	h.menu.Send(selRemoveAll)
	h.fill(h.menu, look.Menu)
}

// fill adds items to menu.
func (h *macHost) fill(menu objc.ID, items []Item) {
	for _, it := range items {
		if it.Separator {
			menu.Send(selAddItem, objc.ID(objc.GetClass("NSMenuItem")).Send(selSeparator))
			continue
		}
		var action objc.SEL
		if it.ID != 0 && !it.Disabled && len(it.Children) == 0 {
			action = selClicked
		}
		item := objc.ID(objc.GetClass("NSMenuItem")).Send(selAlloc).Send(selInitItem, nsString(it.Label), action, nsString(""))
		item.Send(selSetTarget, h.target)
		item.Send(selSetTag, int64(it.ID))
		item.Send(selSetEnabled, !it.Disabled)
		if it.Checkable && it.Checked {
			item.Send(selSetState, int64(1))
		}
		if it.Image != nil {
			if img := nsImage(it.Image(32), dotPoints); img != 0 {
				item.Send(selSetImage, img)
				img.Send(selRelease)
			}
		}
		if len(it.Children) > 0 {
			sub := objc.ID(objc.GetClass("NSMenu")).Send(selNew)
			sub.Send(selAutoEnable, false)
			h.fill(sub, it.Children)
			item.Send(selSetSubmenu, sub)
			sub.Send(selRelease)
		}
		menu.Send(selAddItem, item)
		item.Send(selRelease)
	}
}

// nsImage is an NSImage of img, points wide (the pixels serve Retina screens); 0 when it
// can't be made. Its one representation is an NSBitmapImageRep holding img's pixels as they are:
// RGBA, 8 bits each, not premultiplied. The caller releases it.
func nsImage(img *image.NRGBA, points float64) objc.ID {
	if img == nil || img.Bounds().Empty() {
		return 0
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	rep := objc.ID(objc.GetClass("NSBitmapImageRep")).Send(selAlloc).Send(selInitBitmap,
		uintptr(0), int64(w), int64(h), int64(8), int64(4), true, false, nsString("NSDeviceRGBColorSpace"),
		uint64(bitmapNonpremultiplied), int64(w*4), int64(32))
	if rep == 0 {
		return 0
	}
	defer rep.Send(selRelease)
	data := objc.Send[unsafe.Pointer](rep, selBitmapData)
	if data == nil {
		return 0
	}
	pixels := unsafe.Slice((*byte)(data), w*h*4)
	for y := range h {
		copy(pixels[y*w*4:(y+1)*w*4], img.Pix[y*img.Stride:])
	}
	out := objc.ID(objc.GetClass("NSImage")).Send(selAlloc).Send(selInitWithSize, nsSize{points, points})
	if out != 0 {
		out.Send(selAddRep, rep)
		out.Send(selSetTemplate, false)
	}
	return out
}
