package gui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/2xxn/cli-drunkdeer/internal/drunkdeer"
)

func TestPreviewDebouncesUntilOneSecondAfterLastEdit(t *testing.T) {
	t.Parallel()
	w := newKeyboardWrites(false)
	defer w.cancelPending()
	got := make(chan []byte, 2)
	w.run = func(data []byte, args ...string) error {
		got <- data
		return nil
	}
	p := defaultProfile("G60")
	p.Light.Colors["A"] = "#000000"
	w.preview(p)
	time.Sleep(250 * time.Millisecond)
	p.Light.Colors["A"] = "#FF0088"
	p.Light.Brightness = 3
	lastEdit := time.Now()
	w.preview(p)
	p.Light.Colors["A"] = "#FFFFFF"
	select {
	case data := <-got:
		if elapsed := time.Since(lastEdit); elapsed < time.Second {
			t.Fatalf("preview sent only %v after last edit", elapsed)
		}
		var config drunkdeer.Config
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		if config.Model != "G60" || config.Light.Colors["A"] != "#FF0088" || config.Light.Brightness != 3 || config.DefaultActuation != 0 {
			t.Fatalf("unexpected preview: %s", data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not start")
	}
}

func TestApplyWaitsForActivePreviewAndCancelsPending(t *testing.T) {
	t.Parallel()
	w := newKeyboardWrites(false)
	started := make(chan string, 3)
	release := make(chan struct{})
	w.run = func(_ []byte, args ...string) error {
		started <- args[0]
		if args[0] == "preview-light" {
			<-release
		}
		return nil
	}
	w.preview(defaultProfile("G60"))
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not start")
	}
	w.preview(defaultProfile("G60"))
	dir := t.TempDir()
	done := make(chan error, 1)
	w.dispatch = func(f func()) { f() }
	w.start(&Profile{}, func(p *Profile) error { return w.apply(p, dir) }, func(err error) { done <- err })
	select {
	case cmd := <-started:
		t.Errorf("%s overlapped active preview", cmd)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("apply did not finish")
	}
	if len(started) != 1 || <-started != "load" {
		t.Fatal("expected only the profile load after the preview")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending != nil {
		t.Fatal("stale preview still scheduled after apply")
	}
}
