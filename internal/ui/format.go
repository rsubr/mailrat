package ui

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"time"

	"github.com/mailrat/mailrat/internal/desktop"
)

var tagRe = regexp.MustCompile(`<[^>]+>`)

// formatListDate renders a thread timestamp the way Mimestream's list does:
// time today, "Yesterday", weekday within a week, otherwise a short date.
func formatListDate(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	d := time.UnixMilli(ms).In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, now.Location())
	switch days := int(today.Sub(day).Hours() / 24); {
	case days <= 0:
		return d.Format("3:04 PM")
	case days == 1:
		return "Yesterday"
	case days < 7:
		return d.Format("Monday")
	case d.Year() == now.Year():
		return d.Format("Jan 2")
	default:
		return d.Format("1/2/06")
	}
}

// formatMessageDate renders a message timestamp: "Today at 10:58AM".
func formatMessageDate(ms int64, now time.Time) string {
	if ms == 0 {
		return ""
	}
	d := time.UnixMilli(ms).In(now.Location())
	clock := d.Format("3:04PM")
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, now.Location())
	switch days := int(today.Sub(day).Hours() / 24); {
	case days <= 0:
		return "Today at " + clock
	case days == 1:
		return "Yesterday at " + clock
	case d.Year() == now.Year():
		return d.Format("Jan 2") + " at " + clock
	default:
		return d.Format("Jan 2, 2006") + " at " + clock
	}
}

// displayName extracts the human name from `Name <addr>`, falling back to the address.
func displayName(addr string) string {
	addr = strings.TrimSpace(addr)
	if i := strings.Index(addr, "<"); i > 0 {
		if n := strings.Trim(strings.TrimSpace(addr[:i]), `"`); n != "" {
			return n
		}
	}
	return strings.Trim(addr, "<>")
}

// initials returns up to two uppercase letters for an avatar.
func initials(s string) string {
	s = strings.TrimSpace(tagRe.ReplaceAllString(s, ""))
	var out []rune
	for p := range strings.FieldsSeq(s) {
		out = append(out, []rune(strings.ToUpper(p))[0])
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

var avatarPalette = []color.NRGBA{
	{0x0a, 0x84, 0xff, 0xff}, {0x30, 0xb0, 0x50, 0xff}, {0xff, 0x9f, 0x0a, 0xff},
	{0xbf, 0x5a, 0xf2, 0xff}, {0xff, 0x45, 0x3a, 0xff}, {0x64, 0xd2, 0xff, 0xff},
	{0xac, 0x8e, 0x68, 0xff}, {0xff, 0x37, 0x5f, 0xff},
}

func avatarColor(s string) color.NRGBA {
	h := 0
	for _, r := range s {
		h = int(r) + ((h << 5) - h)
	}
	if h < 0 {
		h = -h
	}
	return avatarPalette[h%len(avatarPalette)]
}

// parseHex parses "#rrggbb"; ok is false for anything else.
func parseHex(s string) (c color.NRGBA, ok bool) {
	var r, g, b uint8
	if len(s) == 7 && s[0] == '#' {
		if _, err := fmt.Sscanf(s[1:], "%02x%02x%02x", &r, &g, &b); err == nil {
			return color.NRGBA{r, g, b, 0xff}, true
		}
	}
	return color.NRGBA{}, false
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// ── reply / forward drafting ────────────────────────────────────────────────

var (
	replyDraft   = desktop.ReplyDraft
	forwardDraft = desktop.ForwardDraft
	splitAddrs   = desktop.SplitAddrs
	quoteHTML    = desktop.QuoteHTML
	forwardHTML  = desktop.ForwardHTML
)

func joinComma(p []string) string { return strings.Join(p, ", ") }

func indexSpace(s string) int { return strings.IndexByte(s, ' ') }
