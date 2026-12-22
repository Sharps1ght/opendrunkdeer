// Package debuglog mirrors diagnostic output to the profile directory.
package debuglog

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/fatih/color"
)

const ChildEnv = "DRUNKDEER_DEBUG_CHILD"

// Start fresh for each launch, but keep GUI subprocesses in the same log.
func Enable(dir string) {
	// Fatal runtime errors bypass log.SetOutput. Keep earlier crashes across
	// restarts and let the runtime duplicate the handle for its own use.
	crash, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		err = debug.SetCrashOutput(crash, debug.CrashOptions{})
		crash.Close()
	}
	if err != nil {
		log.Printf("Cannot enable crash logging: %v", err)
	}
	path := filepath.Join(dir, "debug.log")
	// Open separately for append: on Windows combining O_TRUNC with
	// O_APPEND can let the parent overwrite data written by its children.
	if os.Getenv(ChildEnv) != "1" {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			log.Printf("Cannot reset debug log %s: %v", path, err)
			return
		}
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		log.Printf("Cannot open debug log %s: %v", path, err)
		return
	}
	// Write the file first: Windows shortcuts may have no console.
	log.SetOutput(io.MultiWriter(file, log.Writer()))
	color.NoColor = true
	color.Output = io.MultiWriter(file, color.Output)
}
