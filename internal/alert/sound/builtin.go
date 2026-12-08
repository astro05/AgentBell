// SPDX-License-Identifier: MIT

package sound

import (
	"bytes"
	_ "embed" // the built-in Sounds
)

//go:generate go run ../../../tools/gensounds -o .

// The built-in Sounds, written by tools/gensounds (SPEC-Alert-001 §3.1).
var (
	//go:embed chime.wav
	chimeWAV []byte
	//go:embed bell.wav
	bellWAV []byte
)

// The names of the built-in Sounds, as a SoundRef names them.
const (
	Chime = "chime"
	Bell  = "bell"
)

// BuiltIns returns the built-in Sounds, the default one first. Their Path is empty until Cached
// gives them a file.
func BuiltIns() []Sound {
	return []Sound{embedded(Chime, chimeWAV), embedded(Bell, bellWAV)}
}

// BuiltIn returns the built-in Sound called name.
func BuiltIn(name string) (Sound, bool) {
	for _, s := range BuiltIns() {
		if s.Name == name {
			return s, true
		}
	}
	return Sound{}, false
}

func embedded(name string, wav []byte) Sound {
	// The error can't happen: tools/gensounds' test checks that both files are WAVs.
	d, _ := duration(bytes.NewReader(wav), int64(len(wav)))
	return Sound{Name: name, WAV: wav, Duration: d}
}
