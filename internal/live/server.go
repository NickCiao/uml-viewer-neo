package live

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
)

// Server serves the page of the last scan, and tells every open copy of it
// when there is another, or when a scan failed. It answers only requests
// made to this machine by name: a page on another site cannot read it.
type Server struct {
	mu      sync.Mutex
	shown   scan
	changed chan struct{} // closed, and made anew, each time shown changes
}

// scan is what the server has to show: a page, the same as data, and what
// went wrong with the scan after it, if one did.
type scan struct {
	html, data []byte
	id         string // a mark of the data, by which a page says which scan it holds
	problem    string
}

// body is the place in a page where the server says how to follow it.
var body = []byte("<body>")

// NewServer is a server with nothing to show yet.
func NewServer() *Server {
	return &Server{changed: make(chan struct{})}
}

// Show gives the server another scan: its page, and the page's data as
// JSON on one line. The page it serves from then on says where to hear of
// the scans after this one, and which scan it holds itself.
func (s *Server) Show(html, data []byte) {
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:8])
	follow := []byte(fmt.Sprintf(`<body data-live="events" data-scan="%s">`, id))
	s.change(func(shown *scan) {
		*shown = scan{html: bytes.Replace(html, body, follow, 1), data: data, id: id}
	})
}

// Fail says the scan after the one shown went wrong. The page stays.
func (s *Server) Fail(problem string) {
	s.change(func(shown *scan) { shown.problem = problem })
}

func (s *Server) change(to func(*scan)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	to(&s.shown)
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Server) now() (scan, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shown, s.changed
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// What is served is for the page itself: no other site may take it in
	// as a script or a picture, or have it read as another kind of thing.
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case !local(r.Host):
		http.Error(w, "umlv serves this machine only", http.StatusForbidden)
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "umlv only shows", http.StatusMethodNotAllowed)
	case r.URL.Path == "/" || r.URL.Path == "/index.html":
		shown, _ := s.now()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(shown.html)
	case r.URL.Path == "/events":
		s.events(w, r)
	default:
		http.NotFound(w, r)
	}
}

// local is whether a request names this machine as its host. A page from
// elsewhere that has a name of its own pointed here is turned away by it.
func local(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

// events streams what changes to one open page for as long as it listens:
// a "page" event with the data of each scan it does not hold yet, and a
// "problem" event when a scan fails, and an empty one when that is over.
// The page says which scan it holds: the one it was served with, or after
// a break the last one it was sent.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	held := r.Header.Get("Last-Event-ID")
	if held == "" {
		held = r.URL.Query().Get("since")
	}
	problem := ""
	for {
		shown, changed := s.now()
		if shown.id != held {
			held = shown.id
			fmt.Fprintf(w, "event: page\nid: %s\ndata: %s\n\n", held, shown.data)
		}
		if shown.problem != problem {
			problem = shown.problem
			said, _ := json.Marshal(problem)
			fmt.Fprintf(w, "event: problem\ndata: %s\n\n", said)
		}
		http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		}
	}
}
