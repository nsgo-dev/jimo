package main

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	rich "github.com/nsgo-dev/nsgo/base/richeditor"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

type manuscript struct {
	*rich.Session
	base   *rich.Node
	source string
	blocks map[*rich.Node]string
}

var sourceOnly = errors.New("文档含有富文本模式无法保留的内容，已使用源码模式。")

func parse(source string, open func(string)) (*manuscript, error) {
	data := []byte(source)
	root := markdown.Parser().Parse(text.NewReader(data))
	var starts []int
	// Keep raw HTML and reference definitions in the source editor.
	if strings.HasPrefix(source, "---\n") && strings.Contains(source[4:], "\n---") {
		return nil, sourceOnly
	}
	err := ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		if n.Kind() == ast.KindHTMLBlock || n.Kind() == ast.KindRawHTML {
			return ast.WalkStop, sourceOnly
		}
		if n.Parent() == root {
			pos := n.Pos()
			if pos < 0 || pos > len(data) {
				return ast.WalkContinue, nil
			}
			starts = append(starts, strings.LastIndexByte(source[:pos], '\n')+1)
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil, err
	}
	if referenceDefinition.MatchString(source) {
		return nil, sourceOnly
	}
	exts := rich.StarterKit(rich.StarterOptions{NoTypography: true, Link: rich.LinkOptions{Open: open}})
	// Exclude commands whose formatting Markdown cannot store.
	exts = slices.DeleteFunc(exts, func(e rich.Extension) bool {
		switch e.Name {
		case "underline", "highlight", "subscript", "superscript", "textAlign":
			return true
		}
		return false
	})
	exts = append(exts, rich.TableKit(rich.TableOptions{}), rich.Extension{Name: "inlineImage", Nodes: []rich.NodeSpec{{Name: "inlineImage", Inline: true, Group: "inline", Atom: true, Attrs: []rich.AttrSpec{{Name: "src"}, {Name: "alt", HasDefault: true}, {Name: "title", HasDefault: true}}}}})
	s, err := rich.NewSession(rich.SessionConfig{Extensions: exts, Markdown: source})
	if err != nil {
		return nil, err
	}
	m := &manuscript{Session: s, base: s.State().Doc, source: source, blocks: map[*rich.Node]string{}}
	// Only pair blocks when source positions and the editor's top-level nodes agree.
	if len(starts) == m.base.ChildCount() {
		starts = append(starts, len(source))
		for i, n := range m.base.Content.Content {
			if starts[i] >= starts[i+1] {
				clear(m.blocks)
				break
			}
			m.blocks[n] = strings.TrimRight(source[starts[i]:starts[i+1]], "\n")
		}
	}
	return m, nil
}

var referenceDefinition = regexp.MustCompile(`(?m)^ {0,3}\[[^\]\n]+\]:`)

func (m *manuscript) value() string {
	doc := m.State().Doc
	if doc.Eq(m.base) {
		return m.source
	}
	var b strings.Builder
	for i, n := range doc.Content.Content {
		if i > 0 {
			b.WriteString("\n\n")
		}
		raw, ok := m.blocks[n]
		if !ok && i < m.base.ChildCount() && n.Eq(m.base.Child(i)) {
			raw, ok = m.blocks[m.base.Child(i)]
		}
		if !ok {
			raw = strings.TrimSuffix(rich.WriteMarkdown(doc.Copy(rich.FragmentFrom(n))), "\n")
		}
		b.WriteString(raw)
	}
	result := strings.TrimRight(b.String(), "\n")
	if result != "" && (m.source == "" || strings.HasSuffix(m.source, "\n")) {
		result += "\n"
	}
	return result
}

type heading struct {
	title      string
	level, pos int
}

func outline(doc *rich.Node) []heading {
	var items []heading
	doc.Descendants(func(n *rich.Node, pos int, _ *rich.Node, _ int) bool {
		if n.Type.Name == "heading" {
			label := strings.TrimSpace(n.TextContent())
			if label == "" {
				label = "无标题"
			}
			items = append(items, heading{label, int(n.AttrNum("level")), pos + 1})
		}
		return !n.IsTextblock()
	})
	return items
}

func (m *manuscript) selectRange(from, to int) {
	st := m.State()
	m.Dispatch(st.Tr().SetSelection(rich.TextSelectionAt(st.Doc, from, to)).ScrollIntoView())
}

type match struct{ start, end int }

func units(s string) int {
	size := 0
	for _, r := range s {
		size += utf16.RuneLen(r)
	}
	return size
}

// Search contiguous text across marks without crossing an image or block boundary.
func matches(doc *rich.Node, query string) []match {
	if query == "" {
		return nil
	}
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	var hits []match
	var run strings.Builder
	start := 0
	flush := func() {
		v := run.String()
		prev, offset := 0, start
		for _, pair := range re.FindAllStringIndex(v, -1) {
			offset += units(v[prev:pair[0]])
			end := offset + units(v[pair[0]:pair[1]])
			hits = append(hits, match{offset, end})
			prev, offset = pair[1], end
		}
		run.Reset()
	}
	doc.Descendants(func(n *rich.Node, pos int, _ *rich.Node, _ int) bool {
		if !n.IsText() {
			flush()
			return true
		}
		if run.Len() == 0 {
			start = pos
		}
		run.WriteString(n.Text)
		return false
	})
	flush()
	return hits
}
