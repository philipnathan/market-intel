// Package htmltext turns the HTML fragments carried by feeds into the plain
// text stored in articles. It drops scripts, styles, images and other
// non-content elements, keeps paragraph breaks, decodes entities and
// normalizes whitespace.
package htmltext

import (
	"strings"

	"golang.org/x/net/html"
)

var skippedElements = map[string]bool{
	"script":   true,
	"style":    true,
	"noscript": true,
	"template": true,
	"svg":      true,
	"head":     true,
	"iframe":   true,
	"object":   true,
	"canvas":   true,
}

var blockElements = map[string]bool{
	"address":    true,
	"article":    true,
	"aside":      true,
	"blockquote": true,
	"dd":         true,
	"div":        true,
	"dl":         true,
	"dt":         true,
	"fieldset":   true,
	"figcaption": true,
	"figure":     true,
	"footer":     true,
	"form":       true,
	"h1":         true,
	"h2":         true,
	"h3":         true,
	"h4":         true,
	"h5":         true,
	"h6":         true,
	"header":     true,
	"hr":         true,
	"li":         true,
	"main":       true,
	"nav":        true,
	"ol":         true,
	"p":          true,
	"pre":        true,
	"section":    true,
	"table":      true,
	"tr":         true,
	"ul":         true,
}

// PlainText returns the visible text of an HTML fragment, normalized for
// storage. Images contribute no text, so their markup and URLs disappear. An
// empty or unparseable fragment returns an empty string.
func PlainText(fragment string) string {
	if strings.TrimSpace(fragment) == "" {
		return ""
	}

	doc, err := html.Parse(strings.NewReader(fragment))
	if err != nil {
		return ""
	}

	var text strings.Builder
	writeNodeText(&text, doc)

	return Normalize(text.String())
}

func writeNodeText(text *strings.Builder, node *html.Node) {
	switch node.Type {
	case html.TextNode:
		text.WriteString(node.Data)
		return
	case html.CommentNode, html.DoctypeNode:
		return
	case html.ElementNode:
		name := strings.ToLower(node.Data)
		if skippedElements[name] {
			return
		}
		if name == "br" {
			text.WriteByte('\n')
			return
		}

		block := blockElements[name]
		if block {
			text.WriteString("\n\n")
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			writeNodeText(text, child)
		}
		if block {
			text.WriteString("\n\n")
		}
		return
	}

	for child := node.FirstChild; child != nil; child = child.NextSibling {
		writeNodeText(text, child)
	}
}

// Normalize gives the text a stable shape: LF endings, collapsed horizontal
// whitespace, at most one blank line and no leading/trailing space.
func Normalize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := false

	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}

		out = append(out, line)
	}

	return strings.TrimSpace(strings.Join(out, "\n"))
}
