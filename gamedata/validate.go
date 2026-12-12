package gamedata

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/zhenhuasu/mgame/gamedata/pb"
)

type schemaDoc struct {
	Package  string                   `json:"package"`
	Messages map[string]schemaMessage `json:"messages"`
	Tables   []schemaTable            `json:"tables"`
}

type schemaMessage struct {
	Fields []schemaField `json:"fields"`
}

type schemaField struct {
	Name     string       `json:"name"`
	Number   int          `json:"number"`
	Kind     string       `json:"kind"`
	Repeated bool         `json:"repeated"`
	Required bool         `json:"required"`
	Scalar   string       `json:"scalar"`
	Message  string       `json:"message"`
	Enum     *schemaEnum  `json:"enum"`
	Rules    []schemaRule `json:"rules"`
}

type schemaEnum struct {
	String bool           `json:"string"`
	Values map[string]any `json:"values"`
}

type schemaRule struct {
	Name string `json:"name"`
	Args string `json:"args"`
}

type schemaTable struct {
	Table        string `json:"table"`
	Row          string `json:"row"`
	TableMessage string `json:"table_message"`
	Repeated     string `json:"repeated"`
	Output       string `json:"output"`
	Version      int    `json:"version"`
}

var (
	schemaOnce   sync.Once
	schemaValue  schemaDoc
	schemaTables map[string]schemaTable
	schemaErr    error
	fieldCache   sync.Map
)

func loadSchema() (*schemaDoc, map[string]schemaTable, error) {
	schemaOnce.Do(func() {
		if err := json.Unmarshal([]byte(generatedSchemaJSON), &schemaValue); err != nil {
			schemaErr = fmt.Errorf("decode generated schema: %w", err)
			return
		}
		schemaTables = make(map[string]schemaTable, len(schemaValue.Tables))
		for _, table := range schemaValue.Tables {
			schemaTables[table.Table] = table
		}
	})
	return &schemaValue, schemaTables, schemaErr
}

// ValidateTable 按 schema 校验任意生成表。新增表无需再写逐表校验代码。
func ValidateTable(name string, table any) error {
	doc, tables, err := loadSchema()
	if err != nil {
		return err
	}
	spec, ok := tables[name]
	if !ok {
		return fmt.Errorf("unknown table %s", name)
	}
	return validateTable(doc, spec, table, nil)
}

// ValidateTaskItems 校验任务奖励中的道具都在道具表中。
func ValidateTaskItems(items *pb.ItemTable, tasks *pb.TaskTable) error {
	doc, tables, err := loadSchema()
	if err != nil {
		return err
	}
	spec, ok := tables["mgame.data.TaskTable"]
	if !ok {
		return fmt.Errorf("task table schema not found")
	}
	return validateTable(doc, spec, tasks, map[string]any{"items": items})
}

// ValidatePaymentItems 校验支付奖励中的道具都在道具表中。
func ValidatePaymentItems(items *pb.ItemTable, payments *pb.PaymentProductTable) error {
	doc, tables, err := loadSchema()
	if err != nil {
		return err
	}
	spec, ok := tables["mgame.data.PaymentProductTable"]
	if !ok {
		return fmt.Errorf("payment table schema not found")
	}
	return validateTable(doc, spec, payments, map[string]any{"items": items})
}

func validateTable(doc *schemaDoc, spec schemaTable, table any, targets map[string]any) error {
	if doc == nil {
		var err error
		doc, _, err = loadSchema()
		if err != nil {
			return err
		}
	}
	rowSpec, ok := doc.Messages[spec.Row]
	if !ok {
		return fmt.Errorf("schema row message %q not found", spec.Row)
	}
	tableValue := reflect.ValueOf(table)
	if tableValue.Kind() == reflect.Ptr {
		if tableValue.IsNil() {
			return fmt.Errorf("%s is nil", spec.Table)
		}
		tableValue = tableValue.Elem()
	}
	rows, ok := fieldValue(tableValue, spec.Repeated)
	if !ok || rows.Kind() != reflect.Slice {
		return fmt.Errorf("%s repeated field %q not found", spec.Table, spec.Repeated)
	}
	if targets == nil {
		targets = map[string]any{}
	}
	targets = mergeSelfTarget(spec, table, targets)

	var tableRows []reflect.Value
	for i := 0; i < rows.Len(); i++ {
		row := derefValue(rows.Index(i))
		if !row.IsValid() {
			return fmt.Errorf("%s row %d is nil", spec.Table, i)
		}
		tableRows = append(tableRows, row)
		if err := validateRow(doc, rowSpec, row, i+1, targets); err != nil {
			return err
		}
	}
	if err := validateTableRules(doc, spec, rowSpec, tableRows, targets); err != nil {
		return err
	}
	return nil
}

func mergeSelfTarget(spec schemaTable, table any, targets map[string]any) map[string]any {
	out := make(map[string]any, len(targets)+2)
	for k, v := range targets {
		out[k] = v
	}
	for _, name := range tableAliases(spec) {
		if _, ok := out[name]; !ok {
			out[name] = table
		}
	}
	return out
}

func tableAliases(spec schemaTable) []string {
	base := strings.ToLower(spec.Row)
	tableName := strings.ToLower(strings.TrimSuffix(spec.Table[strings.LastIndex(spec.Table, ".")+1:], "Table"))
	names := map[string]bool{base: true, tableName: true}
	for name := range names {
		if strings.HasSuffix(name, "s") {
			names[name+"es"] = true
		} else {
			names[name+"s"] = true
		}
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	return out
}

func validateRow(doc *schemaDoc, spec schemaMessage, row reflect.Value, rowNumber int, targets map[string]any) error {
	for _, field := range spec.Fields {
		value, ok := fieldValue(row, field.Name)
		if !ok {
			if field.Required {
				return fmt.Errorf("row %d: %s required", rowNumber, field.Name)
			}
			continue
		}
		if field.Kind == "message" {
			if field.Repeated {
				if err := validateRules(doc, row, spec, field, value, rowNumber); err != nil {
					return err
				}
				nested, ok := doc.Messages[field.Message]
				if !ok {
					return fmt.Errorf("schema message %q not found", field.Message)
				}
				for i := 0; i < value.Len(); i++ {
					item := derefValue(value.Index(i))
					if !item.IsValid() {
						return fmt.Errorf("row %d: %s[%d] is nil", rowNumber, field.Name, i+1)
					}
					if err := validateRow(doc, nested, item, rowNumber, targets); err != nil {
						return err
					}
				}
				continue
			}
			if err := validateRules(doc, row, spec, field, value, rowNumber); err != nil {
				return err
			}
			nestedValue := derefValue(value)
			if !nestedValue.IsValid() {
				continue
			}
			nested, ok := doc.Messages[field.Message]
			if !ok {
				return fmt.Errorf("schema message %q not found", field.Message)
			}
			if err := validateRow(doc, nested, nestedValue, rowNumber, targets); err != nil {
				return err
			}
			continue
		}
		if err := validateRules(doc, row, spec, field, value, rowNumber); err != nil {
			return err
		}
		if field.Kind == "enum" && field.Repeated {
			allowed := enumAllowed(field)
			for i := 0; i < value.Len(); i++ {
				if !allowed[valueString(value.Index(i))] {
					return fmt.Errorf("row %d: %s value %v not in %v", rowNumber, field.Name, value.Index(i).Interface(), sortedEnumNames(field))
				}
			}
		}
	}
	return nil
}

func validateRules(doc *schemaDoc, row reflect.Value, spec schemaMessage, field schemaField, value reflect.Value, rowNumber int) error {
	missing := isMissingValue(value)
	if field.Kind == "enum" && !field.Repeated && !missing {
		if !enumAllowed(field)[valueString(value)] {
			return fmt.Errorf("row %d: %s value %v not in %v", rowNumber, field.Name, value.Interface(), sortedEnumNames(field))
		}
	}
	for _, rule := range field.Rules {
		switch rule.Name {
		case "required":
			if missing {
				return fmt.Errorf("row %d: %s required", rowNumber, field.Name)
			}
		case "min", "max":
			if field.Repeated || missing {
				continue
			}
			n, ok := asFloat(value)
			if !ok {
				continue
			}
			limit, err := strconv.ParseFloat(strings.TrimSpace(rule.Args), 64)
			if err != nil {
				return fmt.Errorf("schema %s @%s: %w", field.Name, rule.Name, err)
			}
			if rule.Name == "min" && n < limit {
				return fmt.Errorf("row %d: %s must be >= %s", rowNumber, field.Name, rule.Args)
			}
			if rule.Name == "max" && n > limit {
				return fmt.Errorf("row %d: %s must be <= %s", rowNumber, field.Name, rule.Args)
			}
		case "len":
			if missing {
				continue
			}
			lo, hi := rangeArgs(rule.Args)
			n := valueLen(value)
			if n < lo || (hi >= 0 && n > hi) {
				return fmt.Errorf("row %d: %s length out of range", rowNumber, field.Name)
			}
		case "regex":
			if missing {
				continue
			}
			re, err := regexp.Compile(rule.Args)
			if err != nil {
				return fmt.Errorf("schema %s @regex: %w", field.Name, err)
			}
			if !re.MatchString(valueString(value)) {
				return fmt.Errorf("row %d: %s does not match %s", rowNumber, field.Name, rule.Args)
			}
		case "when":
			if ruleWhenMatches(row, spec, rule.Args) {
				if err := applyWhen(row, spec, field, value, rowNumber, rule.Args); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateTableRules(doc *schemaDoc, spec schemaTable, rowSpec schemaMessage, rows []reflect.Value, targets map[string]any) error {
	for _, field := range rowSpec.Fields {
		for _, rule := range field.Rules {
			switch rule.Name {
			case "unique":
				seen := map[string]bool{}
				for i, row := range rows {
					value, _ := fieldValue(row, field.Name)
					if isMissingValue(value) {
						continue
					}
					key := valueString(value)
					if seen[key] {
						return fmt.Errorf("row %d: duplicate %s %v", i+1, field.Name, value.Interface())
					}
					seen[key] = true
				}
			case "atLeastOne":
				names := splitList(rule.Args)
				for i, row := range rows {
					found := false
					for _, name := range names {
						value, ok := fieldValue(row, name)
						if ok && !isMissingValue(value) {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("row %d: one of %s required", i+1, strings.Join(names, ", "))
					}
				}
			case "cycle":
				if err := validateCycle(rule.Args, rowSpec, rows); err != nil {
					return err
				}
			}
		}
	}
	return validateRefs(doc, spec, rowSpec, rows, targets)
}

func validateCycle(idName string, spec schemaMessage, rows []reflect.Value) error {
	byID := map[string]reflect.Value{}
	for _, row := range rows {
		if value, ok := fieldValue(row, idName); ok {
			byID[valueString(value)] = row
		}
	}
	state := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("cycle at %s", id)
		case 2:
			return nil
		}
		state[id] = 1
		row, ok := byID[id]
		if ok {
			for _, field := range spec.Fields {
				for _, rule := range field.Rules {
					if rule.Name != "cycle" {
						continue
					}
					value, _ := fieldValue(row, field.Name)
					next := valueString(value)
					if next != "" {
						if err := visit(next); err != nil {
							return err
						}
					}
				}
			}
		}
		state[id] = 2
		return nil
	}
	for id := range byID {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func validateRefs(doc *schemaDoc, spec schemaTable, rowSpec schemaMessage, rows []reflect.Value, targets map[string]any) error {
	for _, field := range rowSpec.Fields {
		for _, rule := range field.Rules {
			if rule.Name != "ref" {
				continue
			}
			targetName, targetFieldName, condition := parseRef(rule.Args)
			targetTable, ok := targets[targetName]
			if !ok {
				continue // 没有加载目标表时不阻断（由组合校验函数补充）
			}
			allowed := map[string]bool{}
			targetRows := tableRowsOf(targetTable)
			for _, targetRow := range targetRows {
				if v, ok := fieldValue(targetRow, targetFieldName); ok {
					allowed[valueString(v)] = true
				}
			}
			for i, row := range rows {
				value, _ := fieldValue(row, field.Name)
				items := []reflect.Value{value}
				if field.Repeated {
					items = items[:0]
					for j := 0; j < value.Len(); j++ {
						items = append(items, value.Index(j))
					}
				}
				for _, item := range items {
					if isMissingValue(item) {
						continue
					}
					if !field.Required && isZeroNumber(item) {
						continue
					}
					if field.Kind == "message" {
						nested := derefValue(item)
						if condition != "" && !ruleWhenMatches(nested, doc.Messages[field.Message], condition) {
							continue
						}
						if v, ok := fieldValue(nested, targetFieldName); ok {
							item = v
						}
					}
					if !allowed[valueString(item)] {
						return fmt.Errorf("row %d: %s %v not found in %s.%s", i+1, field.Name, item.Interface(), targetName, targetFieldName)
					}
				}
			}
		}
	}
	return nil
}

func tableRowsOf(table any) []reflect.Value {
	v := reflect.ValueOf(table)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	for _, field := range structFields(v.Type()) {
		fv := v.Field(field)
		if fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() == reflect.Ptr {
			out := make([]reflect.Value, 0, fv.Len())
			for i := 0; i < fv.Len(); i++ {
				out = append(out, derefValue(fv.Index(i)))
			}
			return out
		}
	}
	return nil
}

func parseRef(args string) (string, string, string) {
	parts := strings.SplitN(args, ",", 2)
	target := strings.TrimSpace(parts[0])
	condition := ""
	if len(parts) > 1 {
		cond := strings.TrimSpace(parts[1])
		if strings.HasPrefix(cond, "when=") {
			condition = strings.TrimSpace(cond[len("when="):])
		}
	}
	tableName, fieldName := target, ""
	if i := strings.LastIndex(target, "."); i >= 0 {
		tableName = strings.TrimSpace(target[:i])
		fieldName = strings.TrimSpace(target[i+1:])
	}
	return tableName, fieldName, condition
}

func ruleWhenMatches(row reflect.Value, spec schemaMessage, raw string) bool {
	parts := strings.Split(raw, ";")
	if len(parts) == 0 {
		return true
	}
	condition := strings.TrimSpace(parts[0])
	name, expected, ok := splitCondition(condition)
	if !ok {
		return true
	}
	field := findSchemaField(spec, name)
	if field == nil {
		return false
	}
	value, ok := fieldValue(row, name)
	if !ok {
		return false
	}
	want := expected
	if field.Kind == "enum" && field.Enum != nil {
		if v, ok := field.Enum.Values[expected]; ok {
			want = fmt.Sprint(v)
		}
	}
	return valueString(value) == want
}

func splitCondition(condition string) (string, string, bool) {
	if i := strings.Index(condition, ":"); i >= 0 {
		return strings.TrimSpace(condition[:i]), strings.TrimSpace(condition[i+1:]), true
	}
	if i := strings.Index(condition, "="); i >= 0 {
		return strings.TrimSpace(condition[:i]), strings.TrimSpace(condition[i+1:]), true
	}
	return "", "", false
}

func applyWhen(row reflect.Value, spec schemaMessage, field schemaField, value reflect.Value, rowNumber int, raw string) error {
	parts := strings.Split(raw, ";")
	for _, part := range parts[1:] {
		action := strings.TrimSpace(part)
		switch {
		case action == "required":
			if isMissingValue(value) {
				return fmt.Errorf("row %d: %s required", rowNumber, field.Name)
			}
		case strings.HasPrefix(action, "min="):
			limit, _ := strconv.ParseFloat(strings.TrimSpace(action[4:]), 64)
			for _, item := range valuesOf(value, field.Repeated) {
				if n, ok := asFloat(item); ok && n < limit {
					return fmt.Errorf("row %d: %s must be >= %s", rowNumber, field.Name, action[4:])
				}
			}
		case strings.HasPrefix(action, "max="):
			limit, _ := strconv.ParseFloat(strings.TrimSpace(action[4:]), 64)
			for _, item := range valuesOf(value, field.Repeated) {
				if n, ok := asFloat(item); ok && n > limit {
					return fmt.Errorf("row %d: %s must be <= %s", rowNumber, field.Name, action[4:])
				}
			}
		case strings.HasPrefix(action, "range="):
			lo, hi := rangeArgs(action[6:])
			for _, item := range valuesOf(value, field.Repeated) {
				if n, ok := asFloat(item); ok && (int(n) < lo || (hi >= 0 && int(n) > hi)) {
					return fmt.Errorf("row %d: %s out of range %d..%d", rowNumber, field.Name, lo, hi)
				}
			}
		case action == "unique":
			seen := map[string]bool{}
			for _, item := range valuesOf(value, field.Repeated) {
				key := valueString(item)
				if seen[key] {
					return fmt.Errorf("row %d: %s has duplicate value %v", rowNumber, field.Name, item.Interface())
				}
				seen[key] = true
			}
		case strings.HasPrefix(action, "gt="):
			other := findSchemaField(spec, strings.TrimSpace(action[3:]))
			if other == nil {
				return fmt.Errorf("schema %s @when(%s): compare field not found", field.Name, action)
			}
			otherValue, ok := fieldValue(row, other.Name)
			if !ok || isMissingValue(otherValue) {
				continue
			}
			if compareValues(valueString(value), valueString(otherValue)) <= 0 {
				return fmt.Errorf("row %d: %s must be greater than %s", rowNumber, field.Name, other.Name)
			}
		}
	}
	return nil
}

func valuesOf(v reflect.Value, repeated bool) []reflect.Value {
	if repeated && v.Kind() == reflect.Slice {
		out := make([]reflect.Value, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			out = append(out, v.Index(i))
		}
		return out
	}
	return []reflect.Value{v}
}

func compareValues(left, right string) int {
	if l, err := time.Parse(time.RFC3339, left); err == nil {
		if r, err := time.Parse(time.RFC3339, right); err == nil {
			if l.After(r) {
				return 1
			}
			if l.Before(r) {
				return -1
			}
			return 0
		}
	}
	if l, err := time.Parse("15:04:05", left); err == nil {
		if r, err := time.Parse("15:04:05", right); err == nil {
			if l.After(r) {
				return 1
			}
			if l.Before(r) {
				return -1
			}
			return 0
		}
	}
	if l, err := strconv.ParseFloat(left, 64); err == nil {
		if r, err := strconv.ParseFloat(right, 64); err == nil {
			if l > r {
				return 1
			}
			if l < r {
				return -1
			}
			return 0
		}
	}
	return strings.Compare(left, right)
}

func findSchemaField(spec schemaMessage, name string) *schemaField {
	for i := range spec.Fields {
		if spec.Fields[i].Name == name {
			return &spec.Fields[i]
		}
	}
	return nil
}

func enumAllowed(field schemaField) map[string]bool {
	out := map[string]bool{}
	if field.Enum == nil {
		return out
	}
	for _, v := range field.Enum.Values {
		out[fmt.Sprint(v)] = true
	}
	return out
}

func sortedEnumNames(field schemaField) []string {
	out := make([]string, 0)
	if field.Enum == nil {
		return out
	}
	for k := range field.Enum.Values {
		out = append(out, k)
	}
	return out
}

func rangeArgs(raw string) (int, int) {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "..") {
		parts := strings.SplitN(raw, "..", 2)
		lo, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		hi, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
		return lo, hi
	}
	if strings.Contains(raw, ",") {
		parts := strings.SplitN(raw, ",", 2)
		lo, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		hi := -1
		if strings.TrimSpace(parts[1]) != "" {
			hi, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
		}
		return lo, hi
	}
	n, _ := strconv.Atoi(raw)
	return n, -1
}

func splitList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func isMissingValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	if v.Kind() == reflect.Ptr {
		return v.IsNil()
	}
	if v.Kind() == reflect.String {
		return v.String() == ""
	}
	if v.Kind() == reflect.Slice {
		return v.Len() == 0
	}
	return false
}

func isZeroNumber(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	default:
		return false
	}
}

func valueLen(v reflect.Value) int {
	if v.Kind() == reflect.String {
		return utf8.RuneCountInString(v.String())
	}
	if v.Kind() == reflect.Slice || v.Kind() == reflect.Array {
		return v.Len()
	}
	return 0
}

func asFloat(v reflect.Value) (float64, bool) {
	if !v.IsValid() {
		return 0, false
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	}
	return 0, false
}

func valueString(v reflect.Value) string {
	if !v.IsValid() {
		return ""
	}
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return ""
		}
		return valueString(v.Elem())
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return strconv.FormatBool(v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	}
	return fmt.Sprint(v.Interface())
}

func derefValue(v reflect.Value) reflect.Value {
	for v.IsValid() && v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

func fieldValue(v reflect.Value, name string) (reflect.Value, bool) {
	v = derefValue(v)
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	idx, ok := fieldIndices(v.Type())[name]
	if !ok {
		return reflect.Value{}, false
	}
	return v.Field(idx), true
}

func fieldIndices(t reflect.Type) map[string]int {
	if cached, ok := fieldCache.Load(t); ok {
		return cached.(map[string]int)
	}
	out := map[string]int{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := protoFieldName(f)
		if name != "" {
			out[name] = i
		}
	}
	fieldCache.Store(t, out)
	return out
}

func protoFieldName(f reflect.StructField) string {
	tag := f.Tag.Get("protobuf")
	for _, part := range strings.Split(tag, ",") {
		if strings.HasPrefix(part, "name=") {
			return part[len("name="):]
		}
	}
	if tag != "" {
		return ""
	}
	jsonTag := f.Tag.Get("json")
	if jsonTag == "" || jsonTag == "-" {
		return ""
	}
	return strings.Split(jsonTag, ",")[0]
}

func structFields(t reflect.Type) []int {
	out := make([]int, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		out = append(out, i)
	}
	return out
}
