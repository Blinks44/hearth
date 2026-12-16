package dbview

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// QuoteIdent quotes a SQL identifier safely according to engine dialect.
func QuoteIdent(engine Engine, ident string) string {
	switch engine {
	case EngineMySQL, EngineMariaDB, EngineClickHouse:
		return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
	case EngineMSSQL:
		return "[" + strings.ReplaceAll(ident, "]", "]]") + "]"
	default:
		return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
	}
}

// QuoteTable quotes an optional schema-qualified table reference.
func QuoteTable(engine Engine, schema, table string) string {
	if schema == "" || engine == EngineSQLite {
		return QuoteIdent(engine, table)
	}
	return QuoteIdent(engine, schema) + "." + QuoteIdent(engine, table)
}

// Placeholder returns the parameter placeholder for 1-based parameter idx.
func Placeholder(engine Engine, idx int) string {
	switch engine {
	case EnginePostgres:
		return "$" + strconv.Itoa(idx)
	case EngineMSSQL:
		return "@p" + strconv.Itoa(idx)
	case EngineClickHouse:
		return "{p" + strconv.Itoa(idx) + ":String}"
	default:
		return "?"
	}
}

// SQLAnalysis describes the safety classification of one or more SQL statements.
type SQLAnalysis struct {
	Class      SQLClass
	Reason     string
	Statements int
}

// ClassifySQL inspects a SQL string (ignoring comments and string literals) and
// classifies it as SQLReadOnly, SQLMutation, or SQLDestructive.
func ClassifySQL(sql string) SQLAnalysis {
	stmts := splitSQLStatements(sql)
	if len(stmts) == 0 {
		return SQLAnalysis{Class: SQLReadOnly}
	}
	res := SQLAnalysis{Class: SQLReadOnly, Statements: len(stmts)}
	for _, stmt := range stmts {
		cls, reason := classifySingleStatement(stmt)
		if cls > res.Class {
			res.Class = cls
			res.Reason = reason
		}
	}
	return res
}

type sqlToken struct {
	upper string
	raw   string
	depth int // parenthesis depth
}

func tokenizeSQL(s string) []sqlToken {
	var tokens []sqlToken
	n := len(s)
	depth := 0
	for i := 0; i < n; {
		c := s[i]
		// Whitespace
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		// Line comment --
		if c == '-' && i+1 < n && s[i+1] == '-' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// Hash comment # (MySQL)
		if c == '#' {
			i++
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment /* ... */
		if c == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && (s[i] != '*' || s[i+1] != '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		// Single or double quoted literal/identifier
		if c == '\'' || c == '"' || c == '`' {
			quote := c
			start := i
			i++
			for i < n {
				if s[i] == '\\' && quote != '"' && i+1 < n {
					i += 2
					continue
				}
				if s[i] == quote {
					i++
					if i < n && s[i] == quote {
						i++
						continue
					}
					break
				}
				i++
			}
			raw := s[start:i]
			tokens = append(tokens, sqlToken{raw: raw, upper: raw, depth: depth})
			continue
		}
		// Dollar-quoted PostgreSQL string $tag$...$tag$
		if c == '$' {
			endTag := i + 1
			for endTag < n && (isIdentChar(s[endTag])) {
				endTag++
			}
			if endTag < n && s[endTag] == '$' {
				tag := s[i : endTag+1]
				if closeIdx := strings.Index(s[endTag+1:], tag); closeIdx >= 0 {
					end := endTag + 1 + closeIdx + len(tag)
					raw := s[i:end]
					tokens = append(tokens, sqlToken{raw: raw, upper: raw, depth: depth})
					i = end
					continue
				}
			}
		}
		if c == '(' {
			depth++
			tokens = append(tokens, sqlToken{raw: "(", upper: "(", depth: depth})
			i++
			continue
		}
		if c == ')' {
			if depth > 0 {
				depth--
			}
			tokens = append(tokens, sqlToken{raw: ")", upper: ")", depth: depth})
			i++
			continue
		}
		if c == ';' {
			tokens = append(tokens, sqlToken{raw: ";", upper: ";", depth: depth})
			i++
			continue
		}
		if isIdentStart(c) {
			start := i
			i++
			for i < n && isIdentChar(s[i]) {
				i++
			}
			raw := s[start:i]
			tokens = append(tokens, sqlToken{raw: raw, upper: strings.ToUpper(raw), depth: depth})
			continue
		}
		// Operators / punctuation
		start := i
		i++
		raw := s[start:i]
		tokens = append(tokens, sqlToken{raw: raw, upper: raw, depth: depth})
	}
	return tokens
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func splitSQLStatements(s string) [][]sqlToken {
	all := tokenizeSQL(s)
	var stmts [][]sqlToken
	var cur []sqlToken
	for _, tok := range all {
		if tok.raw == ";" && tok.depth == 0 {
			if len(cur) > 0 {
				stmts = append(stmts, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, tok)
	}
	if len(cur) > 0 {
		stmts = append(stmts, cur)
	}
	return stmts
}

func classifySingleStatement(tokens []sqlToken) (SQLClass, string) {
	if len(tokens) == 0 {
		return SQLReadOnly, ""
	}
	first := tokens[0].upper
	switch first {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "VALUES", "TABLE":
		return SQLReadOnly, ""
	case "EXPLAIN":
		// EXPLAIN ANALYZE executes the inner statement.
		for i := 1; i < len(tokens) && i < 4; i++ {
			if tokens[i].upper == "ANALYZE" {
				cls, reason := classifySingleStatement(tokens[i+1:])
				if cls > SQLReadOnly {
					return cls, reason
				}
			}
		}
		return SQLReadOnly, ""
	case "PRAGMA":
		// PRAGMA foo = bar mutates settings; PRAGMA table_info(...) is read-only.
		for _, tok := range tokens[1:] {
			if tok.raw == "=" && tok.depth == 0 {
				return SQLMutation, "PRAGMA write"
			}
		}
		return SQLReadOnly, ""
	case "WITH":
		// Inspect the main top-level keyword after CTEs (depth == 0).
		for _, tok := range tokens[1:] {
			if tok.depth != 0 {
				continue
			}
			switch tok.upper {
			case "SELECT":
				return SQLReadOnly, ""
			case "INSERT", "REPLACE", "MERGE":
				return SQLMutation, "WITH " + tok.upper
			case "UPDATE":
				if !hasTopLevelKeyword(tokens, "WHERE") {
					return SQLDestructive, "UPDATE without WHERE"
				}
				return SQLMutation, "WITH UPDATE"
			case "DELETE":
				if !hasTopLevelKeyword(tokens, "WHERE") {
					return SQLDestructive, "DELETE without WHERE"
				}
				return SQLMutation, "WITH DELETE"
			}
		}
		return SQLReadOnly, ""
	case "DROP", "TRUNCATE", "ALTER", "GRANT", "REVOKE":
		return SQLDestructive, first
	case "DELETE":
		if !hasTopLevelKeyword(tokens, "WHERE") {
			return SQLDestructive, "DELETE without WHERE"
		}
		return SQLMutation, "DELETE"
	case "UPDATE":
		if !hasTopLevelKeyword(tokens, "WHERE") {
			return SQLDestructive, "UPDATE without WHERE"
		}
		return SQLMutation, "UPDATE"
	case "INSERT", "REPLACE", "MERGE", "CREATE", "VACUUM", "ANALYZE", "REINDEX", "SET", "CALL", "DO", "COPY":
		return SQLMutation, first
	case "BEGIN", "START", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE":
		return SQLMutation, first
	default:
		return SQLMutation, first
	}
}

func hasTopLevelKeyword(tokens []sqlToken, kw string) bool {
	for _, tok := range tokens {
		if tok.depth == 0 && tok.upper == kw {
			return true
		}
	}
	return false
}

// BuildSelectQuery builds a parameterized, dialect-aware SELECT query for the
// Data Viewer with strict column allowlisting and LIMIT N+1 pagination.
func BuildSelectQuery(engine Engine, req PageRequest, cols []ColumnInfo, includeRowID bool) (string, []any, error) {
	allowed := make(map[string]bool, len(cols))
	for _, col := range cols {
		allowed[col.Name] = true
	}

	limit := req.Limit
	if limit <= 0 {
		limit = DefaultPageLimit
	}
	if limit > MaxPageLimit {
		limit = MaxPageLimit
	}
	offset := max(req.Offset, 0)

	var selectCols []string
	if includeRowID && engine == EngineSQLite {
		selectCols = append(selectCols, "_rowid_")
	}
	if len(cols) > 0 {
		for _, col := range cols {
			selectCols = append(selectCols, QuoteIdent(engine, col.Name))
		}
	} else {
		selectCols = append(selectCols, "*")
	}

	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(strings.Join(selectCols, ", "))
	b.WriteString(" FROM ")
	b.WriteString(QuoteTable(engine, req.Schema, req.Table))

	var whereParts []string
	var args []any
	argIdx := 1

	for _, f := range req.Filters {
		if f.Column == "" {
			continue
		}
		if len(allowed) > 0 && !allowed[f.Column] {
			return "", nil, fmt.Errorf("unknown filter column %q", f.Column)
		}
		if !slices.Contains(AllFilterOps, f.Op) {
			return "", nil, fmt.Errorf("unsupported filter operator %q", f.Op)
		}
		colQ := QuoteIdent(engine, f.Column)
		switch f.Op {
		case OpIsNull:
			whereParts = append(whereParts, colQ+" IS NULL")
		case OpIsNotNull:
			whereParts = append(whereParts, colQ+" IS NOT NULL")
		case OpILike:
			if engine == EnginePostgres {
				whereParts = append(whereParts, fmt.Sprintf("CAST(%s AS TEXT) ILIKE %s", colQ, Placeholder(engine, argIdx)))
			} else {
				whereParts = append(whereParts, fmt.Sprintf("LOWER(%s) LIKE LOWER(%s)", colQ, Placeholder(engine, argIdx)))
			}
			args = append(args, f.Value)
			argIdx++
		case OpIn:
			rawItems := strings.Split(f.Value, ",")
			var ph []string
			for _, item := range rawItems {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				ph = append(ph, Placeholder(engine, argIdx))
				args = append(args, item)
				argIdx++
			}
			if len(ph) == 0 {
				continue
			}
			whereParts = append(whereParts, fmt.Sprintf("%s IN (%s)", colQ, strings.Join(ph, ", ")))
		default:
			whereParts = append(whereParts, fmt.Sprintf("%s %s %s", colQ, string(f.Op), Placeholder(engine, argIdx)))
			args = append(args, f.Value)
			argIdx++
		}
	}

	combinator := " AND "
	if strings.EqualFold(req.Combinator, "OR") {
		combinator = " OR "
	}

	var finalWhere string
	if len(whereParts) > 0 {
		finalWhere = strings.Join(whereParts, combinator)
	}
	if search := strings.TrimSpace(req.Search); search != "" {
		pattern := "%" + escapeLikePattern(search) + "%"
		var searchParts []string
		if engine == EnginePostgres {
			ph := Placeholder(engine, argIdx)
			for _, col := range cols {
				if !isSearchableColumnType(col.Type) {
					continue
				}
				searchParts = append(searchParts, fmt.Sprintf("CAST(%s AS TEXT) ILIKE %s ESCAPE '!'", QuoteIdent(engine, col.Name), ph))
			}
			if len(searchParts) > 0 {
				args = append(args, pattern)
			}
		} else {
			castType := "TEXT"
			switch engine {
			case EngineMySQL, EngineMariaDB:
				castType = "CHAR"
			case EngineMSSQL:
				castType = "NVARCHAR(MAX)"
			case EngineClickHouse:
				castType = "String"
			}
			for _, col := range cols {
				if !isSearchableColumnType(col.Type) {
					continue
				}
				if engine == EngineClickHouse {
					searchParts = append(searchParts, fmt.Sprintf("positionCaseInsensitive(toString(%s), %s) > 0", QuoteIdent(engine, col.Name), Placeholder(engine, argIdx)))
					args = append(args, search)
				} else {
					searchParts = append(searchParts, fmt.Sprintf("LOWER(CAST(%s AS %s)) LIKE LOWER(%s) ESCAPE '!'", QuoteIdent(engine, col.Name), castType, Placeholder(engine, argIdx)))
					args = append(args, pattern)
				}
				argIdx++
			}
		}
		if len(searchParts) > 0 {
			searchExpr := strings.Join(searchParts, " OR ")
			if finalWhere != "" {
				finalWhere = "(" + finalWhere + ") AND (" + searchExpr + ")"
			} else {
				finalWhere = searchExpr
			}
		}
	}
	if raw := strings.TrimSpace(req.RawWhere); raw != "" {
		// Reject multi-statement injections or DDL/DML inside Raw WHERE.
		analysis := ClassifySQL("SELECT 1 WHERE " + raw)
		if analysis.Statements != 1 || analysis.Class != SQLReadOnly {
			return "", nil, fmt.Errorf("raw WHERE must be a single read-only expression")
		}
		if finalWhere != "" {
			finalWhere = "(" + finalWhere + ") AND (" + raw + ")"
		} else {
			finalWhere = raw
		}
	}
	if finalWhere != "" {
		b.WriteString(" WHERE ")
		b.WriteString(finalWhere)
	}

	if req.Sort != nil && req.Sort.Column != "" {
		if len(allowed) > 0 && !allowed[req.Sort.Column] {
			return "", nil, fmt.Errorf("unknown sort column %q", req.Sort.Column)
		}
		b.WriteString(" ORDER BY ")
		b.WriteString(QuoteIdent(engine, req.Sort.Column))
		if req.Sort.Desc {
			b.WriteString(" DESC")
		} else {
			b.WriteString(" ASC")
		}
	} else if engine == EngineMSSQL {
		b.WriteString(" ORDER BY (SELECT NULL)")
	}

	// Fetch limit+1 rows so the UI knows whether a next page exists without COUNT(*).
	if engine == EngineMSSQL {
		fmt.Fprintf(&b, " OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", offset, limit+1)
	} else {
		fmt.Fprintf(&b, " LIMIT %d OFFSET %d", limit+1, offset)
	}
	return b.String(), args, nil
}

// BuildStagedSQL converts pending row edits into parameterized statements and a
// human-readable transactional SQL preview.
func BuildStagedSQL(engine Engine, st TableStructure, edits []RowEdit) (StagedPlan, error) {
	var plan StagedPlan
	if len(edits) == 0 {
		return plan, nil
	}
	if engine == EngineClickHouse {
		return StagedPlan{}, fmt.Errorf("%w: ClickHouse OLAP tables do not support row-level edits", ErrReadOnly)
	}

	allowedCols := make(map[string]bool, len(st.Columns))
	for _, c := range st.Columns {
		allowedCols[c.Name] = true
	}

	tableQ := QuoteTable(engine, st.Schema, st.Table)
	var previewLines []string
	previewLines = append(previewLines, "BEGIN;")

	for _, edit := range edits {
		switch edit.Kind {
		case EditUpdate:
			if !st.CanInlineEdit() {
				return StagedPlan{}, ErrNoRowIdentifier
			}
			if len(edit.Changes) == 0 {
				continue
			}
			colNames := sortedMapKeys(edit.Changes)
			var setExec []string
			var setPrev []string
			var args []any
			argIdx := 1
			for _, col := range colNames {
				if !allowedCols[col] {
					return StagedPlan{}, fmt.Errorf("unknown column %q", col)
				}
				val := edit.Changes[col]
				if val.Null {
					setExec = append(setExec, QuoteIdent(engine, col)+" = NULL")
					setPrev = append(setPrev, QuoteIdent(engine, col)+" = NULL")
				} else {
					setExec = append(setExec, fmt.Sprintf("%s = %s", QuoteIdent(engine, col), Placeholder(engine, argIdx)))
					setPrev = append(setPrev, fmt.Sprintf("%s = %s", QuoteIdent(engine, col), formatPreviewLiteral(val)))
					args = append(args, val.Text)
					argIdx++
				}
			}
			whereExec, wherePrev, whereArgs, err := buildKeyWhere(engine, st, edit.KeyValues, argIdx)
			if err != nil {
				return StagedPlan{}, err
			}
			args = append(args, whereArgs...)
			execSQL := fmt.Sprintf("UPDATE %s SET %s WHERE %s", tableQ, strings.Join(setExec, ", "), whereExec)
			prevSQL := fmt.Sprintf("UPDATE %s SET %s WHERE %s;", tableQ, strings.Join(setPrev, ", "), wherePrev)
			plan.Statements = append(plan.Statements, BoundStatement{SQL: execSQL, Args: args})
			previewLines = append(previewLines, prevSQL)
			plan.UpdateCnt++

		case EditDelete:
			if !st.CanInlineEdit() {
				return StagedPlan{}, ErrNoRowIdentifier
			}
			whereExec, wherePrev, whereArgs, err := buildKeyWhere(engine, st, edit.KeyValues, 1)
			if err != nil {
				return StagedPlan{}, err
			}
			execSQL := fmt.Sprintf("DELETE FROM %s WHERE %s", tableQ, whereExec)
			prevSQL := fmt.Sprintf("DELETE FROM %s WHERE %s;", tableQ, wherePrev)
			plan.Statements = append(plan.Statements, BoundStatement{SQL: execSQL, Args: whereArgs})
			previewLines = append(previewLines, prevSQL)
			plan.DeleteCnt++

		case EditInsert:
			if st.Kind == "view" {
				return StagedPlan{}, fmt.Errorf("cannot insert into a view")
			}
			colNames := sortedMapKeys(edit.Changes)
			var colsQ []string
			var valsExec []string
			var valsPrev []string
			var args []any
			argIdx := 1
			for _, col := range colNames {
				if !allowedCols[col] {
					return StagedPlan{}, fmt.Errorf("unknown column %q", col)
				}
				val := edit.Changes[col]
				colsQ = append(colsQ, QuoteIdent(engine, col))
				if val.Null {
					valsExec = append(valsExec, "NULL")
					valsPrev = append(valsPrev, "NULL")
				} else {
					valsExec = append(valsExec, Placeholder(engine, argIdx))
					valsPrev = append(valsPrev, formatPreviewLiteral(val))
					args = append(args, val.Text)
					argIdx++
				}
			}
			if len(colsQ) == 0 {
				execSQL := fmt.Sprintf("INSERT INTO %s DEFAULT VALUES", tableQ)
				plan.Statements = append(plan.Statements, BoundStatement{SQL: execSQL})
				previewLines = append(previewLines, execSQL+";")
			} else {
				execSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", tableQ, strings.Join(colsQ, ", "), strings.Join(valsExec, ", "))
				prevSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);", tableQ, strings.Join(colsQ, ", "), strings.Join(valsPrev, ", "))
				plan.Statements = append(plan.Statements, BoundStatement{SQL: execSQL, Args: args})
				previewLines = append(previewLines, prevSQL)
			}
			plan.InsertCnt++
		}
	}

	previewLines = append(previewLines, "COMMIT;")
	plan.SQLPreview = strings.Join(previewLines, "\n")
	return plan, nil
}

func buildKeyWhere(engine Engine, st TableStructure, keyVals map[string]CellValue, startArg int) (execWhere, prevWhere string, args []any, err error) {
	if st.RowKeyKind == RowKeyRowID && engine == EngineSQLite {
		val, ok := keyVals["_rowid_"]
		if !ok || val.Null || val.Text == "" {
			return "", "", nil, fmt.Errorf("missing SQLite _rowid_ for staged change")
		}
		return fmt.Sprintf("_rowid_ = %s", Placeholder(engine, startArg)),
			fmt.Sprintf("_rowid_ = %s", formatPreviewLiteral(val)),
			[]any{val.Text}, nil
	}
	if len(st.RowKeyCols) == 0 {
		return "", "", nil, ErrNoRowIdentifier
	}
	var execParts, prevParts []string
	argIdx := startArg
	for _, col := range st.RowKeyCols {
		val, ok := keyVals[col]
		if !ok || val.Null {
			return "", "", nil, fmt.Errorf("missing key value for %q", col)
		}
		execParts = append(execParts, fmt.Sprintf("%s = %s", QuoteIdent(engine, col), Placeholder(engine, argIdx)))
		prevParts = append(prevParts, fmt.Sprintf("%s = %s", QuoteIdent(engine, col), formatPreviewLiteral(val)))
		args = append(args, val.Text)
		argIdx++
	}
	return strings.Join(execParts, " AND "), strings.Join(prevParts, " AND "), args, nil
}

func sortedMapKeys(m map[string]CellValue) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func formatPreviewLiteral(v CellValue) string {
	if v.Null {
		return "NULL"
	}
	return "'" + strings.ReplaceAll(v.Text, "'", "''") + "'"
}

// ExportCSV serializes columns and rows into RFC 4180 CSV.
func ExportCSV(columns []string, rows [][]CellValue) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(columns); err != nil {
		return nil, err
	}
	rec := make([]string, len(columns))
	for _, row := range rows {
		for i := range columns {
			if i < len(row) && !row[i].Null {
				rec[i] = row[i].Text
			} else {
				rec[i] = ""
			}
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportJSON serializes columns and rows into pretty-printed JSON objects.
func ExportJSON(columns []string, rows [][]CellValue) ([]byte, error) {
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		obj := make(map[string]any, len(columns))
		for i, col := range columns {
			if i >= len(row) || row[i].Null {
				obj[col] = nil
			} else {
				obj[col] = row[i].Text
			}
		}
		out = append(out, obj)
	}
	return json.MarshalIndent(out, "", "  ")
}

// FormatRowJSON formats one row as a pretty-printed JSON object for clipboard copy.
func FormatRowJSON(columns []ColumnInfo, row []CellValue) string {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = c.Name
	}
	obj := make(map[string]any, len(names))
	for i, name := range names {
		if i >= len(row) || row[i].Null {
			obj[name] = nil
		} else {
			obj[name] = row[i].Text
		}
	}
	b, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

// FormatRowInsert formats one row as a SQL INSERT statement for clipboard copy.
func FormatRowInsert(engine Engine, schema, table string, columns []ColumnInfo, row []CellValue) string {
	cols := make([]string, 0, len(columns))
	vals := make([]string, 0, len(columns))
	for i, c := range columns {
		cols = append(cols, QuoteIdent(engine, c.Name))
		if i >= len(row) {
			vals = append(vals, "NULL")
		} else {
			vals = append(vals, formatPreviewLiteral(row[i]))
		}
	}
	return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);", QuoteTable(engine, schema, table), strings.Join(cols, ", "), strings.Join(vals, ", "))
}

// FormatCellValue converts raw database values into a bounded CellValue.
func FormatCellValue(v any) CellValue {
	if v == nil {
		return CellValue{Null: true}
	}
	switch x := v.(type) {
	case []byte:
		if !isLikelyText(x) {
			return CellValue{
				Text:      fmt.Sprintf("<BLOB %d B>", len(x)),
				FullBytes: len(x),
				Binary:    true,
			}
		}
		return truncateCellText(string(x))
	case string:
		return truncateCellText(x)
	default:
		return truncateCellText(fmt.Sprint(x))
	}
}

func truncateCellText(s string) CellValue {
	full := len(s)
	if full > MaxCellFullBytes {
		return CellValue{
			Text:      s[:MaxCellFullBytes],
			FullBytes: full,
			Truncated: true,
		}
	}
	return CellValue{
		Text:      s,
		FullBytes: full,
	}
}

// GridPreview returns a compact single-line preview suitable for a table cell.
func GridPreview(c CellValue, maxRunes int) string {
	if c.Null {
		return "NULL"
	}
	if maxRunes <= 0 {
		maxRunes = 80
	}
	s := strings.ReplaceAll(c.Text, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return s
}

func isLikelyText(b []byte) bool {
	limit := min(len(b), 512)
	for i := range limit {
		if b[i] == 0 {
			return false
		}
	}
	return true
}

var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func escapeLikePattern(s string) string {
	return likeEscaper.Replace(s)
}

func isSearchableColumnType(typ string) bool {
	low := strings.ToLower(strings.TrimSpace(typ))
	if low == "" {
		return true
	}
	for _, skip := range []string{
		"bytea", "blob", "binary",
		"geometry", "geography", "point", "linestring", "polygon", "geomcollection",
	} {
		if strings.Contains(low, skip) {
			return false
		}
	}
	return true
}
