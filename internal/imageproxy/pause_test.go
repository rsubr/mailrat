package imageproxy

import "testing"

func TestPauseRefusesStaleFetches(t *testing.T) {
	p, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	before := p.Epoch()
	resume := p.Pause()
	during := p.Epoch()
	for _, e := range []uint64{before, during} {
		if p.start(e, "https://x.test/a.png", Secure, nil, p.sem) != nil {
			t.Fatal("started while paused")
		}
	}
	resume()
	for _, e := range []uint64{before, during} {
		if p.start(e, "https://x.test/a.png", Secure, nil, p.sem) != nil {
			t.Fatal("started with a stale epoch")
		}
	}
}
