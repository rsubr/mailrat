// Package imageproxy fetches the external images of stored mail on the server,
// caches them on disk and rewrites mail HTML to the cached copies, so that the
// browser never contacts a third party.
package imageproxy

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // DecodeConfig formats, to spot 1x1 placeholders
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// UserAgent is what Gmail's image proxy sends. No other identifying header,
// cookie or Referer is added.
const UserAgent = "Mozilla/5.0 (Windows NT 5.1; rv:11.0) Gecko Firefox/11.0 (via ggpht.com GoogleImageProxy)"

// Level is how far a fetch may go.
type Level int

const (
	// Secure uses https only and never sends known tracker parameters.
	Secure Level = iota + 1
	// Original falls back to the address exactly as written in the mail.
	Original
)

const (
	maxImageBytes  = 10 << 20
	maxRedirects   = 5
	maxAddedParams = 6
	attemptTimeout = 4 * time.Second
	totalTimeout   = 10 * time.Second
)

var (
	errBlocked  = errors.New("address not allowed")
	errNotImage = errors.New("not an image")
	errBlank    = errors.New("blank image")
)

var blockedNets = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/32", "2001:db8::/32", "2002::/16", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// publicAddr reports whether ip is an ordinary internet address that is not
// this server's own.
func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.Zone() != "" {
		return false
	}
	if slices.ContainsFunc(blockedNets, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		return false
	}
	own, _ := net.InterfaceAddrs()
	return !slices.ContainsFunc(own, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		if !ok {
			return false
		}
		o, ok := netip.AddrFromSlice(n.IP)
		return ok && o.Unmap() == ip
	})
}

// guardDial runs after DNS resolution and before connect, for every connection
// including those made for redirects, so DNS rebinding cannot get around it.
func guardDial(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || (ap.Port() != 80 && ap.Port() != 443) || !publicAddr(ap.Addr()) {
		return errBlocked
	}
	return nil
}

type fetcher struct{ secure, original *http.Client }

// newFetcher takes the dial function and TLS settings so that tests can point
// it at a local server.
func newFetcher(dial func(ctx context.Context, network, addr string) (net.Conn, error), tlsConf *tls.Config) *fetcher {
	if dial == nil {
		dial = (&net.Dialer{Timeout: attemptTimeout, Control: guardDial}).DialContext
	}
	tr := &http.Transport{ // Proxy stays nil: a proxy would defeat the dial check
		DialContext: dial, TLSClientConfig: tlsConf, ForceAttemptHTTP2: true,
		MaxIdleConns: 20, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10,
	}
	client := func(level Level) *http.Client {
		return &http.Client{Transport: tr, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
				return errBlocked
			}
			if level == Secure {
				r.URL.Scheme = "https"
			}
			r.URL.User = nil
			r.Header.Del("Referer")
			r.Header.Del("Authorization")
			return nil
		}}
	}
	return &fetcher{secure: client(Secure), original: client(Original)}
}

// one makes a single request and returns the body if it is a usable image.
func (f *fetcher) one(ctx context.Context, level Level, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	client := f.secure
	if level == Original {
		client = f.original
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", errNotImage, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes || sniff(data) == "" {
		return nil, errNotImage
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && c.Width <= 2 && c.Height <= 2 {
		return nil, errBlank
	}
	return data, nil
}

// sniff returns the image type by content, or "". SVG is never accepted.
func sniff(b []byte) string {
	if len(b) > 12 && string(b[4:8]) == "ftyp" && (string(b[8:12]) == "avif" || string(b[8:12]) == "avis") {
		return "image/avif"
	}
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon":
		return t
	}
	return ""
}

// fetch tries the address with every query parameter removed, then adds them
// back one at a time. It returns errBlank when all it got was a 1x1 image.
func (f *fetcher) fetch(ctx context.Context, level Level, raw string, recipients []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	list, err := candidates(level, raw, recipients)
	if err != nil {
		return nil, err
	}
	blank, last, dead := false, errNotImage, ""
	for _, c := range list {
		scheme, _, _ := strings.Cut(c, ":")
		if scheme == dead {
			continue // that host does not answer over this scheme; parameters cannot help
		}
		data, err := f.one(ctx, level, c)
		switch {
		case err == nil:
			return data, nil
		case errors.Is(err, errBlocked):
			return nil, err
		case errors.Is(err, errBlank):
			blank = true
		case !errors.Is(err, errNotImage):
			dead = scheme
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	if blank {
		return nil, errBlank
	}
	return nil, last
}

// candidates lists the addresses to try, most private first.
func candidates(level Level, raw string, recipients []string) ([]string, error) {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errBlocked
	}
	scheme, query := u.Scheme, u.RawQuery
	u.Scheme, u.User, u.Fragment, u.RawFragment, u.RawQuery, u.ForceQuery = "https", nil, "", "", "", false
	if u.Port() == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	base := u.String()
	var params []string
	for _, p := range strings.Split(query, "&") {
		if p != "" && !isTracker(p, recipients) {
			params = append(params, p)
		}
	}
	out := []string{base}
	for i := range min(len(params), maxAddedParams) {
		out = append(out, base+"?"+strings.Join(params[:i+1], "&"))
	}
	if len(params) > maxAddedParams { // signed addresses need all of them
		out = append(out, base+"?"+strings.Join(params, "&"))
	}
	if level == Original {
		full := base
		if query != "" {
			full += "?" + query
		}
		if !slices.Contains(out, full) {
			out = append(out, full)
		}
		if scheme == "http" {
			u.Scheme, u.RawQuery = "http", query
			out = append(out, u.String())
		}
	}
	return out, nil
}

// trackerParams are never added back in secure loading; utm_* and hs* prefixes
// are matched too.
var trackerParams = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`mc_eid mc_cid mc_tc _hsenc _hsmi __hssc __hstc __hsfp hsctatracking mkt_tok
		fbclid gclid dclid gbraid wbraid msclkid yclid twclid ttclid igshid li_fat_id _ga _gl vero_id vero_conv
		oly_enc_id oly_anon_id _openstat wickedid ck_subscriber_id s_cid elqtrackid elqtrack _kx ml_subscriber
		ml_subscriber_hash sfmc_sub trk trkid trk_id tracking_id email e_mail email_address emailaddress
		recipient recipient_id rcpt rcpt_id subscriber subscriber_id subscriberid sub_id uid user_id userid
		customer_id customerid contact_id contactid member_id memberid`) {
		trackerParams[n] = true
	}
}

// isTracker reports whether one raw name=value pair is a known tracking
// parameter or embeds a recipient's address, plain, encoded or hashed.
func isTracker(pair string, recipients []string) bool {
	name, value, _ := strings.Cut(pair, "=")
	if n, err := url.QueryUnescape(name); err == nil {
		name = n
	}
	name = strings.ToLower(name)
	if trackerParams[name] || strings.HasPrefix(name, "utm_") || strings.HasPrefix(name, "hsa_") {
		return true
	}
	if v, err := url.QueryUnescape(value); err == nil {
		value = v
	}
	texts := []string{strings.ToLower(value)}
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(strings.TrimRight(value, "=")); err == nil {
			texts = append(texts, strings.ToLower(string(b)))
		}
	}
	for _, r := range recipients {
		r = strings.ToLower(r)
		m, s1, s2 := md5.Sum([]byte(r)), sha1.Sum([]byte(r)), sha256.Sum256([]byte(r))
		for _, needle := range []string{r, hex.EncodeToString([]byte(r)), hex.EncodeToString(m[:]), hex.EncodeToString(s1[:]), hex.EncodeToString(s2[:])} {
			if r != "" && slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(t, needle) }) {
				return true
			}
		}
	}
	return false
}
