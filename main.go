// static-httpd — a single-binary static file server.
//
// It began as the polyglot site's file server, replacing `python3 -m
// http.server` / `npx serve` (that site is retired, 2026-12-12). It now serves
// the Atlantis rig's one origin (:3023) and Minard's frontend. The point is
// dependency removal on the target box: one static Go binary with no runtime,
// so no python version/PATH/permissions drift and no node fetch. Plain stdlib
// `http.FileServer` already handles content-types, byte ranges, conditional
// GET (If-Modified-Since / ETag), directory index.html and path-traversal
// safety, so there is nothing to reinvent.
//
// Build:  go build -o static-httpd .
// Run:    ./static-httpd -port 3040 -root /abs/path/to/public
//
// Several apps on one origin (the Atlantis pages share localStorage and
// BroadcastChannel only within one origin, and the port is part of it):
//
//	./static-httpd -port 3023 -root triggerfish/public \
//	  -mount /conspicillum/=conspicillum/public \
//	  -proxy /api/=http://localhost:3029 -proxy /quadrat.=http://localhost:3029
//
// -mount serves a directory under a path prefix, the prefix stripped. -proxy
// passes any path starting with the prefix to another server, the path kept
// whole, so a page that fetches absolute "/api/..." still reaches its backend.
//
// Single file, stdlib only; `go build main.go` works without the go.mod too.
package main

import (
	"flag"
	"log"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// pairs is a repeatable "prefix=target" flag.
type pairs [][2]string

func (p *pairs) String() string { return "" }

func (p *pairs) Set(v string) error {
	k, t, ok := strings.Cut(v, "=")
	if !ok || !strings.HasPrefix(k, "/") {
		return &flagErr{v}
	}
	*p = append(*p, [2]string{k, t})
	return nil
}

type flagErr struct{ v string }

func (e *flagErr) Error() string { return "want /prefix=target, got " + e.v }

func main() {
	port := flag.Int("port", 8080, "TCP port to listen on")
	root := flag.String("root", ".", "directory to serve")
	spa := flag.Bool("spa", false, "single-page-app fallback: serve index.html for paths that don't resolve to a file")
	var mounts, proxies pairs
	flag.Var(&mounts, "mount", "serve a directory under a path prefix: /prefix/=dir (repeatable)")
	flag.Var(&proxies, "proxy", "pass paths starting with a prefix to a server, path kept: /prefix=http://host:port (repeatable)")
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
	mux := http.NewServeMux()
	mux.Handle("/", serveOr(abs, *spa, fs))
	for _, m := range mounts {
		dir, err := filepath.Abs(m[1])
		if err != nil {
			log.Fatalf("static-httpd: bad mount %q: %v", m[1], err)
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			log.Fatalf("static-httpd: mount is not a directory: %s", dir)
		}
		prefix := strings.TrimSuffix(m[0], "/") + "/"
		mux.Handle(prefix, http.StripPrefix(strings.TrimSuffix(prefix, "/"), http.FileServer(http.Dir(dir))))
		log.Printf("static-httpd: mount %s -> %s", prefix, dir)
	}
	handler := withLogging(withProxies(proxies, revalidate(mux)))

	// A proxied request (a card write, a harvest) can outlast any fixed write
	// deadline, so there is none when this server fronts another.
	write := 60 * time.Second
	if len(proxies) > 0 {
		write = 0
	}

	addr := ":" + strconv.Itoa(*port)
	log.Printf("static-httpd: serving %s on %s (spa=%v)", abs, addr, *spa)
	srv := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: write,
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

// withProxies sends a request whose path starts with a proxy prefix to that
// proxy's server, unchanged; everything else goes to next. The first matching
// prefix wins, in the order given.
func withProxies(proxies pairs, next http.Handler) http.Handler {
	type route struct {
		prefix string
		proxy  *httputil.ReverseProxy
	}
	var routes []route
	for _, p := range proxies {
		u, err := url.Parse(p[1])
		if err != nil || u.Host == "" {
			log.Fatalf("static-httpd: bad proxy target %q", p[1])
		}
		rp := httputil.NewSingleHostReverseProxy(u)
		// Stream at once: an audio or peaks response should not wait for a buffer.
		rp.FlushInterval = -1
		routes = append(routes, route{p[0], rp})
		log.Printf("static-httpd: proxy %s* -> %s", p[0], u)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, rt := range routes {
			if strings.HasPrefix(r.URL.Path, rt.prefix) {
				rt.proxy.ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// revalidate makes a browser ask before reusing a file it holds. With only
// Last-Modified and no Cache-Control a browser may reuse a file for a tenth of
// its age without asking, so a page could run a fresh bundle against a stale
// module beside it (a geode-web pull, 2026-12-11). Asking costs a 304; the
// proxied apps set their own headers, so this wraps the files alone.
func revalidate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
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
