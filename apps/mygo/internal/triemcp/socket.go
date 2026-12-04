package triemcp

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"trie/internal/packstore"
)

// Trie mcp and the app talk over a Unix socket in the library's integration folder, like Xcode's mcpbridge: one call
// a connection, one line of JSON each way, the call's tool and arguments out and its result back.

const (
	socketName = "trie.sock"
	// dialWait is how long the relay tries to reach the app; relayWait how long it waits for an answer, under Codex's
	// 60 s for a tool call; answerWait how long the app gives a call, its preparations within it.
	dialWait   = 2 * time.Second
	relayWait  = 55 * time.Second
	answerWait = 50 * time.Second
	// maxCall is a call's line, its arguments a few hundred bytes; maxAnswer an answer's, a read's pictures under 1 MiB
	// and its text a few hundred KB.
	maxCall   = 1 << 20
	maxAnswer = 8 << 20
)

type request struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// SocketPath is where the app with the library in dataDir listens for its reader's agents: in the library's integration
// folder, or for a library folder too deep for the 103 bytes a socket's path holds on macOS, in the user's caches, by
// the folder's hash. The app and Trie mcp work it out alike.
// ponytail: a home folder itself too deep for the second leaves the socket unreachable; its agents hear Trie is not open.
func SocketPath(dataDir string) string {
	if path := filepath.Join(packstore.IntegrationDir(dataDir), socketName); len(path) <= 103 {
		return path
	}
	sum := sha1.Sum([]byte(filepath.Clean(dataDir)))
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Caches", "Trie", hex.EncodeToString(sum[:8])+".sock")
}

// Listen is the app's end of the socket, which only the reader's own programs can reach. A socket an earlier run left
// is removed first: one app has a library open at a time. Anything else at its path is left as it is and keeps the
// socket from opening, as does a folder for it that is a link elsewhere. Closing the listener removes the socket.
func Listen(dataDir string) (net.Listener, error) {
	path := SocketPath(dataDir)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(dir); err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a folder of its own", dir)
	}
	switch fi, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case fi.Mode().Type() != fs.ModeSocket:
		return nil, fmt.Errorf("%s is not a socket; it is left as it is", path)
	default:
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// Serve answers each call that comes to l with s, until l is closed.
func Serve(l net.Listener, s *Server) {
	for {
		conn, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond) // ponytail: a passing failure (too many files open) is waited out, not told
			continue
		}
		go s.serve(conn)
	}
}

// serve answers the one call on conn. The relay closes its end when its agent stops waiting, which ends the answer's
// wait; preparations go on, and what they make is kept.
func (s *Server) serve(conn net.Conn) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(dialWait))
	line, err := bufio.NewReader(io.LimitReader(conn, maxCall)).ReadBytes('\n')
	var r request
	if err != nil || json.Unmarshal(line, &r) != nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	go func() {
		var b [1]byte
		conn.Read(b[:])
		cancel()
	}()
	data, err := json.Marshal(s.Answer(ctx, r.Tool, r.Arguments))
	if err != nil {
		data, _ = json.Marshal(failure("Trie could not write its answer: %v", err))
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	conn.Write(append(data, '\n'))
}

// ask hands one call to the app listening on sock and gives its answer, or what went wrong as the agent should hear it.
// A call larger than the app reads is refused here, by its size as sent.
func ask(ctx context.Context, sock, tool string, args json.RawMessage) *mcp.CallToolResult {
	data, _ := json.Marshal(request{Tool: tool, Arguments: args})
	if len(data)+1 > maxCall {
		return failure("This call is too large for Trie: its arguments come to %d KB as JSON, and Trie takes calls of at "+
			"most %d KB. Ask again with fewer or shorter targets, pictures or words.", len(data)>>10, maxCall>>10)
	}
	conn, err := (&net.Dialer{Timeout: dialWait}).DialContext(ctx, "unix", sock)
	if err != nil {
		return failure(notOpen)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(relayWait))
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return failure(notOpen)
	}
	line, err := bufio.NewReader(io.LimitReader(conn, maxAnswer)).ReadBytes('\n')
	var ne net.Error
	switch {
	case errors.As(err, &ne) && ne.Timeout():
		return failure("Trie did not answer within %d seconds. Ask again in a moment.", int(relayWait/time.Second))
	case err != nil:
		return failure("Trie stopped before it answered; it may have quit. Ask the reader to open Trie, then try again.")
	}
	var res mcp.CallToolResult
	if err := json.Unmarshal(line, &res); err != nil {
		return failure("Trie's answer cannot be read: %v", err)
	}
	return &res
}
