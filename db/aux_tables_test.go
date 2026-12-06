package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// auxDDLRe matches the table name in a CREATE TABLE IF NOT EXISTS statement.
var auxDDLRe = regexp.MustCompile(`(?i)CREATE TABLE IF NOT EXISTS\s+(\w+)`)

// TestAuxTablesInSync verifies that auxTables covers every table declared with
// CREATE TABLE IF NOT EXISTS in the db package's Go sources. A table missing
// from the list would make factory reset refuse to clear the database, so the
// drift must fail here instead of in production.
func TestAuxTablesInSync(t *testing.T) {
	declared := map[string]string{} // table -> source file
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("parse db package: %v", err)
	}
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				text, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				for _, m := range auxDDLRe.FindAllStringSubmatch(text, -1) {
					declared[m[1]] = fset.Position(lit.Pos()).Filename
				}
				return true
			})
		}
	}

	listed := auxTableSet()
	for table, file := range declared {
		if !listed[table] {
			t.Errorf("table %q is created in %s but missing from db/aux_tables.go — "+
				"factory reset would refuse to clear the database",
				table, filepath.Base(file))
		}
	}
	for table := range listed {
		if _, ok := declared[table]; !ok {
			t.Errorf("db/aux_tables.go lists %q but no CREATE TABLE IF NOT EXISTS declares it", table)
		}
	}
}
