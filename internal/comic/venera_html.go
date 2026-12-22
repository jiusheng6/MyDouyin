package comic

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// htmlStore holds parsed HTML documents and element/node handles for the
// duration of a single JS hook call. Calling reset() releases all references
// so leaked HtmlDocument objects in user scripts never accumulate memory.
type htmlStore struct {
	nextKey int
	nodes   map[int]*html.Node
	keys    map[*html.Node]int
}

func newHTMLStore() *htmlStore {
	return &htmlStore{
		nextKey: 1,
		nodes:   make(map[int]*html.Node),
		keys:    make(map[*html.Node]int),
	}
}

func (s *htmlStore) reset() {
	clear(s.nodes)
	clear(s.keys)
	s.nextKey = 1
}

func (s *htmlStore) intern(n *html.Node) int {
	if n == nil {
		return -1
	}
	if k, ok := s.keys[n]; ok {
		return k
	}
	k := s.nextKey
	s.nextKey++
	s.nodes[k] = n
	s.keys[n] = k
	return k
}

func (s *htmlStore) lookup(key int) *html.Node {
	if key <= 0 {
		return nil
	}
	return s.nodes[key]
}

func (s *htmlStore) handleMessage(msg map[string]any) (any, error) {
	fn, _ := msg["function"].(string)
	switch fn {
	case "parse":
		raw, _ := msg["data"].(string)
		doc, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("html parse: %w", err)
		}
		return s.intern(doc), nil

	case "querySelector":
		doc := s.lookup(asInt(msg["key"]))
		selStr, _ := msg["data"].(string)
		if doc == nil {
			return nil, nil
		}
		m, err := parseCSSSelector(selStr)
		if err != nil {
			return nil, nil
		}
		el := cascadia.Query(doc, m)
		if el == nil {
			return nil, nil
		}
		return s.intern(el), nil

	case "querySelectorAll":
		doc := s.lookup(asInt(msg["key"]))
		selStr, _ := msg["data"].(string)
		if doc == nil {
			return []any{}, nil
		}
		m, err := parseCSSSelector(selStr)
		if err != nil {
			return []any{}, nil
		}
		matches := cascadia.QueryAll(doc, m)
		out := make([]any, 0, len(matches))
		for _, el := range matches {
			out = append(out, s.intern(el))
		}
		return out, nil

	case "getElementById":
		doc := s.lookup(asInt(msg["key"]))
		id, _ := msg["data"].(string)
		if doc == nil || id == "" {
			return nil, nil
		}
		el := findElementByID(doc, id)
		if el == nil {
			return nil, nil
		}
		return s.intern(el), nil

	case "dom_querySelector":
		elem := s.lookup(asInt(msg["key"]))
		selStr, _ := msg["data"].(string)
		if elem == nil {
			return nil, nil
		}
		m, err := parseCSSSelector(selStr)
		if err != nil {
			return nil, nil
		}
		el := queryFirstDescendant(elem, m)
		if el == nil {
			return nil, nil
		}
		return s.intern(el), nil

	case "dom_querySelectorAll":
		elem := s.lookup(asInt(msg["key"]))
		selStr, _ := msg["data"].(string)
		if elem == nil {
			return []any{}, nil
		}
		m, err := parseCSSSelector(selStr)
		if err != nil {
			return []any{}, nil
		}
		matches := queryAllDescendants(elem, m)
		out := make([]any, 0, len(matches))
		for _, el := range matches {
			out = append(out, s.intern(el))
		}
		return out, nil

	case "getText":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return "", nil
		}
		return nodeText(elem), nil

	case "getAttributes":
		elem := s.lookup(asInt(msg["key"]))
		attrs := make(map[string]string)
		if elem != nil {
			for _, a := range elem.Attr {
				attrs[a.Key] = a.Val
			}
		}
		return attrs, nil

	case "getChildren":
		elem := s.lookup(asInt(msg["key"]))
		out := []any{}
		if elem != nil {
			for c := elem.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode {
					out = append(out, s.intern(c))
				}
			}
		}
		return out, nil

	case "getNodes":
		elem := s.lookup(asInt(msg["key"]))
		out := []any{}
		if elem != nil {
			for c := elem.FirstChild; c != nil; c = c.NextSibling {
				out = append(out, s.intern(c))
			}
		}
		return out, nil

	case "getInnerHTML":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return "", nil
		}
		var buf bytes.Buffer
		for c := elem.FirstChild; c != nil; c = c.NextSibling {
			_ = html.Render(&buf, c)
		}
		return buf.String(), nil

	case "getParent":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil || elem.Parent == nil || elem.Parent.Type != html.ElementNode {
			return nil, nil
		}
		return s.intern(elem.Parent), nil

	case "getClassNames":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return []string{}, nil
		}
		for _, a := range elem.Attr {
			if a.Key == "class" {
				fields := strings.Fields(a.Val)
				if fields == nil {
					return []string{}, nil
				}
				return fields, nil
			}
		}
		return []string{}, nil

	case "getId":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return "", nil
		}
		for _, a := range elem.Attr {
			if a.Key == "id" {
				return a.Val, nil
			}
		}
		return "", nil

	case "getLocalName":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return "", nil
		}
		return elem.Data, nil

	case "getPreviousSibling":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return nil, nil
		}
		for sib := elem.PrevSibling; sib != nil; sib = sib.PrevSibling {
			if sib.Type == html.ElementNode {
				return s.intern(sib), nil
			}
		}
		return nil, nil

	case "getNextSibling":
		elem := s.lookup(asInt(msg["key"]))
		if elem == nil {
			return nil, nil
		}
		for sib := elem.NextSibling; sib != nil; sib = sib.NextSibling {
			if sib.Type == html.ElementNode {
				return s.intern(sib), nil
			}
		}
		return nil, nil

	case "node_text":
		n := s.lookup(asInt(msg["key"]))
		if n == nil {
			return "", nil
		}
		return nodeText(n), nil

	case "node_type":
		n := s.lookup(asInt(msg["key"]))
		if n == nil {
			return "unknown", nil
		}
		switch n.Type {
		case html.ElementNode:
			return "element", nil
		case html.TextNode:
			return "text", nil
		case html.CommentNode:
			return "comment", nil
		case html.DocumentNode:
			return "document", nil
		case html.DoctypeNode:
			return "doctype", nil
		default:
			return "unknown", nil
		}

	case "node_toElement":
		n := s.lookup(asInt(msg["key"]))
		if n == nil || n.Type != html.ElementNode {
			return nil, nil
		}
		return s.intern(n), nil

	case "dispose":
		key := asInt(msg["key"])
		if n, ok := s.nodes[key]; ok {
			delete(s.nodes, key)
			delete(s.keys, n)
		}
		return nil, nil

	default:
		return nil, fmt.Errorf("html: unknown function %q", fn)
	}
}

func parseCSSSelector(raw string) (cascadia.Matcher, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty selector")
	}
	return cascadia.ParseGroup(raw)
}

// queryFirstDescendant matches only strict descendants of elem (not elem itself),
// matching DOM Element.querySelector and Dart html Element.querySelector semantics.
func queryFirstDescendant(elem *html.Node, m cascadia.Matcher) *html.Node {
	var walk func(*html.Node) *html.Node
	walk = func(n *html.Node) *html.Node {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && m.Match(c) {
				return c
			}
			if found := walk(c); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(elem)
}

// queryAllDescendants matches all strict descendants of elem in document order.
func queryAllDescendants(elem *html.Node, m cascadia.Matcher) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && m.Match(c) {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(elem)
	return out
}

func findElementByID(root *html.Node, id string) *html.Node {
	var walk func(*html.Node) *html.Node
	walk = func(n *html.Node) *html.Node {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "id" && a.Val == id {
					return n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if found := walk(c); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(root)
}

func nodeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			sb.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func asInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return 0
	}
}
