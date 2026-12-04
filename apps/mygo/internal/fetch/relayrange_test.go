package fetch

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
)

// The relay takes a part the film's server answers when it is a part from where it was asked: of the same film (its
// total) as the first part, with as many bytes as it says. It may end before or after where it was asked to, and the
// next part is asked from where it ends. Another first part fails the answer; a later one ends it short, as a part that
// fails does.
func TestRelayChecksEveryPart(t *testing.T) {
	const total = relayFirst + 10
	film := append(bytes.Repeat([]byte("a"), relayFirst), bytes.Repeat([]byte("b"), 10)...)
	// part is the film from at to end, as a server keeping ranges answers it.
	part := func(at, end int64) *Response {
		end = min(end, total-1)
		return &Response{Status: 206, Type: "video/mp4", Range: fmt.Sprintf("bytes %d-%d/%d", at, end, total), Body: film[at : end+1]}
	}
	// later is part, but for the parts after the first, as change has them.
	later := func(change func(r *Response)) func(at, end int64) *Response {
		return func(at, end int64) *Response {
			r := part(at, end)
			if at > 0 {
				change(r)
			}
			return r
		}
	}
	// first is part, but for the first, as change has it.
	first := func(change func(r *Response)) func(at, end int64) *Response {
		return func(at, end int64) *Response {
			r := part(at, end)
			if at == 0 {
				change(r)
			}
			return r
		}
	}
	for _, tc := range []struct {
		name   string
		answer func(at, end int64) *Response // the server's answer to the part asked from at to end
		status int                           // the relay's
		body   []byte                        // what the relay sends
	}{
		{"the parts asked for", part, 206, film},
		{"parts shorter than asked", func(at, end int64) *Response { return part(at, min(end, at+64<<10-1)) }, 206, film},
		{"a part with the rest of the film", func(at, _ int64) *Response { return part(at, total-1) }, 206, film},
		{"a later part from elsewhere", later(func(r *Response) { *r = *part(0, 9) }), 206, film[:relayFirst]},
		{"a later part of another film", later(func(r *Response) {
			r.Range = fmt.Sprintf("bytes %d-%d/%d", relayFirst, total-1, total+1)
		}), 206, film[:relayFirst]},
		{"a later part short of what it says", later(func(r *Response) { r.Body = r.Body[:len(r.Body)-1] }), 206, film[:relayFirst]},
		{"a first part from elsewhere", first(func(r *Response) { r.Range = fmt.Sprintf("bytes 1-%d/%d", relayFirst, total) }), 502, nil},
		{"a first part short of what it says", first(func(r *Response) { r.Body = r.Body[1:] }), 502, nil},
	} {
		relay := &Relay{films: map[string]string{"token": "https://writer.example/film.mp4"}, get: func() Fetch {
			return func(ctx context.Context, _ string, _ func(string) bool, _ int) (*Response, error) {
				at, end, _ := RangeOf(ctx)
				return tc.answer(at, end), nil
			}
		}}
		req := httptest.NewRequest("GET", "/film/token.mp4", nil)
		req.Header.Set("Range", "bytes=0-")
		rec := httptest.NewRecorder()
		relay.serve(rec, req)
		if rec.Code != tc.status || !bytes.Equal(rec.Body.Bytes(), tc.body) {
			t.Errorf("%s: %d with %d bytes, want %d with %d", tc.name, rec.Code, rec.Body.Len(), tc.status, len(tc.body))
		}
	}
}
