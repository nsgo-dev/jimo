package main

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	rich "github.com/nsgo-dev/nsgo/base/richeditor"
)

// Keep block-relative UTF-16 ranges for unchanged nodes. Edits above a fence move its start without changing its tokens.
func codeHighlight(*rich.Schema) []*rich.Plugin {
	var doc *rich.Node
	var blocks map[*rich.Node][]rich.Decoration
	var ranges []rich.Decoration
	plugin := &rich.Plugin{Key: "codeHighlight", Decorations: func(s *rich.State) []rich.Decoration {
		if s.Doc == doc {
			return ranges
		}
		doc = s.Doc
		ranges = nil
		next := make(map[*rich.Node][]rich.Decoration)
		doc.Descendants(func(n *rich.Node, pos int, _ *rich.Node, _ int) bool {
			if n.Type.Name != "codeBlock" {
				return !n.IsTextblock()
			}
			tokens, ok := blocks[n]
			if !ok {
				tokens = highlightBlock(n)
			}
			next[n] = tokens
			for _, d := range tokens {
				d.From += pos + 1
				d.To += pos + 1
				ranges = append(ranges, d)
			}
			return false
		})
		blocks = next
		return ranges
	}}
	return []*rich.Plugin{plugin}
}

func highlightBlock(n *rich.Node) []rich.Decoration {
	lang := n.AttrStr("language")
	if lang == "" || n.Content.Size >= 256<<10 {
		return nil
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return nil
	}
	code := n.TextContent()
	if len(code) >= 256<<10 {
		return nil
	}
	tokens, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root"}, code)
	if err != nil {
		return nil
	}
	var ranges []rich.Decoration
	offset := 0
	for token := tokens(); token != chroma.EOF; token = tokens() {
		// Discard normalized or synthetic text rather than coloring a different range.
		if !strings.HasPrefix(code, token.Value) {
			return nil
		}
		code = code[len(token.Value):]
		from := offset
		offset += units(token.Value)
		class := syntaxClass(token.Type)
		if class == "" || from == offset {
			continue
		}
		if last := len(ranges) - 1; last >= 0 && ranges[last].To == from && ranges[last].Class == class {
			ranges[last].To = offset
			continue
		}
		ranges = append(ranges, rich.Decoration{From: from, To: offset, Class: class})
	}
	if code != "" {
		return nil
	}
	return ranges
}

func syntaxClass(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment):
		return codeComment
	case t.InCategory(chroma.Keyword):
		return codeKeyword
	case t.InSubCategory(chroma.LiteralString):
		return codeString
	case t.InSubCategory(chroma.LiteralNumber):
		return codeNumber
	case t.InSubCategory(chroma.NameFunction), t == chroma.NameBuiltin, t == chroma.NameClass:
		return codeName
	case t.InSubCategory(chroma.NameVariable), t == chroma.NameTag, t == chroma.NameAttribute:
		return codeVariable
	}
	return ""
}
