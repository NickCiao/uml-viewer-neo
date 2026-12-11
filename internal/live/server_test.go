package live

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const pageHTML = `<!doctype html><html><head><title>shop</title></head><body><script>"<body>"</script></body></html>`

func get(t *testing.T, s *Server, url string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	return w
}

func TestServesThePageSayingWhereToHearOfTheScansAfterIt(t *testing.T) {
	s := NewServer()
	s.Show([]byte(pageHTML), []byte(`{"repo":"shop"}`))
	for _, path := range []string{"/", "/index.html"} {
		w := get(t, s, "http://127.0.0.1:8658"+path)
		body := w.Body.String()
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: status %d, type %q", path, w.Code, w.Header().Get("Content-Type"))
		}
		follow := `<body data-live="events" data-scan="` + s.shown.id + `">`
		if strings.Count(body, follow) != 1 || strings.Count(body, "<body>") != 1 || !strings.HasSuffix(body, `<script>"<body>"</script></body></html>`) {
			t.Errorf("%s: served %s\nwant the page with its body tag, and only that, saying %s", path, body, follow)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the page may be kept (Cache-Control %q); a kept one would show an old scan", path, w.Header().Get("Cache-Control"))
		}
	}
	if w := get(t, s, "http://127.0.0.1:8658/data.json"); w.Code != 404 {
		t.Errorf("another path: status %d, want 404", w.Code)
	}
}

func TestWhatIsServedIsNeverKeptNorLentToAnotherSite(t *testing.T) {
	s := NewServer()
	s.Show([]byte(pageHTML), []byte(`{}`))
	for _, path := range []string{"/", "/events?since=" + s.shown.id, "/nothing"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:8658"+path, nil)
		ctx, cancel := contextDone(r)
		cancel() // the stream ends at once; its headers are what is asked
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r.WithContext(ctx))
		for name, want := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Cross-Origin-Resource-Policy": "same-origin",
		} {
			if got := w.Header().Get(name); got != want {
				t.Errorf("%s: %s is %q, want %q", path, name, got, want)
			}
		}
	}
}

func TestOnlyShows(t *testing.T) {
	s := NewServer()
	s.Show([]byte(pageHTML), []byte(`{}`))
	for method, want := range map[string]int{"GET": 200, "HEAD": 200, "POST": 405, "PUT": 405, "DELETE": 405} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(method, "http://127.0.0.1:8658/", nil))
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", method, w.Code, want)
		}
	}
}

func TestTheMarkOfAScanIsOfItsData(t *testing.T) {
	s := NewServer()
	s.Show([]byte(pageHTML), []byte(`{"repo":"shop"}`))
	first := s.shown.id
	s.Show([]byte(pageHTML), []byte(`{"repo":"shop","modules":[]}`))
	second := s.shown.id
	s.Show([]byte("<body>another page</body>"), []byte(`{"repo":"shop"}`))
	if first == "" || second == first || s.shown.id != first {
		t.Errorf("marks %q, %q and %q: want the same for the same data and another for other data", first, second, s.shown.id)
	}
}

func TestAnswersOnlyRequestsMadeToThisMachine(t *testing.T) {
	s := NewServer()
	s.Show([]byte(pageHTML), []byte(`{}`))
	for host, want := range map[string]int{
		"127.0.0.1:8658": 200, "localhost:8658": 200, "localhost": 200, "[::1]:8658": 200, "LocalHost:8658": 200,
		"evil.example:8658": 403, "evil.example": 403, "127.0.0.1.evil.example:8658": 403, "10.0.0.7:8658": 403,
		"localhost.evil.example:8658": 403, "localhost.evil.example": 403, "": 403, ":8658": 403,
	} {
		for _, path := range []string{"/", "/events?since=" + s.shown.id} {
			r := httptest.NewRequest("GET", "http://127.0.0.1:8658"+path, nil)
			r.Host = host
			ctx, cancel := contextDone(r)
			cancel() // the stream ends at once; its status is what is asked
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r.WithContext(ctx))
			if w.Code != want {
				t.Errorf("a request for %s to %s: status %d, want %d", path, host, w.Code, want)
			}
		}
	}
}

// serving is the server on a port of this machine, closed when the test is
// over and its streams have been.
func serving(t *testing.T, s *Server) *httptest.Server {
	web := httptest.NewServer(s)
	t.Cleanup(web.Close)
	return web
}

// stream opens the server's events as a page would, and returns a function
// that reads the next event: its name, its id and its data.
func stream(t *testing.T, url string, lastID string) func() (name, id, data string) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events: status %d, type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	events := make(chan [3]string)
	go func() {
		var e [3]string
		lines := bufio.NewScanner(res.Body)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			field, value, _ := strings.Cut(lines.Text(), ": ")
			switch field {
			case "event":
				e[0] = value
			case "id":
				e[1] = value
			case "data":
				e[2] = value
			case "":
				events <- e
				e = [3]string{}
			}
		}
	}()
	return func() (string, string, string) {
		t.Helper()
		select {
		case e := <-events:
			return e[0], e[1], e[2]
		case <-time.After(5 * time.Second):
			t.Fatal("no event came")
			return "", "", ""
		}
	}
}

func TestAPageIsToldOfEachScanItDoesNotHold(t *testing.T) {
	s := NewServer()
	web := serving(t, s)
	s.Show([]byte(pageHTML), []byte(`{"scan":1}`))
	first := s.shown.id

	// A page that holds the scan shown is told nothing until there is another.
	next := stream(t, web.URL+"/events?since="+first, "")
	s.Show([]byte(pageHTML), []byte(`{"scan":2}`))
	second := s.shown.id
	if name, id, data := next(); name != "page" || id != second || data != `{"scan":2}` {
		t.Errorf("after another scan: event %q, id %q, data %s; want page, %s and the second scan's data", name, id, data, second)
	}

	// A page that holds an older scan, or says nothing, is told the one shown at once.
	for _, since := range []string{"?since=" + first, ""} {
		if name, id, data := stream(t, web.URL+"/events"+since, "")(); name != "page" || id != second || data != `{"scan":2}` {
			t.Errorf("events%s: event %q, id %q, data %s; want the scan shown", since, name, id, data)
		}
	}

	// Back after a break, a page holds the last scan it was sent, whatever it was served with.
	back := stream(t, web.URL+"/events?since="+first, second)
	s.Show([]byte(pageHTML), []byte(`{"scan":3}`))
	if _, _, data := back(); data != `{"scan":3}` {
		t.Errorf("back after a break holding the second scan: sent %s first, want the third scan", data)
	}
}

func TestAPageIsToldWhenAScanFailsAndWhenThatIsOver(t *testing.T) {
	s := NewServer()
	web := serving(t, s)
	s.Show([]byte(pageHTML), []byte(`{"scan":1}`))
	next := stream(t, web.URL+"/events?since="+s.shown.id, "")

	s.Fail("policy.toml: line 3:\n\"omit\" is no list")
	if name, _, data := next(); name != "problem" || data != `"policy.toml: line 3:\n\"omit\" is no list"` {
		t.Errorf("after a failed scan: event %q with %s; want problem with the reason as JSON on one line", name, data)
	}
	if got := get(t, s, "http://localhost/").Body.String(); !strings.Contains(got, `data-scan="`+s.shown.id+`"`) {
		t.Error("after a failed scan the last good page is no longer served")
	}

	// A page that opens while the scan is failing is told so too.
	if name, _, data := stream(t, web.URL+"/events?since="+s.shown.id, "")(); name != "problem" || !strings.Contains(data, "is no list") {
		t.Errorf("a page opened during the failure: event %q with %s; want the problem", name, data)
	}

	s.Show([]byte(pageHTML), []byte(`{"scan":2}`))
	if name, _, data := next(); name != "page" || data != `{"scan":2}` {
		t.Errorf("after the next good scan: event %q with %s; want the page", name, data)
	}
	if name, _, data := next(); name != "problem" || data != `""` {
		t.Errorf("then: event %q with %s; want an empty problem, to say it is over", name, data)
	}
}

func contextDone(r *http.Request) (ctx context.Context, cancel context.CancelFunc) {
	return context.WithCancel(r.Context())
}
