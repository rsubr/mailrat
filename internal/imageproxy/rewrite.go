package imageproxy

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// MaxPerMessage bounds how many images of one message are fetched.
const MaxPerMessage = 100

// Path is where a cached image is served from, followed by its key.
const Path = "/api/image?k="

// Doc is a parsed mail body whose external references can be replaced.
type Doc struct {
	root  *html.Node
	URLs  []string // external image addresses, without duplicates
	seen  map[string]bool
	keys  map[string]string // every image address by key, also past MaxPerMessage
	apply []func(resolve func(string) Status)
}

var (
	tinyRe     = regexp.MustCompile(`(?i)^\s*[0-2](\.\d+)?\s*(px)?\s*$`)
	hiddenRe   = regexp.MustCompile(`(?i)display\s*:\s*none|visibility\s*:\s*hidden`)
	sizeRe     = regexp.MustCompile(`(?i)(?:^|;)\s*(width|height)\s*:\s*([0-9.]+(?:px|%)?)`)
	escapeRe   = regexp.MustCompile(`\\(?:([0-9a-fA-F]{1,6})\s?|([^\n]))`)
	fetchingRe = regexp.MustCompile(`(?i)url\(|src\(|image\(|image-set\(|@import`)
	importRe   = regexp.MustCompile(`(?i)@import[^;{}]*;?`)
	fontRe     = regexp.MustCompile(`(?i)@font-face\s*\{[^}]*\}?`)
	otherFnRe  = regexp.MustCompile(`(?i)\b(image-set|image|src)\(`)
	cssURLRe   = regexp.MustCompile(`(?i)\burl\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|[^)'"\s]*)\s*\)`)
)

// Parse reads a mail body, dropping tracking pixels and hidden images so that
// they are never fetched.
func Parse(src string) (*Doc, error) {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil, err
	}
	d := &Doc{root: root, seen: map[string]bool{}, keys: map[string]string{}}
	d.walk(root, false)
	return d, nil
}

// external returns the address to fetch, or "" for anything not on the web.
func external(u string) string {
	u = strings.TrimSpace(u)
	l := strings.ToLower(u)
	switch {
	case strings.HasPrefix(u, "//"):
		return "https:" + u
	case strings.HasPrefix(l, "https://"), strings.HasPrefix(l, "http://"):
		return u
	}
	return ""
}

// Find returns the image address of the message with this key.
func (d *Doc) Find(key string) (string, bool) {
	u, ok := d.keys[key]
	return u, ok
}

// Keys are the cache names of every address of the message that may have been
// fetched.
func (d *Doc) Keys() []string {
	var out []string
	for _, u := range d.URLs {
		out = append(out, Key(u))
	}
	for k := range d.keys {
		out = append(out, k)
	}
	return out
}

func (d *Doc) add(u string) {
	if !d.seen[u] && len(d.URLs) < MaxPerMessage {
		d.seen[u] = true
		d.URLs = append(d.URLs, u)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func delAttr(n *html.Node, keys ...string) {
	out := n.Attr[:0]
	for _, a := range n.Attr {
		drop := false
		for _, k := range keys {
			drop = drop || a.Key == k
		}
		if !drop {
			out = append(out, a)
		}
	}
	n.Attr = out
}

// size is the declared width or height, "" when there is none.
func size(n *html.Node, dim string) string {
	for _, m := range sizeRe.FindAllStringSubmatch(attr(n, "style"), -1) {
		if strings.EqualFold(m[1], dim) {
			return m[2]
		}
	}
	v := strings.TrimSpace(attr(n, dim))
	if _, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(v, "%"), "px"), 64); err != nil {
		return ""
	}
	return v
}

func (d *Doc) walk(n *html.Node, hidden bool) {
	if n.Type == html.ElementNode {
		hidden = hidden || hiddenRe.MatchString(attr(n, "style"))
		switch n.DataAtom {
		case atom.Img:
			delAttr(n, "data-noimg", "data-k") // ours alone
			if hidden || tinyRe.MatchString(size(n, "width")) || tinyRe.MatchString(size(n, "height")) {
				n.Parent.RemoveChild(n)
				return
			}
			d.img(n)
		case atom.Source, atom.Input:
			delAttr(n, "src", "srcset")
		case atom.Style:
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					d.style(c.Data, func(s string) { c.Data = s })
				}
			}
		}
		if s := attr(n, "style"); s != "" {
			d.style(s, func(s string) { setAttr(n, "style", s) })
		}
		if bg := external(attr(n, "background")); bg != "" {
			d.add(bg)
			d.apply = append(d.apply, func(resolve func(string) Status) {
				if resolve(bg) == Cached {
					setAttr(n, "style", "background-image:url(\""+Path+Key(bg)+"\");"+attr(n, "style"))
				}
			})
		}
		delAttr(n, "background", "srcset")
	}
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		d.walk(c, hidden)
		c = next
	}
}

func (d *Doc) img(n *html.Node) {
	src := strings.TrimSpace(attr(n, "src"))
	if src == "" { // only a srcset: take its first candidate
		src, _, _ = strings.Cut(strings.TrimSpace(attr(n, "srcset")), " ")
		src = strings.TrimSuffix(src, ",")
	}
	l := strings.ToLower(src)
	if strings.HasPrefix(l, "data:image/") || strings.HasPrefix(src, "/api/attachment?") {
		return
	}
	u := external(src)
	if u == "" {
		delAttr(n, "src")
		return
	}
	d.add(u)
	d.keys[Key(u)] = u
	d.apply = append(d.apply, func(resolve func(string) Status) {
		state := ""
		switch resolve(u) {
		case Cached:
			setAttr(n, "src", Path+Key(u))
			delAttr(n, "srcset")
			return
		case Blank: // a spacer if it declares a size, else nothing
			if size(n, "width") == "" && size(n, "height") == "" {
				n.Parent.RemoveChild(n)
				return
			}
			state = "blank"
		case Insecure:
			state = "insecure"
		case Failed:
			state = "failed"
		case Blocked:
			state = "blocked"
		default:
			state = "click"
			setAttr(n, "data-k", Key(u))
		}
		// The element keeps its size and styling; the client draws the placeholder.
		delAttr(n, "src", "srcset", "sizes", "loading")
		setAttr(n, "data-noimg", state)
	})
}

// style rewrites CSS: imports and web fonts go, url() points at the cache.
func (d *Doc) style(css string, set func(string)) {
	// Decode escapes first when they hide a fetch, such as u\72l(.
	plain := escapeRe.ReplaceAllStringFunc(css, func(m string) string {
		p := escapeRe.FindStringSubmatch(m)
		if p[1] == "" {
			return p[2]
		}
		c, _ := strconv.ParseInt(p[1], 16, 32)
		return string(rune(c))
	})
	if !fetchingRe.MatchString(plain) {
		return
	}
	css = otherFnRe.ReplaceAllString(fontRe.ReplaceAllString(importRe.ReplaceAllString(plain, ""), ""), "blocked-(")
	target := func(m string) string {
		return strings.TrimSpace(strings.Trim(cssURLRe.FindStringSubmatch(m)[1], `"'`))
	}
	for _, m := range cssURLRe.FindAllString(css, -1) {
		if u := external(target(m)); u != "" {
			d.add(u)
		}
	}
	d.apply = append(d.apply, func(resolve func(string) Status) {
		set(cssURLRe.ReplaceAllStringFunc(css, func(m string) string {
			t := target(m)
			if strings.HasPrefix(strings.ToLower(t), "data:image/") {
				return m
			}
			if u := external(t); u != "" && resolve(u) == Cached {
				return `url("` + Path + Key(u) + `")`
			}
			return "none"
		}))
	})
}

// Render applies what resolve knows about each address and returns the HTML
// with the number of images that are blocked or can still be loaded. It may be
// called once.
func (d *Doc) Render(resolve func(u string) Status) (string, int, error) {
	held := map[string]bool{}
	for _, f := range d.apply {
		f(func(u string) Status {
			s := resolve(u)
			if s == Held || s == Blocked {
				held[u] = true
			}
			return s
		})
	}
	var b strings.Builder
	if err := html.Render(&b, d.root); err != nil {
		return "", 0, err
	}
	return b.String(), len(held), nil
}
