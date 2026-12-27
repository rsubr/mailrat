package imageproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Status is what the cache holds for an address.
type Status int

const (
	Held   Status = iota // not available: not fetched, failed or still loading
	Cached               // served under its key
	Blank                // the sender only returns a 1x1 image

	// Only for Doc.Render: why an image that is not cached is left out.
	Insecure // secure loading failed
	Failed   // loading from the original address failed
	Blocked  // the message may not load images
)

const (
	maxCacheBytes = 256 << 20
	failTTL       = 6 * time.Hour
	blankTTL      = 30 * 24 * time.Hour
)

// Proxy is the fetcher plus its disk cache.
type Proxy struct {
	dir     string
	max     int64
	fetcher *fetcher
	ctx     context.Context
	cancel  context.CancelFunc
	sem     chan struct{} // interactive fetches
	wg      sync.WaitGroup

	mu       sync.Mutex
	size     int64
	inflight map[string]chan struct{}
	epoch    uint64 // changes at both ends of a Pause
	paused   int
}

// New opens the cache in dir.
func New(dir string) (*Proxy, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Proxy{dir: dir, max: maxCacheBytes, fetcher: newFetcher(nil, nil), ctx: ctx, cancel: cancel,
		sem: make(chan struct{}, 8), inflight: map[string]chan struct{}{}}
	p.evict()
	return p, nil
}

// Close stops all fetches.
func (p *Proxy) Close() {
	p.mu.Lock()
	p.paused++
	p.cancel()
	p.mu.Unlock()
	p.wg.Wait()
}

// Epoch is taken before reading the mail whose images are to be fetched; a
// Pause in between makes Load and Prefetch ignore it.
func (p *Proxy) Epoch() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.epoch
}

// Pause cancels all fetches, waits for them, and refuses new ones until resume,
// so that nothing is written while cached files are being deleted.
func (p *Proxy) Pause() (resume func()) {
	p.mu.Lock()
	p.paused++
	p.epoch++
	p.cancel()
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.mu.Unlock()
	p.wg.Wait()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.paused--
		p.epoch++
	}
}

// Sweep deletes every cache file in dir, markers and partial writes included,
// whose key is not in keep. Files not named by a key are left alone.
func Sweep(dir string, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		key, _, _ := strings.Cut(e.Name(), ".")
		if e.IsDir() || !isKey(key) || keep[key] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func isKey(s string) bool {
	return len(s) == 2*sha256.Size && strings.Trim(s, "0123456789abcdef") == ""
}

// Key is the cache name of an address.
func Key(u string) string {
	h := sha256.Sum256([]byte(u))
	return hex.EncodeToString(h[:])
}

// Read returns a cached image and its type. It never fetches.
func (p *Proxy) Read(key string) (data []byte, ctype string, ok bool) {
	if !isKey(key) {
		return nil, "", false
	}
	path := filepath.Join(p.dir, key)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now) // least recently used is evicted first
	ctype = sniff(data)
	return data, ctype, ctype != ""
}

// Status reports what is cached for an address.
func (p *Proxy) Status(u string) Status {
	path := filepath.Join(p.dir, Key(u))
	if _, err := os.Stat(path); err == nil {
		return Cached
	}
	if level, blank := p.marker(path); level != 0 && blank {
		return Blank
	}
	return Held
}

// Failed reports a still fresh record of a failed fetch at this level or above.
func (p *Proxy) Failed(u string, level Level) bool {
	l, blank := p.marker(filepath.Join(p.dir, Key(u)))
	return !blank && l >= level
}

// marker reads the record of a failed fetch, if still fresh.
func (p *Proxy) marker(path string) (Level, bool) {
	st, err := os.Stat(path + ".no")
	if err != nil {
		return 0, false
	}
	b, err := os.ReadFile(path + ".no")
	if err != nil || len(b) != 2 {
		return 0, false
	}
	blank := b[1] == 'b'
	ttl := failTTL
	if blank {
		ttl = blankTTL
	}
	if time.Since(st.ModTime()) > ttl {
		return 0, false
	}
	return Level(b[0] - '0'), blank
}

// start fetches u in the background unless that is pointless or under way, and
// returns a channel closed when it is settled (nil: already is).
func (p *Proxy) start(epoch uint64, u string, level Level, recipients []string, sem chan struct{}) <-chan struct{} {
	key := Key(u)
	path := filepath.Join(p.dir, key)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused > 0 || epoch != p.epoch {
		return nil
	}
	ctx := p.ctx
	if done := p.inflight[key]; done != nil {
		return done
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if failed, _ := p.marker(path); failed >= level || ctx.Err() != nil {
		return nil
	}
	done := make(chan struct{})
	p.inflight[key] = done
	p.wg.Add(1)
	go func() {
		defer func() {
			p.mu.Lock()
			delete(p.inflight, key)
			p.mu.Unlock()
			close(done)
			p.wg.Done()
		}()
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-ctx.Done():
			return
		}
		data, err := p.fetcher.fetch(ctx, level, u, recipients)
		switch {
		case ctx.Err() != nil:
		case err == nil:
			_ = os.Remove(path + ".no")
			p.write(path, data)
		case errors.Is(err, errBlank):
			p.write(path+".no", []byte{'0' + byte(level), 'b'})
		default:
			p.write(path+".no", []byte{'0' + byte(level), 'f'})
		}
	}()
	return done
}

// Load fetches the addresses not yet cached and waits at most wait for them;
// slower ones carry on and are there next time.
func (p *Proxy) Load(epoch uint64, urls []string, level Level, recipients []string, wait time.Duration) {
	var pending []<-chan struct{}
	for _, u := range urls {
		if done := p.start(epoch, u, level, recipients, p.sem); done != nil {
			pending = append(pending, done)
		}
	}
	timeout := time.After(wait)
	for _, done := range pending {
		select {
		case <-done:
		case <-timeout:
			return
		}
	}
}

// Prefetch fetches the addresses a few at a time and returns when done. Its
// limit is separate, so it does not delay a message being opened.
func (p *Proxy) Prefetch(ctx context.Context, epoch uint64, urls []string, level Level, recipients []string) {
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, u := range urls {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Go(func() {
			defer func() { <-sem }()
			if done := p.start(epoch, u, level, recipients, make(chan struct{}, 1)); done != nil {
				<-done
			}
		})
	}
	wg.Wait()
}

func (p *Proxy) write(path string, data []byte) {
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
		return
	}
	p.mu.Lock()
	p.size += int64(len(data))
	full := p.size > p.max
	p.mu.Unlock()
	if full {
		p.evict()
	}
}

// evict recounts the cache and deletes the least recently used files until it
// is under 90% of the cap.
func (p *Proxy) evict() {
	p.mu.Lock()
	defer p.mu.Unlock()
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return
	}
	var files []fs.FileInfo
	p.size = 0
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			files = append(files, info)
			p.size += info.Size()
		}
	}
	if p.size <= p.max {
		return
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range files {
		if p.size <= p.max/10*9 {
			return
		}
		if os.Remove(filepath.Join(p.dir, f.Name())) == nil {
			p.size -= f.Size()
		}
	}
}
