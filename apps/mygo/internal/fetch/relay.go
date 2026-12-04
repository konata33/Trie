package fetch

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// relayChunk is the most the relay asks of a film's server at once, so that each request stays within Fetch's time;
// relayFirst the most for the first part of an answer, which the player waits for before it has anything.
const (
	relayChunk = 4 * 1024 * 1024
	relayFirst = 1024 * 1024
)

// relayPauses are the pauses before a part that failed is asked for again.
var relayPauses = []time.Duration{400 * time.Millisecond, 1200 * time.Millisecond}

// relayWhole is the most a film may be whose server answers no ranges and sends it whole.
const relayWhole = 64 * 1024 * 1024

var (
	rangeHeader  = regexp.MustCompile(`^bytes=(\d+)-(\d*)$`)
	contentRange = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+)$`)
)

// Relay lets a player that reaches the network itself (the system's media framework) read films through this package
// instead: it listens on the loopback address and answers, for each film it was given, the ranges the player asks for
// with what Fetch reads from the film's own address. It answers no other address, so it is no way out for anything
// else on the machine.
type Relay struct {
	get  func() Fetch
	base string
	srv  *http.Server

	mu    sync.Mutex
	films map[string]string // token → the film's own address
}

// NewRelay starts a relay that reads with get, a fresh Fetch for each answer.
func NewRelay(get func() Fetch) (*Relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{get: get, base: "http://" + ln.Addr().String() + "/film/", films: map[string]string{}}
	r.srv = &http.Server{Handler: http.HandlerFunc(r.serve), ReadHeaderTimeout: 10 * time.Second}
	go r.srv.Serve(ln)
	return r, nil
}

// URL is where the relay answers for the film at remote, a public address; the same film has the same URL.
func (r *Relay) URL(remote string) (string, error) {
	u, err := PublicURL(remote)
	if err != nil {
		return "", err
	}
	href := u.Href()
	ext := strings.ToLower(path.Ext(u.Pathname()))
	if ext != ".mov" && ext != ".m4v" {
		ext = ".mp4" // the system's player tells a file's kind by its name
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for token, film := range r.films {
		if film == href {
			return r.base + token + ext, nil
		}
	}
	b := make([]byte, 16)
	rand.Read(b)
	token := hex.EncodeToString(b)
	r.films[token] = href
	return r.base + token + ext, nil
}

// Close stops the relay.
func (r *Relay) Close() error { return r.srv.Close() }

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	token := strings.TrimPrefix(req.URL.Path, "/film/")
	token = strings.TrimSuffix(token, path.Ext(token))
	r.mu.Lock()
	remote := r.films[token]
	r.mu.Unlock()
	switch {
	case remote == "":
		http.NotFound(w, req)
		return
	case req.Method != http.MethodGet && req.Method != http.MethodHead:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	from, through := int64(0), int64(-1) // -1: to the end
	if m := rangeHeader.FindStringSubmatch(req.Header.Get("Range")); m != nil {
		from, _ = strconv.ParseInt(m[1], 10, 64)
		if m[2] != "" {
			through, _ = strconv.ParseInt(m[2], 10, 64)
		}
	}
	// last is where the part from at ends: at most relayChunk of the film (relayFirst at from), up to through.
	last := func(at int64) int64 {
		end := at + relayChunk - 1
		if at == from {
			end = at + relayFirst - 1
		}
		if through >= 0 && through < end {
			end = through
		}
		return end
	}
	// part reads the film's part from at on. One that fails is asked for again after each of relayPauses while the
	// player waits: a server or a proxy on the way drops a connection now and then, and a player answered with an
	// error gives the film up without a word.
	part := func(at int64) (res *Response, err error) {
		for try := 0; ; try++ {
			res, err = r.get()(WithRange(req.Context(), at, last(at)), remote, func(string) bool { return true }, relayWhole)
			if err == nil || try == len(relayPauses) {
				return res, err
			}
			select {
			case <-time.After(relayPauses[try]):
			case <-req.Context().Done():
				return nil, err
			}
		}
	}
	res, err := part(from)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	h := w.Header()
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Type", cmpOr(res.Type, "video/mp4"))
	var total int64
	switch {
	case res.Status == 206:
		// Not a part from where it was asked, it fails the answer, as a part that fails does.
		if total = partOf(res, from); total < 0 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
	case res.Status == 200:
		// A server that keeps no ranges sent the film whole: the part asked for is cut from it.
		total = int64(len(res.Body))
		if from >= total {
			h.Set("Content-Range", "bytes */"+strconv.FormatInt(total, 10))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		res.Body = res.Body[from:]
	default:
		if res.Range != "" {
			h.Set("Content-Range", res.Range)
		}
		w.WriteHeader(cmpStatus(res.Status))
		return
	}
	if through < 0 || through >= total {
		through = total - 1
	}
	// The whole range asked for is answered, as a player expects, a chunk at a time: each its own request upstream,
	// within Fetch's time, written as it comes. A player that goes elsewhere closes the request, which ends this.
	h.Set("Content-Range", "bytes "+strconv.FormatInt(from, 10)+"-"+strconv.FormatInt(through, 10)+"/"+strconv.FormatInt(total, 10))
	h.Set("Content-Length", strconv.FormatInt(through-from+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	if req.Method == http.MethodHead {
		return
	}
	at := from
	for {
		body := res.Body
		if n := through - at + 1; int64(len(body)) > n {
			body = body[:n]
		}
		if len(body) == 0 {
			return
		}
		if _, err := w.Write(body); err != nil {
			return
		}
		at += int64(len(body))
		if at > through || res.Status == 200 {
			return
		}
		if res, err = part(at); err != nil || partOf(res, at) != total {
			return // the answer ends short; the player asks again from where it stopped
		}
	}
}

// partOf is the size of the film res is a part of, when it is a part from at: a 206 whose Content-Range starts at at
// and ends within the film, and whose body holds all it says; -1 otherwise. It may end before or after where it was
// asked to (a server that sends less at once, or the rest of the film): the next part is asked from where it ends.
func partOf(res *Response, at int64) int64 {
	m := contentRange.FindStringSubmatch(res.Range)
	if res.Status != 206 || m == nil {
		return -1
	}
	first, err1 := strconv.ParseInt(m[1], 10, 64)
	final, err2 := strconv.ParseInt(m[2], 10, 64)
	total, err3 := strconv.ParseInt(m[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || first != at || final < first || final >= total || int64(len(res.Body)) != final-first+1 {
		return -1
	}
	return total
}

// cmpStatus is an upstream status to pass on, a server error for none.
func cmpStatus(status int) int {
	if status < 100 {
		return http.StatusBadGateway
	}
	return status
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
