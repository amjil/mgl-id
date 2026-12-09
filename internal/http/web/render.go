package web

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"sync"

	mw "github.com/amjil/mgl-id/internal/http/middleware"
)

//go:embed templates/*.html
var files embed.FS

var (
	cacheMu sync.Mutex
	cache   = map[string]*template.Template{}
)

type PageData struct {
	Title         string
	User          any
	Flash         string
	Error         string
	Form          map[string]string
	Data          any
	Issuer        string
	Active        string
	CurrentSessID string
	AdminShell    bool
	CSRFToken     string
}

func Render(w http.ResponseWriter, r *http.Request, name string, data PageData) {
	if data.CSRFToken == "" && r != nil {
		data.CSRFToken = mw.CSRFTokenFrom(r.Context())
	}
	t, err := get(name)
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

func get(name string) (*template.Template, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if t, ok := cache[name]; ok {
		return t, nil
	}
	t, err := template.New(name).Funcs(template.FuncMap{
		"eq": func(a, b string) bool { return a == b },
	}).ParseFS(files, "templates/layout.html", "templates/"+name)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", name, err)
	}
	cache[name] = t
	return t, nil
}
