// SPDX-License-Identifier: MIT

package sound

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"time"
)

// The format tags of a fmt chunk that players can play.
const (
	formatPCM        = 1
	formatFloat      = 3
	formatExtensible = 0xFFFE // the real tag is the start of the sub-format field
)

var errNotWAV = errors.New("not a WAV file")

// File reads the header of the WAV file at path and returns it as a Sound. A file that can't be
// read, or isn't RIFF/WAVE with PCM or IEEE-float data, gives an *Error with CodeSoundFile.
func File(path string) (Sound, error) {
	f, err := os.Open(path)
	if err != nil {
		return Sound{}, &Error{Code: CodeSoundFile, Err: err}
	}
	defer f.Close() //nolint:errcheck // read-only: nothing is lost if the close fails
	info, err := f.Stat()
	if err != nil {
		return Sound{}, &Error{Code: CodeSoundFile, Err: err}
	}
	d, err := duration(f, info.Size())
	if err != nil {
		return Sound{}, &Error{Code: CodeSoundFile, Err: err}
	}
	return Sound{Name: path, Path: path, Duration: d}, nil
}

// duration walks the chunks of a RIFF/WAVE file of size bytes up to its data chunk, and returns
// data chunk size ÷ byte rate.
func duration(r io.ReaderAt, size int64) (time.Duration, error) {
	var riff [12]byte
	if _, err := r.ReadAt(riff[:], 0); err != nil || string(riff[0:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return 0, errNotWAV
	}
	le := binary.LittleEndian
	var byteRate uint32
	for offset := int64(len(riff)); ; {
		var header [8]byte
		if _, err := r.ReadAt(header[:], offset); err != nil {
			return 0, errNotWAV // no data chunk
		}
		id, length := string(header[0:4]), int64(le.Uint32(header[4:8]))
		offset += int64(len(header))
		switch id {
		case "fmt ":
			var body [26]byte // the plain 16 bytes, and an extensible fmt up to its real format tag
			n := min(length, int64(len(body)))
			if _, err := r.ReadAt(body[:n], offset); err != nil || n < 16 {
				return 0, errNotWAV
			}
			format := le.Uint16(body[0:2])
			if format == formatExtensible && n == int64(len(body)) {
				format = le.Uint16(body[24:26])
			}
			if format != formatPCM && format != formatFloat {
				return 0, errNotWAV
			}
			byteRate = le.Uint32(body[8:12])
		case "data":
			if byteRate == 0 {
				return 0, errNotWAV
			}
			// A file cut short, or one written as a stream, declares more than it holds.
			length = max(0, min(length, size-offset))
			return time.Duration(length) * time.Second / time.Duration(byteRate), nil
		}
		offset += length + length%2 // chunks are padded to an even size
	}
}
