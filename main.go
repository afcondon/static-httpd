// static-httpd — a single-binary static file server for the polyglot site.
//
// Replaces `python3 -m http.server` / `npx serve` in the dev + deploy fixtures.
// The point is dependency removal on the target box: this compiles to one static
// Go binary with no runtime — no python version/PATH/permissions drift, no node
// fetch. Plain stdlib `http.FileServer` already handles content-types, byte
// ranges, conditional GET (If-Modified-Since / ETag), directory index.html and
// path-traversal safety, so there is nothing to reinvent.
//
// Build:  go build -o static-httpd main.go
// Run:    ./static-httpd -port 3040 -root /abs/path/to/site/public
//
// Single file, stdlib only — `go build main.go` needs no go.mod.
package main

import (
	"flag"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	port := flag.Int("port", 8080, "TCP port to listen on")
	root := flag.String("root", ".", "directory to serve")
	spa := flag.Bool("spa", false, "single-page-app fallback: serve index.html for paths that don't resolve to a file")
	flag.Parse()

	// Allow PORT/ROOT from the environment too, so a launcher can pass either
	// way (flags win if both are given).
	if v := os.Getenv("PORT"); v != "" && !flagSet("port") {
		if p, err := strconv.Atoi(v); err == nil {
			*port = p
		}
	}
	if v := os.Getenv("ROOT"); v != "" && !flagSet("root") {
		*root = v
	}

	abs, err := filepath.Abs(*root)
	if err != nil {
		log.Fatalf("static-httpd: bad root %q: %v", *root, err)
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		log.Fatalf("static-httpd: root is not a directory: %s", abs)
	}

	// A couple of extensions older Go releases miss; harmless to assert.
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".mjs", "text/javascript")

	fs := http.FileServer(http.Dir(abs))
	handler := withLogging(serveOr(abs, *spa, fs))

	addr := ":" + strconv.Itoa(*port)
	log.Printf("static-httpd: serving %s on %s (spa=%v)", abs, addr, *spa)
	srv := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

// serveOr serves real files via the FileServer; with -spa, a request that does
// NOT map to an existing file falls back to index.html (so client-routed deep
// links work). Without -spa it's a plain FileServer (the site uses hash routing,
// so that's the default).
func serveOr(root string, spa bool, fs http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if spa {
			p := filepath.Join(root, filepath.Clean(r.URL.Path))
			if fi, err := os.Stat(p); err != nil || fi.IsDir() && r.URL.Path != "/" {
				if _, err := os.Stat(filepath.Join(root, "index.html")); err == nil {
					http.ServeFile(w, r, filepath.Join(root, "index.html"))
					return
				}
			}
		}
		fs.ServeHTTP(w, r)
	})
}

// withLogging is a minimal access log: method, path, status, duration. Enough
// to see the dev server working; not a structured-logging dependency.
func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		log.Printf("%s %s -> %d (%s)", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func flagSet(name string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}
