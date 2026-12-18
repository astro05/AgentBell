// SPDX-License-Identifier: MIT

package sound

import (
	"sync"
	"time"
)

// The names of the Event default Sounds, as a SoundRef names them.
const (
	Chime = "chime"
	Bell  = "bell"
)

// builtIns makes every built-in Sound once, when the first is needed (synth.go).
var builtIns = sync.OnceValue(func() []Sound {
	out := make([]Sound, len(recipes))
	for i, r := range recipes {
		out[i] = Sound{
			Name:     r.name,
			WAV:      wavOf(render(r)),
			Duration: time.Duration(r.samples) * time.Second / sampleRate,
		}
	}
	return out
})

// BuiltIns returns the built-in Sounds, the default one first. Their Path is empty until Cached
// gives them a file.
func BuiltIns() []Sound {
	return append([]Sound(nil), builtIns()...)
}

// Names returns the names of the built-in Sounds, in order.
func Names() []string {
	out := make([]string, len(recipes))
	for i, r := range recipes {
		out[i] = r.name
	}
	return out
}

// BuiltIn returns the built-in Sound called name.
func BuiltIn(name string) (Sound, bool) {
	for _, s := range builtIns() {
		if s.Name == name {
			return s, true
		}
	}
	return Sound{}, false
}
