package webexport

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type location struct {
	path, prefix string
}

// BrowserPreview keeps an origin for the lifetime of the authoring window.
// Each Open replaces the files exposed by that origin.
type BrowserPreview struct {
	server  *http.Server
	address string
	current atomic.Pointer[location]
}

func (p *BrowserPreview) Open(path string) (string, error) {
	if current := p.current.Load(); current != nil && current.path == path {
		return "http://" + p.address + current.prefix, nil
	}
	if p.server == nil {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		p.address = listener.Addr().String()
		server := &http.Server{Handler: http.HandlerFunc(p.serve), ReadHeaderTimeout: 5 * time.Second}
		p.server = server
		go func() { _ = server.Serve(listener) }()
	}
	target := &location{path: path, prefix: "/" + id() + "/"}
	p.current.Store(target)
	return "http://" + p.address + target.prefix, nil
}

func (p *BrowserPreview) Clear() { p.current.Store(nil) }

func (p *BrowserPreview) Close() {
	p.Clear()
	if p.server != nil {
		_ = p.server.Close()
		p.server = nil
	}
}

func (p *BrowserPreview) serve(w http.ResponseWriter, r *http.Request) {
	if r.Host != p.address || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	target := p.current.Load()
	if target == nil {
		http.NotFound(w, r)
		return
	}
	path, hasPrefix := strings.CutPrefix(r.URL.Path, target.prefix)
	if !hasPrefix {
		http.NotFound(w, r)
		return
	}
	if path == "" {
		path = "index.html"
	}
	if !localAsset(path) {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(target.path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if path == "manifest.json" {
		data, err := root.ReadFile(path)
		var values map[string]any
		if err != nil || json.Unmarshal(data, &values) != nil || values == nil {
			http.NotFound(w, r)
			return
		}
		values["preview"] = true
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(values)
		}
		return
	}
	file, err := root.Open(filepath.FromSlash(path))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".wasm":
		w.Header().Set("Content-Type", "application/wasm")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}
