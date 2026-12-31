package extract

import (
	"bufio"
	"bytes"
	"cmp"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"iter"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"go.kenn.io/go2tla/internal/process"
)

// A binary built with -trimpath has no embedded GOROOT. Ask the Go
// command that supplies the export data where its sources are.
var goRoot = sync.OnceValue(func() string {
	if root := runtime.GOROOT(); root != "" {
		return root
	}
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
})

// moduleSource shares the module location, syntax and positions in one
// lowering. Each operand keeps its own certifier and budget.
type moduleSource struct {
	writes     map[operandKey]string
	fields     map[operandKey][][]string
	located    bool
	modulePath string
	// Match file names against root as given in the package's source
	// positions. Look up callees by absolute directory.
	root, absRoot string

	fset  *token.FileSet
	files map[string]*ast.File
	dirs  map[sourceQuery][]*ast.File
}

// Read checks cover every platform. A callback follows only files in its
// build and package. For a standard library signature we need just files
// that can declare the identifier.
type sourceQuery struct {
	dir, pkg, ident string
	build           *build.Context
}

// module locates the scenario's module once, even when there is no go.mod.
func (l *lowerer) module() *moduleSource {
	s := &l.source
	if !s.located {
		s.root, s.modulePath = findModule(l.home)
		if s.root != "" {
			s.absRoot, _ = filepath.Abs(s.root)
		}
		s.located = true
	}
	return s
}

// findModule gives the directory and import path of the nearest go.mod.
func findModule(pkg Package) (string, string) {
	// Diagnostic filenames can be relative. Imported source positions
	// are absolute, so prefer the directory selected by the Go build.
	if p := pkg.Source[pkg.Pkg]; p != nil && p.Module != nil && p.Module.Dir != "" {
		return p.Module.Dir, p.Module.Path
	}
	if len(pkg.Files) == 0 {
		return "", ""
	}
	dir := filepath.Dir(pkg.Fset.Position(pkg.Files[0].Pos()).Filename)
	for dir != "" && dir != string(filepath.Separator) && dir != "." {
		if f, err := os.Open(filepath.Join(dir, "go.mod")); err == nil {
			defer f.Close()
			lines := bufio.NewScanner(f)
			for lines.Scan() {
				if path, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "module "); ok {
					return dir, strings.Trim(strings.TrimSpace(path), `"`)
				}
			}
			return dir, ""
		}
		dir = filepath.Dir(dir)
	}
	return "", ""
}

// inModule reports an import path of the scenario's module.
func (l *lowerer) inModule(path string) bool { return l.module().within(path) }

func (s *moduleSource) within(path string) bool {
	return s.modulePath != "" && (path == s.modulePath || strings.HasPrefix(path, s.modulePath+"/"))
}

func (s *moduleSource) hasFile(name string) bool {
	return s.root != "" && strings.HasPrefix(name, s.root+string(filepath.Separator))
}

// dirOf gives the directory of a package of the module.
func (s *moduleSource) dirOf(path string) string {
	return filepath.Join(s.absRoot, filepath.FromSlash(strings.TrimPrefix(strings.TrimPrefix(path, s.modulePath), "/")))
}

// file reads a single file, or gives nil if it could not be parsed.
func (s *moduleSource) file(path, ident string) *ast.File {
	if f, ok := s.files[path]; ok {
		return f
	}
	if s.files == nil {
		s.fset = token.NewFileSet()
		s.files = map[string]*ast.File{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		s.files[path] = nil
		return nil
	}
	// A Go identifier always occurs verbatim. Only the parser can
	// confirm a declaration. A miss here says nothing about other names.
	if ident != "" && !bytes.Contains(data, []byte(ident)) {
		return nil
	}
	f, err := parser.ParseFile(s.fset, path, data, parser.SkipObjectResolution)
	if err != nil {
		f = nil
	}
	s.files[path] = f
	return f
}

// trimmed gives the directory of each package of the build by the name
// go build -trimpath puts in place of it: the import path, with the version
// after the path of a module that has one.
func (p *Package) trimmed() map[string]string {
	if p.dirs == nil {
		p.dirs = make(map[string]string, len(p.Source))
		for _, listed := range p.Source {
			if len(listed.GoFiles) == 0 {
				continue
			}
			name := listed.PkgPath
			if m := listed.Module; m != nil && m.Version != "" {
				name = m.Path + "@" + m.Version + strings.TrimPrefix(name, m.Path)
			}
			p.dirs[name] = filepath.Dir(listed.GoFiles[0])
		}
	}
	return p.dirs
}

// importedPosition resolves export data in the importer's file set.
// Positions there may overlap positions in the scenario's own files.
func (p *Package) importedPosition(pos token.Pos) token.Position {
	at := cmp.Or(p.Imported, p.Fset).Position(pos)
	if dir, ok := p.trimmed()[path.Dir(at.Filename)]; ok {
		at.Filename = filepath.Join(dir, path.Base(at.Filename))
	}
	// Export data names the files of the standard library from $GOROOT.
	if rest, ok := strings.CutPrefix(at.Filename, "$GOROOT/"); ok && goRoot() != "" {
		at.Filename = filepath.Join(goRoot(), rest)
	}
	return at
}

// Export data and parsed source can name the same file in different roots.
func sameSourceLine(a, b token.Position) bool {
	return a.Line == b.Line && filepath.Base(a.Filename) == filepath.Base(b.Filename)
}

func (s *moduleSource) readDir(q sourceQuery) []*ast.File {
	if files, ok := s.dirs[q]; ok {
		return files
	}
	var files []*ast.File
	entries, err := os.ReadDir(q.dir)
	if err != nil && q.build != nil {
		return nil
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if q.build != nil {
			if match, err := q.build.MatchFile(q.dir, name); err != nil || !match {
				continue
			}
		}
		if f := s.file(filepath.Join(q.dir, name), q.ident); f != nil && (q.pkg == "" || f.Name.Name == q.pkg) {
			files = append(files, f)
		}
	}
	if s.dirs == nil {
		s.dirs = map[sourceQuery][]*ast.File{}
	}
	s.dirs[q] = files
	return files
}

// declarations yields matching functions in source order. A read proof
// needs every platform variant, whereas a callback needs a unique body.
func declarations(files []*ast.File, name, recv string) iter.Seq2[*ast.File, *ast.FuncDecl] {
	return func(yield func(*ast.File, *ast.FuncDecl) bool) {
		for _, f := range files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Name.Name != name || (fn.Recv == nil) != (recv == "") {
					continue
				}
				if process.Receiver(fn) == recv && !yield(f, fn) {
					return
				}
			}
		}
	}
}
