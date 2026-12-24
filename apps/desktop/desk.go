package main

import (
	"path/filepath"
	"slices"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

const (
	defaultWidth  core.Points = 1100
	defaultHeight core.Points = 780
	// Opening a large selection should not bury the screen.
	maxOpenWindows = 8
)

var windowLimits = core.WindowConstraints{MinWidth: 800, MinHeight: 480}

// The desk outlives every window. It owns what the process has only one of
// and decides which window a file belongs to.
type desk struct {
	cx       *core.Scope
	dir      string
	disks    *installerActions
	updates  *updateChecks
	language *core.Signal[string]
	// recents counts changes to the stored list.
	recents *core.Signal[int]
	// marks holds the PDF annotation colors, and markStyle counts its changes.
	marks     markSettings
	markStyle *core.Signal[int]
	// active is the window the user is in, which macOS shows the menu of.
	active *core.Signal[*workspace]
	// windows are the open ones, the most recently used last.
	windows []*workspace
	started bool
	// upgradePath is the document whose position a quit already recorded.
	upgradePath string
}

func newDesk(cx *core.Scope, dir string, lookup releaseLookup, disks *installerActions) *desk {
	d := &desk{cx: cx, dir: dir, disks: disks, recents: core.NewSignal(cx, 0), markStyle: core.NewSignal(cx, 0),
		active: core.NewSignalFunc[*workspace](cx, nil, func(a, b *workspace) bool { return a == b })}
	lang, _ := cx.Storage().GetItem(languageKey)
	lang = savedLanguage(lang)
	d.language = core.NewSignal(cx, lang)
	if lang != "" {
		cx.SetLocale(lang)
	}
	d.loadMarkSettings()
	d.updates = newUpdateChecks(cx, lookup)
	if d.updates != nil {
		d.updates.window = func() *core.Scope {
			if w := d.active.GetUntracked(); w != nil {
				return w.cx
			}
			return cx
		}
	}
	return d
}

func (d *desk) add(w *workspace) {
	d.windows = append(d.windows, w)
	d.active.Set(w)
	w.cx.Cleanup(func() { d.remove(w) })
	if d.started {
		return
	}
	d.started = true
	// These belong to the app, so they survive the window that starts them.
	d.cx.Run(func() {
		d.cx.OnOpenFiles(d.openFiles)
		d.cx.OnQuitRequest(d.quitRequested)
		d.cx.OnReopen(func() {
			if w := d.active.GetUntracked(); w != nil {
				w.raise()
			}
		})
		if d.oneMenu() {
			d.cx.Effect(func() {
				if w := d.active.Get(); w != nil {
					desktop.SetApplicationMenu(d.cx, w.menu())
				}
			})
			stop := watchActiveWindow(func(handle uintptr) {
				d.cx.Post(func() {
					for _, w := range d.windows {
						if h, ok := w.window().NativeHandle(); ok && h.Object == handle {
							d.touch(w)
							return
						}
					}
				})
			})
			d.cx.Cleanup(stop)
		}
	})
}

func (d *desk) remove(w *workspace) {
	d.windows = slices.DeleteFunc(d.windows, func(o *workspace) bool { return o == w })
	if d.active.GetUntracked() == w {
		var next *workspace
		if n := len(d.windows); n > 0 {
			next = d.windows[n-1]
		}
		d.active.Set(next)
	}
}

// oneMenu is whether all windows share one menu bar. NSGo shows the menu sent
// last there, whichever window is in use, so only the desk may send it.
func (d *desk) oneMenu() bool { return d.cx.Env().OS() == core.OSMacOS }

func (d *desk) touch(w *workspace) {
	if i := slices.Index(d.windows, w); i >= 0 {
		d.windows = append(slices.Delete(d.windows, i, i+1), w)
		d.active.Set(w)
	}
}

// recent lists the windows with the most recently used first.
func (d *desk) recent() []*workspace {
	out := slices.Clone(d.windows)
	slices.Reverse(out)
	return out
}

// holder finds the window that has path open or is loading it.
func (d *desk) holder(path string, except *workspace) *workspace {
	if path == "" {
		return nil
	}
	for _, w := range d.recent() {
		if w == except {
			continue
		}
		if samePath(w.file.path, path) || samePath(w.opening, path) {
			return w
		}
		if l := w.unlock.GetUntracked(); l != nil && samePath(l.file.path, path) {
			return w
		}
	}
	return nil
}

func (d *desk) canOpen() bool {
	w := d.active.GetUntracked()
	if w == nil || w.window() == nil {
		return false
	}
	os := d.cx.Env().OS()
	return os == core.OSMacOS || os == core.OSWindows || os == core.OSLinux
}

// open shows a blank draft in a new window, or path once it has loaded.
func (d *desk) open(path string) *workspace {
	if !d.canOpen() {
		return nil
	}
	opts := core.WindowOptions{Width: defaultWidth, Height: defaultHeight, Constraints: windowLimits}
	if f := d.active.GetUntracked().window().Frame(); f.Width > 0 && f.Height > 0 {
		opts.Width, opts.Height = f.Width, f.Height
		f.X, f.Y, f.Move = f.X+26, f.Y+26, true
		opts.Frame = f
	}
	var w *workspace
	d.cx.OpenWindow(opts, func(cx *core.Scope) core.Node {
		w = d.workspace(cx, launchRequest{doc: &document{}})
		return w.session()
	})
	if w != nil && path != "" {
		w.receiveFiles([]string{path})
	}
	return w
}

// openFiles takes documents the system hands to the app. Work in progress
// stays where it is.
func (d *desk) openFiles(paths []string) {
	if len(d.windows) == 0 {
		return
	}
	last, opened := d.active.GetUntracked(), 0
	if !d.canOpen() {
		last.receiveFiles(paths)
		return
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		if w := d.holder(path, nil); w != nil {
			w.raise()
			continue
		}
		if w := d.active.GetUntracked(); w.untouched() {
			w.receiveFiles([]string{path})
			last = w
			opened++
			continue
		}
		if opened < maxOpenWindows {
			if w := d.open(path); w != nil {
				last = w
				opened++
				continue
			}
		}
		if queue := last.inbox.GetUntracked(); !slices.Contains(queue, path) {
			last.inbox.Set(append(slices.Clone(queue), path))
		}
	}
}

func (d *desk) quitRequested(q *core.QuitRequest) {
	if q.Forced() {
		// Flush edits that may still be inside the recovery debounce.
		for _, w := range d.windows {
			if w.needsDraft() {
				_ = w.checkpoint()
			}
		}
		d.rememberForUpgrade()
		return
	}
	for _, w := range d.recent() {
		if w.unfinished() {
			q.Cancel()
			d.settle(w)
			return
		}
	}
	d.rememberForUpgrade()
}

// settle asks about one window and then requests the quit again. Every round
// looks at all windows afresh, because the others stay usable meanwhile.
// Cancelling any question leaves the app running.
func (d *desk) settle(w *workspace) {
	w.raise()
	w.closeWindow(func() {
		w.settled = true
		if win := w.window(); win != nil && len(d.windows) > 1 {
			// Its draft has been dealt with. Leaving it open after a later
			// cancel would show work that is no longer protected.
			if paths := w.recentPaths(); len(paths) > 0 && paths[0] == w.file.path {
				w.rememberForUpgrade()
				d.upgradePath = w.file.path
			}
			win.Close()
		}
		d.cx.RequestQuit()
	})
}

// The next version resumes the first recent file, which may be in any window.
func (d *desk) rememberForUpgrade() {
	windows := d.recent()
	if len(windows) == 0 {
		return
	}
	paths := windows[0].recentPaths()
	if len(windows) > 1 && len(paths) > 0 {
		for _, w := range windows {
			if w.file.path == paths[0] {
				w.rememberForUpgrade()
				return
			}
		}
	}
	if d.upgradePath != "" && len(paths) > 0 && d.upgradePath == paths[0] && windows[0].file.path != paths[0] {
		return
	}
	windows[0].rememberForUpgrade()
}

// renamed moves every reference to a document, whichever window holds it.
func (d *desk) renamed(from, to string) {
	if paths := d.annotatedPaths(); slices.Contains(paths, from) {
		paths[slices.Index(paths, from)] = to
		d.setAnnotatedPaths(paths)
	}
	for _, w := range d.windows {
		changed := false
		for i := range w.clips.items {
			if c := &w.clips.items[i]; c.path == from {
				c.path, c.name = to, filepath.Base(to)
				changed = true
			}
		}
		for i := range w.history {
			if w.history[i].path == from {
				w.history[i].path = to
			}
		}
		if queue := w.inbox.GetUntracked(); slices.Contains(queue, from) {
			queue = slices.Clone(queue)
			queue[slices.Index(queue, from)] = to
			w.inbox.Set(queue)
		}
		if c := w.change.GetUntracked(); c != nil && c.incoming.path == from {
			c.incoming.path = to
		}
		if changed {
			// Rewrites the recovery checkpoint too.
			bump(w.clips.revision)
		}
	}
}

func (w *workspace) window() *core.Window { return w.cx.CurrentWindow() }

func (w *workspace) raise() {
	if win := w.window(); win != nil {
		win.Focus()
	}
	w.desk.touch(w)
}

// showElsewhere raises the window that already has path, if another one does.
// Two editors on one file would only produce conflicts.
func (w *workspace) showElsewhere(path string) *workspace {
	o := w.desk.holder(path, w)
	if o != nil {
		o.raise()
	}
	return o
}

func (w *workspace) unfinished() bool {
	return !w.settled && !w.recovery.closed && (w.pending || w.needsDraft() || w.clips.editingCopy())
}

// untouched is whether opening a file here would replace nothing.
func (w *workspace) untouched() bool {
	return w.file.path == "" && w.pages == nil && (w.sample || w.value() == "") && !w.pending && !w.needsDraft() && len(w.clips.items) == 0 &&
		len(w.history) == 0 && len(w.inbox.GetUntracked()) == 0 && w.front() == (foreground{origin: w.origin})
}
