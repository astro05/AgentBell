// SPDX-License-Identifier: MIT

package sound

// Resolve returns the Sound that ref names: Chime, Bell, or the path of a WAV file. A file that
// can't be used gives Chime together with an *Error with CodeSoundFile: the caller plays a
// built-in Sound and reports the error (alert plays the Event's default Sound, REQ-Alert-002).
func Resolve(ref string) (Sound, error) {
	if s, ok := BuiltIn(ref); ok {
		return s, nil
	}
	s, err := File(ref)
	if err != nil {
		s, _ = BuiltIn(Chime)
	}
	return s, err
}
