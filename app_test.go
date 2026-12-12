package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestWorkspace(t *testing.T) {
	app := nsgotest.Start(t, root, nsgotest.Size(1100, 780))
	app.WaitFor("id:section-2", 2*time.Second)
	capture := func(name string) {
		if dir := os.Getenv("MDEDITOR_CAPTURE"); dir != "" && nsgotest.Target() == "macos" {
			if err := os.WriteFile(filepath.Join(dir, name+".png"), app.CapturePNG(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	capture("writing")
	app.Press("id:section-1")
	app.Press("id:mode")
	app.WaitFor("id:source", 2*time.Second)
	capture("source")
	app.Press("id:mode")
	app.Press("id:focus")
	app.WaitFor("id:exit-focus", time.Second)
	capture("focus")
	app.Press("id:exit-focus")
	app.Press("id:new")
	app.WaitFor("role:textbox", time.Second)
	app.Type("role:textbox", "#")
	app.Type("role:textbox", " ")
	app.Compose("role:textbox", "zhong")
	app.Commit("role:textbox", "中文")
	app.WaitFor("id:section-0", time.Second)
	app.Find("id:section-0 >> text:中文")
	app.Press("id:search")
	app.Type("id:query", "中文")
	app.Find("text:1 处")
	app.Press("id:next")
	app.Press("id:close-search")
	app.Press("id:new")
	if len(app.Alerts()) == 0 {
		t.Fatal("missing unsaved changes warning")
	}
	app.Answer(2)
	app.Find("id:section-0")
	app.Press("id:new")
	app.Answer(1)
	app.Find("text:暂无标题")
}

func TestFileWorkflow(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("uses headless file picker callbacks")
	}
	app := nsgotest.Start(t, root, nsgotest.Size(800, 540))
	app.Press("id:new")
	app.Press("id:mode")
	app.Type("role:textbox", "## 草稿")
	app.Press("id:mode")
	app.Find("id:section-0 >> text:草稿")
	path := filepath.Join(t.TempDir(), "草稿.md")
	app.SaveFile = func(nsgotest.FileSave) string { return path }
	app.Press("id:save")
	if len(app.Saves) != 1 || string(app.Saves[0].Data) != "## 草稿" {
		t.Fatal("source was lost", app.Saves)
	}
	if err := os.WriteFile(path, app.Saves[0].Data, 0600); err != nil {
		t.Fatal(err)
	}
	app.Press("id:new")
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: path}} }
	app.Press("id:open")
	app.Find("id:section-0 >> text:草稿")
	app.Press("id:section-0")
	app.Type("role:textbox", "新")
	app.Press("id:save")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "新草稿") {
		t.Fatalf("save %q %v", data, err)
	}
}
