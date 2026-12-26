package validation

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
)

type sqliteMaintenanceOpeners struct{}

const (
	sqliteMaintenanceOpenersAnalyzer = "storage.sqlite-maintenance-openers"
	storageImportPath                = "github.com/vrooli/api-core/storage"
	databaseImportPath               = "github.com/vrooli/api-core/database"
)

// Source-based exceptions describe physical files already opened by canonical
// constructors before this gate. They are scoped to one scenario and location.
//
//go:embed sqlite_maintenance_legacy_openers.json
var sqliteLegacyOpenersJSON []byte

var sqliteLegacyOpeners = func() map[string][]string {
	var locations map[string][]string
	if err := json.Unmarshal(sqliteLegacyOpenersJSON, &locations); err != nil {
		panic(fmt.Sprintf("decode SQLite legacy opener baseline: %v", err))
	}
	return locations
}()

func init() { register(sqliteMaintenanceOpeners{}) }

func (sqliteMaintenanceOpeners) Name() string { return sqliteMaintenanceOpenersAnalyzer }
func (sqliteMaintenanceOpeners) Kinds() []corestorage.OwnerKind {
	return scenarioOwnerKinds
}

func (sqliteMaintenanceOpeners) Applies(ac AnalyzerContext) bool {
	return ac.APIDir != "" && ac.IsGo()
}

type sqliteOpener struct {
	class    corestorage.Class
	filename string
	location string
}

func (o sqliteOpener) key() string {
	if o.class == "" {
		return o.filename
	}
	return string(o.class) + "/" + o.filename
}

func (sqliteMaintenanceOpeners) Analyze(_ context.Context, ac AnalyzerContext) ([]Finding, error) {
	var findings []Finding
	for _, opener := range collectSQLiteOpeners(ac) {
		if sqliteOpenerDeclared(ac.Owner, opener) {
			continue
		}
		code, severity := sqliteMaintenanceRequired, SeverityError
		if slices.Contains(sqliteLegacyOpeners[ac.Scenario], opener.key()) {
			code, severity = sqliteMaintenanceLegacy, SeverityWarning
		}
		finding := sqlitePolicyFinding(code, severity, opener.location, "", fmt.Sprintf("the SQLite writer for %q has no main storage.entries declaration", opener.key()))
		finding.Analyzer = sqliteMaintenanceOpenersAnalyzer
		findings = append(findings, finding)
	}
	return findings, nil
}

func collectSQLiteOpeners(ac AnalyzerContext) []sqliteOpener {
	var openers []sqliteOpener
	seen := make(map[string]bool)
	for _, file := range CollectGoFiles(ac) {
		if hygieneIsExemptPath(file.RelPath) {
			continue
		}
		relPath := relTo(ac.RepoRoot, file.AbsPath)
		for _, opener := range analyzeSQLiteOpeners(ReadFile(file.AbsPath), relPath) {
			if !seen[opener.key()] {
				openers = append(openers, opener)
				seen[opener.key()] = true
			}
		}
	}
	return openers
}

func analyzeSQLiteOpeners(source, relPath string) []sqliteOpener {
	if !strings.Contains(source, "SQLiteDSN") && !strings.Contains(source, "DriverSQLite") &&
		(!strings.Contains(source, "sqlite") || (!strings.Contains(source, databaseImportPath) && !strings.Contains(source, "database/sql"))) {
		return nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, source, 0)
	if err != nil {
		return nil
	}
	imports := make(map[string]string, len(file.Imports))
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err == nil {
			imports[importLocalName(imp, importPath)] = importPath
		}
	}
	var found []sqliteOpener
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		pkg, name := sqliteSelector(call.Fun, imports)
		var opener sqliteOpener
		switch {
		case pkg == storageImportPath && name == "SQLiteDSN" && len(call.Args) == 1:
			fields := sqliteConfigFields(call.Args[0], imports, storageImportPath, "SQLiteConfig")
			opener = canonicalSQLiteOpener(fields, imports)
		case pkg == storageImportPath && name == "SQLiteDSNAt" && len(call.Args) == 2:
			opener.filename = sqliteLiteralFilename(call.Args[0])
		case pkg == databaseImportPath && (name == "Open" || name == "Connect") && len(call.Args) == 2:
			fields := sqliteConfigFields(call.Args[1], imports, databaseImportPath, "Config")
			driverPkg, driver := sqliteSelector(fields["Driver"], imports)
			literalDriver, _ := sqliteLiteral(fields["Driver"])
			if (driverPkg == databaseImportPath && (driver == "DriverSQLite" || driver == "DriverSQLiteLegacy")) ||
				literalDriver == "sqlite" || literalDriver == "sqlite3" {
				dsn, literal := sqliteLiteral(fields["DSN"])
				if explicit := fields["DSN"]; explicit != nil && (!literal || dsn != "") {
					opener.filename = sqliteLiteralFilename(explicit)
				} else {
					opener = canonicalSQLiteOpener(fields, imports)
				}
			}
		case pkg == "database/sql" && name == "Open" && len(call.Args) == 2:
			if driver, _ := sqliteLiteral(call.Args[0]); driver == "sqlite" || driver == "sqlite3" {
				opener.filename = sqliteLiteralFilename(call.Args[1])
			}
		}
		if opener.filename != "" {
			opener.location = hygieneLoc(relPath, fset, call.Pos())
			found = append(found, opener)
		}
		return true
	})
	return found
}

func sqliteSelector(expr ast.Expr, imports map[string]string) (pkg, name string) {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	ident, ok := selector.X.(*ast.Ident)
	if !ok || ident.Obj != nil {
		return "", ""
	}
	return imports[ident.Name], selector.Sel.Name
}

func sqliteConfigFields(expr ast.Expr, imports map[string]string, pkg, name string) map[string]ast.Expr {
	config, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	if configPkg, configName := sqliteSelector(config.Type, imports); configPkg != pkg || configName != name {
		return nil
	}
	fields := make(map[string]ast.Expr, len(config.Elts))
	for _, field := range config.Elts {
		if kv, ok := field.(*ast.KeyValueExpr); ok {
			if key, ok := kv.Key.(*ast.Ident); ok {
				fields[key.Name] = kv.Value
			}
		}
	}
	return fields
}

// sqliteLiteral resolves direct Go strings and same-file single-value
// constants. A dynamic expression provides no evidence of a concrete location.
func sqliteLiteral(expr ast.Expr) (string, bool) {
	if ident, ok := expr.(*ast.Ident); ok && ident.Obj != nil && ident.Obj.Kind == ast.Con {
		if decl, ok := ident.Obj.Decl.(*ast.ValueSpec); ok && len(decl.Names) == 1 && len(decl.Values) == 1 {
			expr = decl.Values[0]
		}
	}
	if literal, ok := expr.(*ast.BasicLit); ok && literal.Kind == token.STRING {
		value, err := strconv.Unquote(literal.Value)
		return value, err == nil
	}
	return "", false
}

func canonicalSQLiteOpener(fields map[string]ast.Expr, imports map[string]string) sqliteOpener {
	scenario, _ := sqliteLiteral(fields["Scenario"])
	if scenario == "" || strings.ContainsAny(scenario, "/\\") {
		return sqliteOpener{}
	}
	filename := scenario + ".db"
	if expr := fields["Filename"]; expr != nil {
		explicit, ok := sqliteLiteral(expr)
		if !ok || strings.ContainsAny(explicit, "/\\") {
			return sqliteOpener{}
		}
		if explicit != "" {
			filename = explicit
		}
	}
	class := corestorage.ClassData
	if expr := fields["Class"]; expr != nil {
		pkg, name := sqliteSelector(expr, imports)
		if pkg != storageImportPath || !strings.HasPrefix(name, "Class") {
			return sqliteOpener{}
		}
		class = corestorage.Class(strings.ToLower(strings.TrimPrefix(name, "Class")))
		if name == "ClassTestRuns" {
			class = corestorage.ClassTestRuns
		}
	}
	return sqliteOpener{class: class, filename: filename}
}

func sqliteLiteralFilename(expr ast.Expr) string {
	value, _ := sqliteLiteral(expr)
	if strings.HasPrefix(value, "file:") {
		dsn, err := url.Parse(value)
		if err != nil || dsn.Host != "" || dsn.Query().Get("mode") == "ro" || dsn.Query().Get("mode") == "memory" {
			return ""
		}
		value = dsn.Path
		if value == "" {
			value = dsn.Opaque
		}
	}
	if !corestorage.HasSQLiteFilenameExtension(value) {
		return ""
	}
	return path.Clean(value)
}

func sqliteOpenerDeclared(owner *corestorage.OwnerManifest, opener sqliteOpener) bool {
	if owner == nil {
		return false
	}
	for _, entry := range owner.StorageEntries {
		if !entry.IsSQLiteDatabase() {
			continue
		}
		if entry.Subpath == opener.filename && (opener.class == "" || entry.Class == opener.class) {
			return true
		}
		if entry.Path.Value == opener.filename {
			return true
		}
		for _, location := range entry.Path.ByOS {
			if location != nil && *location == opener.filename {
				return true
			}
		}
	}
	return false
}
