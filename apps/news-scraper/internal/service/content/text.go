package content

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

// htmlToText turns an HTML fragment into the plain text used for the feed
// threshold and for the feed fallback. It drops scripts and other non-content
// elements, keeps paragraph breaks, decodes entities and collapses whitespace.
func htmlToText(fragment string) string {
	if strings.TrimSpace(fragment) == "" {
		return ""
	}

	doc, err := html.Parse(strings.NewReader(fragment))
	if err != nil {
		return ""
	}

	var text strings.Builder
	writeNodeText(&text, doc)

	return normalizeText(text.String())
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

// normalizeText gives the resolver a stable text: LF endings, collapsed
// horizontal whitespace, at most one blank line and no leading/trailing space.
func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	text = strings.Join(lines, "\n")

	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}

	return strings.TrimSpace(text)
}
