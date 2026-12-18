// SPDX-License-Identifier: MIT

package activator

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// helperArgs, in a child test process, is what it hands the served activator.
const helperArgs = "AGENTBELL_TEST_ACTIVATE"

// TestActivateHelper is the child process of TestServe: it calls the activator as Windows'
// notification platform does, from another process, and prints Activate's result.
func TestActivateHelper(t *testing.T) {
	args, ok := os.LookupEnv(helperArgs)
	if !ok {
		t.Skip("only TestServe runs it")
	}
	print("hr=", activate(args), "\n")
}

// activate creates the activator through COM, out of process, and calls Activate with args: the
// HRESULT of the first call that fails, or of Activate.
func activate(args string) uint32 {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		return uint32(hr)
	}
	defer func() { _, _, _ = procCoUninitialize.Call() }()
	var obj *object
	hr, _, _ := ole32.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&CLSID)), 0, clsctxLocalServer,
		uintptr(unsafe.Pointer(&iidActivationCallback)), uintptr(unsafe.Pointer(&obj)))
	if int32(hr) < 0 || obj == nil {
		return uint32(hr)
	}
	defer func() { _, _, _ = syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj))) }()
	appID, _ := windows.UTF16PtrFromString("astro05.AgentBell")
	a, _ := windows.UTF16PtrFromString(args)
	r, _, _ := syscall.SyscallN(obj.vtbl[3], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(appID)),
		uintptr(unsafe.Pointer(a)), 0, 0)
	return uint32(r)
}

// callFromAnotherProcess runs TestActivateHelper with args and gives what it printed.
func callFromAnotherProcess(t *testing.T, args string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestActivateHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), helperArgs+"="+args)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func TestServe(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-41 Windows' activation call, from another process, hands the click's launch arguments to the server", func(t *testing.T) {
		if got := strings.ToUpper(CLSID.String()); got != desktop.ActivatorCLSID {
			t.Fatalf("the served CLSID %s isn't the one notifications register, %s", got, desktop.ActivatorCLSID)
		}
		got := make(chan string, 1)
		stop, err := Serve(func(args string) { got <- args })
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		if _, err := Serve(func(string) {}); !errors.Is(err, ErrServing) {
			t.Errorf("a second Serve: %v; want ErrServing", err)
		}
		const args = "agentbell:go?session=00000000000000ab"
		if out := callFromAnotherProcess(t, args); !strings.Contains(out, "hr=0\n") {
			t.Fatalf("Activate from another process:\n%s", out)
		}
		select {
		case a := <-got:
			if a != args {
				t.Errorf("handed %q; want %q", a, args)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the click never reached the server")
		}
		stop()
		stop() // a second stop is harmless
		// Where AgentBell's notifications have registered the class, COM would start that program
		// now: the check is left out there.
		if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\CLSID\`+desktop.ActivatorCLSID, registry.QUERY_VALUE); err == nil {
			_ = k.Close()
		} else if out := callFromAnotherProcess(t, args); strings.Contains(out, "hr=0\n") {
			t.Errorf("Activate after stop still succeeded:\n%s", out)
		}
		again, err := Serve(func(string) {})
		if err != nil {
			t.Fatalf("Serve after stop: %v", err)
		}
		again()
	})
}
