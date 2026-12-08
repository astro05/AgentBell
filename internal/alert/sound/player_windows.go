// SPDX-License-Identifier: MIT

package sound

import (
	"context"
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/astro05/AgentBell/internal/platform"
)

// The flags of PlaySoundW and MessageBeep that AgentBell uses (mmsystem.h, winuser.h).
const (
	sndSync      = 0x0000     // return when the sound has played
	sndNoDefault = 0x0002     // no system default sound when this one can't play
	sndMemory    = 0x0004     // the sound is a WAV file's bytes
	sndFilename  = 0x00020000 // the sound is a file's path
	mbOK         = 0x0000     // the system's default beep
)

// systemPlayer is Windows' in-process player.
func systemPlayer() Player { return newPlaySound(playSoundW, messageBeep) }

// playSound plays a Sound with winmm's PlaySoundW, and falls back to the system's default beep.
type playSound struct {
	playSoundW  func(memory []byte, file string, flags uint32) bool
	messageBeep func(kind uint32) bool
}

func newPlaySound(playSoundW func(memory []byte, file string, flags uint32) bool, messageBeep func(kind uint32) bool) Player {
	return playSound{playSoundW: playSoundW, messageBeep: messageBeep}
}

func (p playSound) Name() string { return "PlaySound" }

func (p playSound) playsFromMemory() {}

func (p playSound) Play(ctx context.Context, s Sound) error {
	flags := uint32(sndSync | sndNoDefault)
	var memory []byte
	var file string
	if s.WAV != nil {
		flags |= sndMemory
		memory = s.WAV
	} else {
		flags |= sndFilename
		file = s.Path
	}
	played := make(chan bool, 1)
	go func() { played <- p.playSoundW(memory, file, flags) }()
	select {
	case ok := <-played:
		if ok {
			return nil
		}
		if p.messageBeep(mbOK) {
			return ErrBeep
		}
		return errors.New("PlaySoundW and MessageBeep both failed")
	case <-ctx.Done():
		// A SND_SYNC sound can't be interrupted: PlaySoundW(NULL) from another thread waits for
		// it to end (measured on Windows 11). So the call is left behind; the sound ends with
		// the clip, or with this process, whichever comes first.
		return &platform.Error{Code: platform.CodeDeadline, Err: context.Cause(ctx)}
	}
}

var (
	procPlaySoundW  = windows.NewLazySystemDLL("winmm.dll").NewProc("PlaySoundW")
	procMessageBeep = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBeep")
)

// playSoundW calls winmm's PlaySoundW with a WAV file's bytes or a file's path.
func playSoundW(memory []byte, file string, flags uint32) bool {
	if procPlaySoundW.Find() != nil {
		return false
	}
	var sound unsafe.Pointer
	switch {
	case memory != nil:
		sound = unsafe.Pointer(unsafe.SliceData(memory))
	case file != "":
		path, err := windows.UTF16PtrFromString(file)
		if err != nil {
			return false
		}
		sound = unsafe.Pointer(path)
	}
	ok, _, _ := procPlaySoundW.Call(uintptr(sound), 0, uintptr(flags))
	runtime.KeepAlive(memory)
	return ok != 0
}

func messageBeep(kind uint32) bool {
	if procMessageBeep.Find() != nil {
		return false
	}
	ok, _, _ := procMessageBeep.Call(uintptr(kind))
	return ok != 0
}
