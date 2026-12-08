// Package lint holds static checks that run over this module's source as Go tests.
package lint

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// APIVersionLiteralMarker is the comment that allows an API version in a string literal on the
// same line.
const APIVersionLiteralMarker = "api-version-literal: ok"

var apiVersionPattern = regexp.MustCompile(`\b20\d\d-(01|04|07|10)\b`)

var dateSuffixPattern = regexp.MustCompile(`^-\d`)

// skippedDirs are module-relative directories with no hand-written Go that uses the API version.
// internal/gen holds the generated PineconeApiVersion constant that everything else imports.
var skippedDirs = map[string]bool{
	"internal/gen": true,
	"codegen":      true,
	"scratch":      true,
	"vendor":       true,
}

// APIVersionLiteral is a Pinecone API version found in a string literal.
type APIVersionLiteral struct {
	// Pos is the version's file:line:column, with the file relative to the scanned root. In an
	// interpreted string literal it is the literal's position.
	Pos string
	// Value is the API version, such as "2026-10".
	Value string
}

// FindAPIVersionLiterals parses every .go file under root, whatever its build tags, and returns
// the API versions such as "2026-10" that appear as a token in a string literal. A date such as
// "2026-10-01" is not a version. It skips generated files, testdata, hidden directories, and
// skippedDirs, and allows a version on a line marked with APIVersionLiteralMarker.
func FindAPIVersionLiterals(root string) ([]APIVersionLiteral, error) {
	var found []APIVersionLiteral
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if rel != "." && (skippedDirs[rel] || name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		lits, err := findInFile(path, rel)
		found = append(found, lits...)
		return err
	})
	return found, err
}

func findInFile(path, rel string) ([]APIVersionLiteral, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", rel, err)
	}
	if ast.IsGenerated(file) {
		return nil, nil
	}
	allowed := map[int]bool{}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if strings.Contains(c.Text, APIVersionLiteralMarker) {
				allowed[fset.Position(c.Pos()).Line] = true
			}
		}
	}
	var found []APIVersionLiteral
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		raw := strings.HasPrefix(lit.Value, "`")
		for _, m := range apiVersionPattern.FindAllStringIndex(value, -1) {
			if dateSuffixPattern.MatchString(value[m[1]:]) {
				continue
			}
			at := lit.Pos()
			if raw {
				at += token.Pos(1 + m[0])
			}
			pos := fset.Position(at)
			if !allowed[pos.Line] {
				found = append(found, APIVersionLiteral{Pos: fmt.Sprintf("%s:%d:%d", rel, pos.Line, pos.Column), Value: value[m[0]:m[1]]})
			}
		}
		return true
	})
	return found, nil
}
