//go:build cgo

package logic

import (
	"strconv"
	"strings"
)

const (
	trichDevCountPartsSQL = "select type, count(*) c from session_part where session_id=? group by type"
	trichDevReasonSQL     = "select time_created, data from session_part " +
		"where session_id=? and type='reasoning' order by time_created desc, rowid desc limit 8"
	trichDevToolSQL = "select time_created, data from session_part " +
		"where session_id=? and type='tool' order by time_created desc, rowid desc limit 1"
	trichDevPartTimeSQL = "select max(time_created) as max_created, " +
		"max(time_updated) as max_updated from session_part where session_id=?"
)

func trichDevCellString(c sqliteCell) string {
	switch c.Kind {
	case sqliteCellText:
		return c.Text
	case sqliteCellInt:
		return strconv.FormatInt(c.Int, 10)
	case sqliteCellFloat:
		return jsNumberString(c.Float)
	}
	return ""
}

func trichDevCellTextPtr(c sqliteCell) *string {
	switch c.Kind {
	case sqliteCellText:
		v := c.Text
		return &v
	case sqliteCellInt:
		v := strconv.FormatInt(c.Int, 10)
		return &v
	case sqliteCellFloat:
		v := jsNumberString(c.Float)
		return &v
	}
	return nil
}

func trichDevCellInt64(c sqliteCell) int64 {
	switch c.Kind {
	case sqliteCellInt:
		return c.Int
	case sqliteCellFloat:
		return int64(c.Float)
	case sqliteCellText:
		if n, ok := jsParseNumber(c.Text); ok {
			return int64(n)
		}
	}
	return 0
}

func trichDevCellIntPtr(c sqliteCell) *int64 {
	switch c.Kind {
	case sqliteCellInt:
		v := c.Int
		return &v
	case sqliteCellFloat:
		v := int64(c.Float)
		return &v
	case sqliteCellText:
		if n, ok := jsParseNumber(c.Text); ok {
			v := int64(n)
			return &v
		}
	}
	return nil
}

func trichDevQueryWatch(q trichDevWatchQuery) ([]trichDevSQLRaw, error) {
	st, err := openSQLiteStoreReadOnly(q.DBPath)
	if err != nil {
		return nil, err
	}
	defer st.close()
	for _, stmt := range []string{
		trichDevCountPartsSQL, trichDevReasonSQL, trichDevToolSQL, trichDevPartTimeSQL,
	} {
		if err := st.validateSQL(stmt); err != nil {
			return nil, err
		}
	}
	filters := []string{}
	params := []string{}
	if q.FilterSession {
		filters = append(filters, "id = ?")
		params = append(params, q.Session)
	} else {
		if q.FilterParent {
			filters = append(filters, "parent_id = ?")
			params = append(params, q.Parent)
		}
		if q.FilterDirectory {
			filters = append(filters, "directory = ?")
			params = append(params, q.Directory)
		}
		if !q.All {
			filters = append(filters, "(time_idle IS NULL OR time_busy > time_idle)")
		}
		if q.ExcludeSessionID != "" {
			filters = append(filters, "id <> ?")
			params = append(params, q.ExcludeSessionID)
		}
	}
	where := ""
	if len(filters) > 0 {
		where = " where " + strings.Join(filters, " and ")
	}
	sqlText := "select id, parent_id, title, directory, agent, model, time_created, " +
		"time_updated, time_idle, time_busy, idle_outcome from session_v2" +
		where + " order by time_updated desc"
	if !q.HideStale {
		sqlText += " limit " + strconv.Itoa(q.Limit)
	}
	rows, err := st.queryTypedRowsBind(sqlText, params...)
	if err != nil {
		return nil, err
	}
	out := make([]trichDevSQLRaw, 0, len(rows))
	for _, row := range rows {
		r := trichDevSQLRaw{
			ID:          trichDevCellString(row["id"]),
			ParentID:    trichDevCellTextPtr(row["parent_id"]),
			Title:       trichDevCellTextPtr(row["title"]),
			Directory:   trichDevCellTextPtr(row["directory"]),
			Agent:       trichDevCellTextPtr(row["agent"]),
			Model:       trichDevCellTextPtr(row["model"]),
			TimeCreated: trichDevCellInt64(row["time_created"]),
			TimeUpdated: trichDevCellInt64(row["time_updated"]),
			TimeIdle:    trichDevCellIntPtr(row["time_idle"]),
			TimeBusy:    trichDevCellIntPtr(row["time_busy"]),
			IdleOutcome: trichDevCellTextPtr(row["idle_outcome"]),
			Counts:      map[string]int64{},
			Reasons:     []trichDevSQLPart{},
		}
		countRows, err := st.queryTypedRowsBind(trichDevCountPartsSQL, r.ID)
		if err != nil {
			return nil, err
		}
		for _, cr := range countRows {
			typ := trichDevCellString(cr["type"])
			if cr["type"].Kind == sqliteCellNull {
				typ = "null"
			}
			r.Counts[typ] = trichDevCellInt64(cr["c"])
		}
		reasonRows, err := st.queryTypedRowsBind(trichDevReasonSQL, r.ID)
		if err != nil {
			return nil, err
		}
		for _, pr := range reasonRows {
			r.Reasons = append(r.Reasons, trichDevSQLPart{
				At:   trichDevCellInt64(pr["time_created"]),
				Data: trichDevCellString(pr["data"]),
			})
		}
		toolRows, err := st.queryTypedRowsBind(trichDevToolSQL, r.ID)
		if err != nil {
			return nil, err
		}
		if len(toolRows) > 0 {
			pr := toolRows[0]
			r.Tool = &trichDevSQLPart{
				At:   trichDevCellInt64(pr["time_created"]),
				Data: trichDevCellString(pr["data"]),
			}
		}
		partRows, err := st.queryTypedRowsBind(trichDevPartTimeSQL, r.ID)
		if err != nil {
			return nil, err
		}
		if len(partRows) > 0 {
			r.MaxPartCreated = trichDevCellIntPtr(partRows[0]["max_created"])
			r.MaxPartUpdated = trichDevCellIntPtr(partRows[0]["max_updated"])
		}
		out = append(out, r)
	}
	return out, nil
}
