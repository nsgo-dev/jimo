//go:build !ios

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// chooseNative performs an item of the menu bar AppKit shows right now.
func chooseNative(menu, item string) bool {
	done := make(chan bool, 1)
	apple.OnMain(func() {
		sel := objc.RegisterName
		text := func(s string) objc.ID {
			return objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), s+"\x00")
		}
		bar := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication")).Send(sel("mainMenu"))
		sub := bar.Send(sel("itemWithTitle:"), text(menu)).Send(sel("submenu"))
		index := objc.Send[int](sub, sel("indexOfItemWithTitle:"), text(item))
		if sub == 0 || index < 0 {
			done <- false
			return
		}
		sub.Send(sel("performActionForItemAtIndex:"), index)
		done <- true
	})
	select {
	case ok := <-done:
		return ok
	case <-time.After(3 * time.Second):
		return false
	}
}

// Real windows and the real menu bar: switching windows switches what a
// menu choice acts on.
func TestNativeWindowMenus(t *testing.T) {
	if nsgotest.Target() != "macos" || os.Getenv("JIMO_TEST_ACTIVATE") == "" {
		t.Skip("set JIMO_TEST_ACTIVATE=1 for a native test that takes the focus")
	}
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"one.txt", "two.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		path, _ = filepath.EvalSymlinks(path)
		paths = append(paths, path)
	}
	var d *desk
	a := nsgotest.StartApp(t, func(app *core.Scope) {
		d = newDesk(app, dir, nil, nil)
		nsgo.SetMainView(app, func(cx *core.Scope) core.Node { return d.workspace(cx, launchRequest{}).session() })
	}, nsgotest.Size(900, 600), nsgotest.Locale("en"))
	on := func(fn func()) {
		done := make(chan struct{})
		d.cx.Post(func() { fn(); close(done) })
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the app did not respond")
		}
	}
	on(func() { d.openFiles(paths) })
	a.Advance(800 * time.Millisecond)
	var windows []*workspace
	on(func() {
		windows = append(windows, d.windows...)
		for _, w := range windows {
			w.raw += " edited"
			bump(w.content)
		}
	})
	if len(windows) != 2 {
		t.Fatal(len(windows))
	}
	// Only an active app has a main window, as whenever someone is using it.
	apple.OnMain(func() {
		sel := objc.RegisterName
		objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication")).Send(sel("activateIgnoringOtherApps:"), true)
	})
	a.Advance(500 * time.Millisecond)
	for i, w := range windows {
		// Focus the native window only. The desk has to hear it from AppKit.
		on(func() { w.window().Focus() })
		deadline := time.Now().Add(3 * time.Second)
		for active := (*workspace)(nil); active != w; {
			if time.Now().After(deadline) {
				t.Fatal("AppKit's window change did not reach the desk")
			}
			a.Advance(50 * time.Millisecond)
			on(func() { active = d.active.GetUntracked() })
		}
		a.Advance(300 * time.Millisecond)
		if !chooseNative("File", "Save") {
			t.Fatal("the menu bar has no Save")
		}
		a.Advance(500 * time.Millisecond)
		var path string
		on(func() { path = w.file.path })
		if b, _ := os.ReadFile(path); !strings.Contains(string(b), "edited") {
			t.Fatalf("Save missed window %d: %q", i, b)
		}
		if i == 0 {
			var other string
			on(func() { other = windows[1].file.path })
			if b, _ := os.ReadFile(other); strings.Contains(string(b), "edited") {
				t.Fatal("Save reached the background window")
			}
		}
	}
	if !chooseNative("File", "New Window") {
		t.Fatal("no New Window in the menu bar")
	}
	a.Advance(500 * time.Millisecond)
	on(func() {
		if len(d.windows) != 3 {
			t.Error("New Window opened nothing")
		}
	})
}
