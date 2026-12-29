package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

// clipDesk opens a document with its three sections clipped.
func clipDesk(t *testing.T) (*deskApp, *workspace) {
	t.Helper()
	d := fixture(t, "note.md", []byte("# One\n\nfirst\n\n# Two\n\nsecond\n\n# Three\n\nthird\n"))
	a := startDesk(t, launchRequest{doc: &d}, core.OSMacOS)
	w := a.d.windows[0]
	for _, section := range []string{"id:section-0", "id:section-1", "id:section-2"} {
		a.Press(section)
		a.d.cx.Post(func() { w.addClip(wholeSection) })
		a.Settle()
	}
	a.Press("id:clips")
	checkClips(t, w, "One", "Two", "Three")
	return a, w
}

func checkClips(t *testing.T, w *workspace, want ...string) {
	t.Helper()
	var got []string
	for _, c := range w.clips.items {
		heading, _, _ := strings.Cut(c.body, "\n")
		got = append(got, strings.TrimPrefix(heading, "# "))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("clips %q, want %q", got, want)
	}
}

func TestSecondEnterKeepsNextClip(t *testing.T) {
	a, w := clipDesk(t)
	a.Focus("id:clip-0-remove")
	a.Key("enter")
	checkClips(t, w, "Two", "Three")
	a.Key("enter")
	checkClips(t, w, "Two", "Three")
	// A clip added later never takes the identity of a removed one.
	a.Press("id:close-clips")
	a.Press("id:section-0")
	a.d.cx.Post(func() { w.addClip(wholeSection) })
	a.Settle()
	a.Press("id:clips")
	checkClips(t, w, "Two", "Three", "One")
	a.Focus("id:clip-3-remove")
	a.Key("enter")
	checkClips(t, w, "Two", "Three")
}

func TestFocusFollowsMovedClip(t *testing.T) {
	a, w := clipDesk(t)
	a.Focus("id:clip-0-down")
	a.Key("enter")
	checkClips(t, w, "Two", "One", "Three")
	a.Key("enter")
	checkClips(t, w, "Two", "Three", "One")
}

func TestSecondEnterKeepsNextFile(t *testing.T) {
	for _, button := range []string{"skip-next", "open-next"} {
		t.Run(button, func(t *testing.T) {
			a := startDesk(t, launchRequest{}, core.OSMacOS)
			w := a.d.windows[0]
			var paths []string
			for range 3 {
				paths = append(paths, fixture(t, "same.md", []byte("# Same\n")).path)
			}
			a.d.cx.Post(func() { w.inbox.Set(paths) })
			a.Settle()
			a.Focus("id:" + button)
			for range 2 {
				a.Key("enter")
				if q := w.inbox.GetUntracked(); len(q) != 2 || q[0] != paths[1] {
					t.Fatalf("queue %q, want the last two of %q", q, paths)
				}
			}
		})
	}
}
