package db

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Rows materializes small API projections so callers can issue subsequent queries
// in the same transaction without holding an open cursor.
type Row map[string]any

func (v Row) String(k string) string { s, _ := v[k].(string); return s }

func (v Row) Int(k string) int64 { i, _ := v[k].(int64); return i }

func (v Row) Bool(k string) bool { b, _ := v[k].(bool); return b }

func (v Row) Days(k string) []int { d, _ := v[k].([]int); return d }

func Rows(q Queryer, stmt string, args ...any) ([]Row, error) {
	r, e := q.Query(stmt, args...)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	cols, e := r.Columns()
	if e != nil {
		return nil, e
	}
	result := []Row{}
	vals := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = &vals[i]
	}
	for r.Next() {
		if e = r.Scan(dest...); e != nil {
			return nil, e
		}
		row := Row{}
		for i, k := range cols {
			v := vals[i]
			if strings.HasSuffix(k, "_days_json") {
				k = strings.TrimSuffix(k, "_json")
				if v != nil {
					var d []int
					if e = json.Unmarshal([]byte(v.(string)), &d); e != nil {
						return nil, e
					}
					v = d
				}
			}
			switch k {
			case "telegram_linked", "telegram_enabled", "telegram_blocked", "email_enabled", "kratos_email_verified", "custom_email_verified", "notify_paused", "cert_covers_host", "chain_trusted":
				if v != nil {
					v = v == int64(1)
				}
			}
			row[k] = v
		}
		result = append(result, row)
	}
	return result, r.Err()
}

func One(q Queryer, stmt string, args ...any) (Row, error) {
	r, e := Rows(q, stmt, args...)
	if e != nil {
		return nil, e
	}
	if len(r) == 0 {
		return nil, sql.ErrNoRows
	}
	return r[0], nil
}
