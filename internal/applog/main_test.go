// SPDX-License-Identifier: MIT

package applog_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/applog"
)

// The test binary doubles as a second AgentBell process writing the log: with writerVar set to a
// state folder, it waits for the file "go" there and then writes writerRecords records.
const (
	writerVar     = "AGENTBELL_TEST_LOG_WRITER"
	writerRecords = 250
)

func TestMain(m *testing.M) {
	if state := os.Getenv(writerVar); state != "" {
		writeRecords(state)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func writeRecords(state string) {
	log := applog.Open(state)
	for range 500 { // at most 10 s for the test to say go
		if _, err := os.Stat(filepath.Join(state, "go")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for n := range writerRecords {
		log.Write(applog.Record{Cmd: "notify", Agent: "writer-" + strconv.Itoa(os.Getpid()), Event: "done", Outcome: "handed-off", DurationMs: int64(n)})
	}
}
