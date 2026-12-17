package web

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed templates/*.html static
var files embed.FS

// loadTemplates разбирает шаблоны с автообнаружением страниц:
//   - layout.html — базовый каркас (обязателен);
//   - файлы templates/_*.html — общие partials (подключаются во все страницы);
//   - остальные templates/<name>.html — страницы, доступные через s.render(w, "<name>", data).
//
// Новая страница = новый файл templates/<name>.html; регистрировать её
// в этом месте не нужно. Clone() обязателен: ParseFS мутирует получатель,
// без клона все страницы перезаписали бы общее определение "content".
func (s *Server) loadTemplates(funcs template.FuncMap) error {
	base, err := template.New("layout.html").Funcs(funcs).ParseFS(files, "templates/layout.html")
	if err != nil {
		return err
	}
	names, err := fs.Glob(files, "templates/*.html")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var partials []string
	for _, p := range names {
		baseName := path.Base(p)
		if strings.HasPrefix(baseName, "_") {
			partials = append(partials, p)
		}
	}
	for _, p := range names {
		baseName := path.Base(p)
		if baseName == "layout.html" || strings.HasPrefix(baseName, "_") {
			continue
		}
		page := strings.TrimSuffix(baseName, ".html")
		clone, err := template.Must(base.Clone()).ParseFS(files, _join(partials, p)...)
		if err != nil {
			return fmt.Errorf("template %s: %w", page, err)
		}
		s.pages[page] = clone
	}
	return nil
}

func _join(partials []string, page string) []string {
	out := make([]string, 0, len(partials)+1)
	out = append(out, partials...)
	out = append(out, page)
	return out
}
