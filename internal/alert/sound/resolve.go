// SPDX-License-Identifier: MIT

package sound

// Resolve returns the Sound that ref names: Chime, Bell, or the path of a WAV file. A file that
// can't be used gives the default built-in Sound together with an *Error with CodeSoundFile:
// the caller plays the one and reports the other.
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
