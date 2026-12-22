// Package frontmatter detects and extracts YAML frontmatter from markdown
// sources and renders it as an HTML table.
package frontmatter

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Extract splits src into (frontmatterBytes, bodyBytes, found).
//
// found is true only when:
//   - src starts with exactly "---\n" or "---\r\n" at byte offset 0
//   - a closing "---" appears on its own line before EOF
//   - the bytes between the delimiters parse as valid YAML, or every line is
//     a plain "key: value" pair (see parse)
//
// When found is false, bodyBytes == src (full content unchanged, no copy).
// When found is true, bodyBytes is the content after the closing delimiter line.
func Extract(src []byte) (fm []byte, body []byte, found bool) {
	// Must start with --- at byte offset 0
	if !bytes.HasPrefix(src, []byte("---\n")) && !bytes.HasPrefix(src, []byte("---\r\n")) {
		return nil, src, false
	}

	// Find the newline that ends the opening delimiter
	openEnd := bytes.IndexByte(src, '\n')
	if openEnd < 0 {
		return nil, src, false
	}
	openEnd++ // advance past the \n

	// Scan lines after the opener for a closing --- or ...
	rest := src[openEnd:]
	closeStart := -1
	closeEnd := -1

	for i := 0; i < len(rest); {
		// Find end of current line
		nl := bytes.IndexByte(rest[i:], '\n')
		var lineEnd int
		if nl < 0 {
			lineEnd = len(rest)
		} else {
			lineEnd = i + nl + 1
		}
		line := rest[i:lineEnd]
		stripped := bytes.TrimRight(line, "\r\n")
		if bytes.Equal(stripped, []byte("---")) {
			closeStart = i
			closeEnd = lineEnd
			break
		}
		if nl < 0 {
			break
		}
		i = lineEnd
	}

	if closeStart < 0 {
		return nil, src, false
	}

	fmBytes := rest[:closeStart]

	if _, err := parse(fmBytes); err != nil {
		return nil, src, false
	}

	return fmBytes, rest[closeEnd:], true
}

var plainPair = regexp.MustCompile(`^([A-Za-z_][\w-]*):(?:\s+(.*))?$`)

// parse parses fm as YAML. Cursor rules (.mdc) often have values that are not
// valid YAML, such as "globs: **/*.go" or "description: Go: style guide". When
// YAML parsing fails and every non-blank line is a "key: value" pair, parse
// returns those pairs with their values as plain strings.
func parse(fm []byte) (yaml.Node, error) {
	var doc yaml.Node
	// Decode into a value too: it reports errors that a yaml.Node accepts.
	var v interface{}
	yamlErr := yaml.Unmarshal(fm, &v)
	if yamlErr == nil {
		err := yaml.Unmarshal(fm, &doc)
		return doc, err
	}

	mapping := &yaml.Node{Kind: yaml.MappingNode}
	for _, line := range strings.Split(string(fm), "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			continue
		}
		pair := plainPair.FindStringSubmatch(line)
		if pair == nil {
			return yaml.Node{}, yamlErr
		}
		mapping.Content = append(mapping.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: pair[1]},
			&yaml.Node{Kind: yaml.ScalarNode, Value: pair[2]})
	}
	return yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping}}, nil
}

// RenderTable renders parsed YAML frontmatter bytes as an HTML table.
// Top-level keys appear in document order. Nested values are rendered as their
// string representation. All values are HTML-escaped.
func RenderTable(fm []byte) ([]byte, error) {
	doc, err := parse(fm)
	if err != nil {
		return nil, err
	}

	var rows []struct{ key, val string }

	if doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		mapping := doc.Content[0]
		if mapping.Kind == yaml.MappingNode {
			// MappingNode Content is [key, value, key, value, ...]
			for i := 0; i+1 < len(mapping.Content); i += 2 {
				k := mapping.Content[i].Value
				v := nodeToString(mapping.Content[i+1])
				rows = append(rows, struct{ key, val string }{k, v})
			}
		}
	}

	var buf strings.Builder
	buf.WriteString(`<table class="frontmatter-table">` + "\n")
	buf.WriteString("<tbody>\n")
	for _, row := range rows {
		buf.WriteString("<tr>")
		buf.WriteString("<th>")
		buf.WriteString(html.EscapeString(row.key))
		buf.WriteString("</th>")
		buf.WriteString("<td>")
		buf.WriteString(html.EscapeString(row.val))
		buf.WriteString("</td>")
		buf.WriteString("</tr>\n")
	}
	buf.WriteString("</tbody>\n")
	buf.WriteString("</table>\n")

	return []byte(buf.String()), nil
}

// nodeToString converts a yaml.Node value to a human-readable string.
// Scalars return their value directly; sequences and mappings use fmt.Sprintf.
func nodeToString(n *yaml.Node) string {
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Value
	case yaml.SequenceNode:
		parts := make([]string, len(n.Content))
		for i, child := range n.Content {
			parts[i] = nodeToString(child)
		}
		return fmt.Sprintf("[%s]", strings.Join(parts, ", "))
	case yaml.MappingNode:
		parts := make([]string, 0, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			parts = append(parts, nodeToString(n.Content[i])+": "+nodeToString(n.Content[i+1]))
		}
		return fmt.Sprintf("{%s}", strings.Join(parts, ", "))
	default:
		return n.Value
	}
}
