package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"github.com/2xxn/cli-drunkdeer/internal/drunkdeer"
)

// Keep preview scheduling responsive while a keyboard subprocess is running.
type keyboardWrites struct {
	dispatch    func(func())
	run         func([]byte, ...string) error
	device      sync.Mutex
	mu          sync.Mutex
	pending     *time.Timer
	previewDone chan struct{}
}

func newKeyboardWrites(debug bool) *keyboardWrites {
	return &keyboardWrites{dispatch: fyne.Do, run: func(input []byte, args ...string) error {
		return runKeyboardCommand(debug, input, args...)
	}}
}

// Called on the UI thread, before later edits can mutate any shared maps.
func (w *keyboardWrites) start(p *Profile, work func(*Profile) error, done func(error)) {
	w.cancelPending()
	snapshot := *p
	snapshot.ActuationPoints = maps.Clone(p.ActuationPoints)
	snapshot.RapidTriggers = maps.Clone(p.RapidTriggers)
	snapshot.Light.Colors = maps.Clone(p.Light.Colors)
	snapshot.Remap.Default = maps.Clone(p.Remap.Default)
	snapshot.Remap.Fn = maps.Clone(p.Remap.Fn)
	snapshot.Remap.Menu = maps.Clone(p.Remap.Menu)
	go func() {
		err := work(&snapshot)
		w.dispatch(func() { done(err) })
	}()
}

func lightingSnapshot(profile *Profile) ([]byte, error) {
	// Snapshot on the UI thread, before the next edit mutates the color map.
	var light *LightProfile
	if !profile.inheritedLight {
		light = &profile.Light
	}
	return json.Marshal(struct {
		Model string        `json:"model"`
		Turbo bool          `json:"turbo"`
		Light *LightProfile `json:"light,omitempty"`
	}{profile.Model, profile.Turbo, light})
}

func (w *keyboardWrites) syncTurbo(profile *Profile) error {
	w.device.Lock()
	defer w.device.Unlock()
	data, err := lightingSnapshot(profile)
	if err != nil {
		return err
	}
	return w.run(data, "sync-turbo")
}

func (w *keyboardWrites) preview(profile *Profile) {
	w.previewAfter(profile, time.Second)
}

func (w *keyboardWrites) previewAfter(profile *Profile, delay time.Duration) {
	data, err := lightingSnapshot(profile)
	if err != nil {
		log.Printf("Encoding lighting preview: %v", err)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending != nil {
		w.pending.Stop()
	} else {
		w.previewDone = make(chan struct{})
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		w.device.Lock()
		defer w.device.Unlock()

		// Stop cannot cancel a callback already waiting for the device.
		w.mu.Lock()
		if w.pending != timer {
			w.mu.Unlock()
			return
		}
		w.pending = nil
		defer close(w.previewDone)
		w.mu.Unlock()
		if err := w.run(data, "preview-light"); err != nil {
			log.Printf("Error previewing lighting: %v", err)
		}
	})
	w.pending = timer
}

func (w *keyboardWrites) cancelPending() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending != nil {
		w.pending.Stop()
		w.pending = nil
		close(w.previewDone)
	}
}

// A test can hold the device indefinitely. Let any manual lighting preview
// finish on its normal debounce schedule before taking exclusive access.
func (w *keyboardWrites) withTester(ctx context.Context, run func() error) error {
	w.mu.Lock()
	done := w.previewDone
	w.mu.Unlock()
	if done != nil {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
		}
	}
	w.device.Lock()
	defer w.device.Unlock()
	if ctx.Err() != nil {
		return nil
	}
	return run()
}

func (w *keyboardWrites) apply(profile *Profile, dir string) error {
	w.device.Lock()
	defer w.device.Unlock()
	tmpPath := filepath.Join(dir, ".gui-apply.json")
	if err := saveProfile(tmpPath, profile); err != nil {
		return fmt.Errorf("writing temporary profile: %w", err)
	}
	defer os.Remove(tmpPath)
	if err := w.run(nil, "load", tmpPath); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == drunkdeer.ExitStateSaveFailed {
			return fmt.Errorf("Keyboard updated, but .state.json could not be saved. Check profile directory permissions and apply again before using CLI set")
		}
		return fmt.Errorf("Profile not fully applied. Check the terminal for details: %w", err)
	}
	return nil
}
