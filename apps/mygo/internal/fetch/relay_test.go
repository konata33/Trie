package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// The relay answers a film it was given, range by range, as Fetch reads it from the film's own address: a part the
// server cuts, or the part cut from a whole a server sends; an open range is answered whole, read upstream a chunk at a
// time, a chunk whose connection dropped asked for again; anything else is not found.
func TestRelay(t *testing.T) {
	film := make([]byte, relayChunk+100)
	for i := range film {
		film[i] = byte(i)
	}
	ranges, drop := true, 0 // drop: the ask that fails, counting from 1
	var asked []string
	r, err := NewRelay(func() Fetch {
		return func(ctx context.Context, url string, _ func(string) bool, _ int) (*Response, error) {
			from, through, ok := RangeOf(ctx)
			asked = append(asked, fmt.Sprintf("%s %d-%d %v", url, from, through, ok))
			if len(asked) == drop {
				return nil, errors.New("http2: client connection lost")
			}
			if !ranges {
				return &Response{URL: url, Status: 200, Type: "video/mp4", Body: film}, nil
			}
			through = min(through, int64(len(film))-1)
			return &Response{URL: url, Status: 206, Type: "video/mp4", Body: film[from : through+1], Range: fmt.Sprintf("bytes %d-%d/%d", from, through, len(film))}, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	local, err := r.URL("https://cdn.example.com/uploads/reel.mp4")
	again, _ := r.URL("https://cdn.example.com/uploads/reel.mp4")
	if err != nil || local != again {
		t.Fatalf("%q %q %v", local, again, err)
	}
	get := func(url, rng string) (int, string, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", url, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Range"), body
	}
	status, cr, body := get(local, "bytes=0-1")
	if status != 206 || cr != fmt.Sprintf("bytes 0-1/%d", len(film)) || len(body) != 2 || asked[0] != "https://cdn.example.com/uploads/reel.mp4 0-1 true" {
		t.Fatalf("%d %q %d %v", status, cr, len(body), asked)
	}
	asked = nil
	status, cr, body = get(local, "bytes=50-")
	if status != 206 || cr != fmt.Sprintf("bytes 50-%d/%d", len(film)-1, len(film)) || len(body) != len(film)-50 || body[0] != 50 || body[len(body)-1] != film[len(film)-1] || len(asked) != 2 {
		t.Fatalf("an open range, answered whole a chunk at a time: %d %q %d bytes, asked %v", status, cr, len(body), asked)
	}
	// A connection dropped is asked again, before the answer starts and in its middle.
	for _, drop = range []int{1, 2} {
		asked = nil
		status, cr, body = get(local, "bytes=0-")
		if status != 206 || len(body) != len(film) || body[len(body)-1] != film[len(film)-1] || len(asked) != 3 {
			t.Fatalf("ask %d dropped: %d %q %d bytes, asked %v", drop, status, cr, len(body), asked)
		}
	}
	drop = 0
	ranges = false
	status, cr, body = get(local, fmt.Sprintf("bytes=%d-", relayChunk))
	if status != 206 || cr != fmt.Sprintf("bytes %d-%d/%d", relayChunk, len(film)-1, len(film)) || len(body) != 100 {
		t.Fatalf("cut from a whole: %d %q %d", status, cr, len(body))
	}
	if status, _, _ := get(r.base+"0123456789abcdef.mp4", "bytes=0-1"); status != 404 {
		t.Fatalf("another address: %d", status)
	}
	if _, err := r.URL("http://127.0.0.1:9/secret.mp4"); err == nil {
		t.Fatal("a private address was taken")
	}
}
