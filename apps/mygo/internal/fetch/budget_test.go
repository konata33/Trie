package fetch

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// The transport's own retries count toward the budget: a kept connection that dies with the second request makes the
// transport send it again on a fresh one, which a budget of two does not allow. Over HTTP/2, two reads are two
// requests.
func TestRetriesCountTowardBudget(t *testing.T) {
	var received atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if received.Add(1) == 2 {
			if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
				c.Close() // unanswered
			}
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	tr := newTransport(nil, dial)
	defer tr.CloseIdleConnections()
	c := &Client{limit: 2, timeout: time.Second, resolve: google, transport: tr}
	if _, err := c.Fetch(context.Background(), "http://writer.example/one", anywhere, MaxBytes); err != nil {
		t.Fatal(err)
	}
	_, err := c.Fetch(context.Background(), "http://writer.example/two", anywhere, MaxBytes)
	fails(t, err, "请求太多")
	if n := received.Load(); n != 2 {
		t.Fatalf("a budget of 2 sent %d requests", n)
	}

	w := startWire(t, true)
	c = w.client(2, time.Second, google)
	for i, want := range []string{"", "", "请求太多"} {
		_, err := c.Fetch(context.Background(), "https://writer.example/", anywhere, MaxBytes)
		if want == "" && err != nil || want != "" && err == nil {
			t.Fatalf("HTTP/2 read %d: %v", i, err)
		}
	}
	if w.calls() != 2 {
		t.Fatalf("HTTP/2: %d requests", w.calls())
	}
}
