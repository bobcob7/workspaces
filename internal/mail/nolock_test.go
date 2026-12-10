package mail

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNoLock pins that the mailbox has one writer, the daemon: no non-test
// file of this package imports the file-lock package or calls flock (design §4.4).
func TestNoLock(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		f, perr := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, perr, name)
		for _, imp := range f.Imports {
			path, uerr := strconv.Unquote(imp.Path.Value)
			require.NoError(t, uerr)
			assert.NotContains(t, path, "lock"+"file", "%s imports %s", name, path)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Flock" || sel.Sel.Name == "flock") {
				assert.Fail(t, "flock call", "%s calls %s", name, sel.Sel.Name)
			}
			if id, ok := n.(*ast.Ident); ok && id.Name == "flock" {
				assert.Fail(t, "flock call", "%s uses flock", name)
			}
			return true
		})
	}
	assert.Positive(t, checked, "no non-test files were checked")
	_, err = os.Stat("store.go")
	require.NoError(t, err)
}
