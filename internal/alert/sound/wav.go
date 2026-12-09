// SPDX-License-Identifier: MIT

package sound

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// The format tags of a fmt chunk that players can play.
const (
	formatPCM        = 1
	formatFloat      = 3
	formatExtensible = 0xFFFE // the real tag is the start of the sub-format field
)

// maxFileSize is the largest Sound file AgentBell plays (SPEC-Alert-001 §3.1).
const maxFileSize = 10 << 20

// Why a Sound file can't be used. The texts go into the log and into `test`'s output: they are
// in the user's words, and never hold the file's path.
var (
	errNotFound   = errors.New("file not found")
	errUnreadable = errors.New("the file can't be read")
	errTooLarge   = errors.New("larger than 10 MiB")
	errNotWAV     = errors.New("not a WAV file")
)

// File reads the header of the WAV file at path and returns it as a Sound. A file that is
// missing, can't be read, is larger than 10 MiB, or isn't RIFF/WAVE with PCM or IEEE-float data
// gives an *Error with CodeSoundFile, whose Err says which of these it is.
func File(path string) (Sound, error) {
	reject := func(why error) (Sound, error) { return Sound{}, &Error{Code: CodeSoundFile, Err: why} }
	// Looked at before it is opened: opening a named pipe would wait for its writer.
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return reject(errNotFound)
	case err != nil:
		return reject(errUnreadable)
	case !info.Mode().IsRegular():
		return reject(errNotWAV)
	case info.Size() > maxFileSize:
		return reject(errTooLarge)
	}
	f, err := os.Open(path)
	if err != nil {
		return reject(errUnreadable)
	}
	defer f.Close() //nolint:errcheck // read-only: nothing is lost if the close fails
	// Its size again, of the file that was opened: it may not be the one looked at above.
	if info, err = f.Stat(); err != nil {
		return reject(errUnreadable)
	}
	if info.Size() > maxFileSize {
		return reject(errTooLarge)
	}
	d, err := duration(f, info.Size())
	if err != nil {
		return reject(err)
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
