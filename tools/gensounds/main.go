// SPDX-License-Identifier: MIT

// Command gensounds writes AgentBell's built-in Sounds, chime.wav and bell.wav (SPEC-Alert-001
// §3.1 "Built-in Sounds"). The files are committed and embedded; `go generate ./...` rewrites them.
//
//	go run ./tools/gensounds -o <folder>
//
// The files must be the same bytes on every OS and CPU (SPEC-Alert-001 INV-07). So the arithmetic
// here is only +, −, × and ÷, which IEEE 754 rounds the same everywhere, with every product
// wrapped in float64(…) so the compiler can't fuse it with an addition (arm64 would). math.Sin and
// math.Exp are avoided: their last bit differs between CPUs.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

const (
	sampleRate = 22050
	peak       = 23197 // −3 dBFS of a 16-bit sample
	fadeIn     = 0.005 // seconds, linear
	fadeOut    = 0.020
)

// A note starts a set of partials at a fundamental frequency.
type note struct {
	start       int     // in samples
	fundamental float64 // Hz
}

// A partial is one decaying sine: amplitude · e^(−t/decay) · sin(2π · ratio · fundamental · t).
type partial struct {
	ratio, amplitude, decay float64
}

type sound struct {
	name     string
	samples  int
	notes    []note
	partials []partial
}

// The built-in Sounds. These numbers are the contract of SPEC-Alert-001 §3.1; both are original.
var sounds = []sound{
	{
		name:    "chime",
		samples: sampleRate * 12 / 10, // 1.2 s
		notes:   []note{{0, 880}, {sampleRate * 140 / 1000, 1318.5}},
		partials: []partial{
			{1, 1.0, 0.28},
			{2, 0.25, 0.28},
			{3, 0.08, 0.28},
		},
	},
	{
		name:    "bell",
		samples: sampleRate * 18 / 10, // 1.8 s
		notes:   []note{{0, 659.3}},
		partials: []partial{
			{1, 1.0, 1.0},
			{2.76, 0.45, 0.5},
			{5.40, 0.22, 0.3},
			{8.93, 0.10, 0.18},
		},
	},
}

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("gensounds", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "the folder to write chime.wav and bell.wav into")
	if err := fs.Parse(args); err != nil || *out == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "usage: gensounds -o <folder>")
		return 2
	}
	for _, s := range sounds {
		if err := os.WriteFile(filepath.Join(*out, s.name+".wav"), wav(render(s)), 0o644); err != nil {
			fmt.Fprintf(stderr, "gensounds: %v\n", err)
			return 1
		}
	}
	return 0
}

// render synthesises s: the sum of its partials, faded in and out, scaled so the loudest sample
// is exactly peak.
func render(s sound) []int16 {
	wave := make([]float64, s.samples)
	end := float64(s.samples-1) / sampleRate // the time of the last sample
	loudest := 0.0
	for i := range wave {
		sum := 0.0
		for _, n := range s.notes {
			if i < n.start {
				continue
			}
			t := float64(i-n.start) / sampleRate
			for _, p := range s.partials {
				cycles := float64(float64(p.ratio*n.fundamental) * t)
				v := float64(float64(p.amplitude*expNeg(t/p.decay)) * sin2pi(cycles))
				sum = float64(sum + v)
			}
		}
		t := float64(i) / sampleRate
		if t < fadeIn {
			sum = float64(sum * float64(t/fadeIn))
		}
		if left := float64(end - t); left < fadeOut {
			sum = float64(sum * float64(left/fadeOut))
		}
		wave[i] = sum
		loudest = math.Max(loudest, math.Abs(sum))
	}
	samples := make([]int16, len(wave))
	for i, v := range wave {
		samples[i] = int16(math.RoundToEven(float64(v*peak) / loudest))
	}
	return samples
}

// sin2pi returns sin(2π·x): x is folded into a quarter turn either side of zero, then summed as a
// Taylor series, whose 11 terms are exact to float64 precision there.
func sin2pi(x float64) float64 {
	x -= math.Floor(x)
	switch {
	case x > 0.75:
		x--
	case x > 0.25:
		x = 0.5 - x
	}
	a := float64(2 * math.Pi * x)
	a2 := float64(a * a)
	term, sum := a, a
	for k := 1; k <= 10; k++ {
		term = float64(-term*a2) / float64(2*k*(2*k+1))
		sum = float64(sum + term)
	}
	return sum
}

// expNeg returns e^(−x) for x ≥ 0: the Taylor series of e^(x/1024), squared ten times, inverted.
func expNeg(x float64) float64 {
	y := x / 1024
	term, sum := 1.0, 1.0
	for k := 1; k <= 8; k++ {
		term = float64(term*y) / float64(k)
		sum = float64(sum + term)
	}
	for range 10 {
		sum = float64(sum * sum)
	}
	return 1 / sum
}

// wav wraps samples in a RIFF WAVE file: PCM, 16-bit, mono, with the plain 44-byte header.
func wav(samples []int16) []byte {
	const bytesPerSample = 2
	dataSize := uint32(bytesPerSample * len(samples))
	le := binary.LittleEndian
	b := make([]byte, 0, 44+dataSize)
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, 36+dataSize)
	b = append(b, "WAVE"...)
	b = append(b, "fmt "...)
	b = le.AppendUint32(b, 16)                        // size of the fmt chunk
	b = le.AppendUint16(b, 1)                         // PCM
	b = le.AppendUint16(b, 1)                         // mono
	b = le.AppendUint32(b, sampleRate)                // samples per second
	b = le.AppendUint32(b, sampleRate*bytesPerSample) // bytes per second
	b = le.AppendUint16(b, bytesPerSample)            // block align
	b = le.AppendUint16(b, 8*bytesPerSample)          // bits per sample
	b = append(b, "data"...)
	b = le.AppendUint32(b, dataSize)
	for _, s := range samples {
		b = le.AppendUint16(b, uint16(s))
	}
	return b
}
