//go:build cgo

package logic

import (
	"fmt"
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

const (
	// trichDevWatchBatchChunk bounds the number of bound session ids per
	// grouped query (comfortably under SQLite's variable limit).
	trichDevWatchBatchChunk = 400

	trichDevCountPartsBatchSQL = "select session_id, type, count(*) c from session_part " +
		"where session_id in (%s) group by session_id, type"
	// The batched reasoning/tool queries reproduce each original per-session
	// query's ORDER BY time_created DESC, rowid DESC LIMIT 8/1 via row_number()
	// partitioned by session_id.
	trichDevReasonBatchSQL = "select session_id, time_created, data from (" +
		"select session_id, time_created, data, " +
		"row_number() over (partition by session_id order by time_created desc, rowid desc) as rn " +
		"from session_part where session_id in (%s) and type='reasoning'" +
		") where rn <= 8 order by session_id, rn"
	trichDevToolBatchSQL = "select session_id, time_created, data from (" +
		"select session_id, time_created, data, " +
		"row_number() over (partition by session_id order by time_created desc, rowid desc) as rn " +
		"from session_part where session_id in (%s) and type='tool'" +
		") where rn <= 1 order by session_id, rn"
	trichDevPartTimeBatchSQL = "select session_id, max(time_created) as max_created, " +
		"max(time_updated) as max_updated from session_part " +
		"where session_id in (%s) group by session_id"
)

type trichDevPartTimeAggregate struct {
	created *int64
	updated *int64
}

func trichDevPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

// trichDevQueryWatchLegacyParts runs the original per-session part queries.
// It is only used for a batch chunk whose returned session_id keys do not map
// back to the requested ids (e.g. unusual column affinities), preserving the
// original behavior exactly.
func trichDevQueryWatchLegacyParts(st *sqliteStore, sid string,
	countsByID map[string]map[string]int64,
	reasonsByID map[string][]trichDevSQLPart,
	toolByID map[string]*trichDevSQLPart,
	partTimesByID map[string]trichDevPartTimeAggregate) error {
	countRows, err := st.queryTypedRowsBind(trichDevCountPartsSQL, sid)
	if err != nil {
		return err
	}
	counts := map[string]int64{}
	for _, cr := range countRows {
		typ := trichDevCellString(cr["type"])
		if cr["type"].Kind == sqliteCellNull {
			typ = "null"
		}
		counts[typ] = trichDevCellInt64(cr["c"])
	}
	countsByID[sid] = counts
	reasonRows, err := st.queryTypedRowsBind(trichDevReasonSQL, sid)
	if err != nil {
		return err
	}
	reasons := []trichDevSQLPart{}
	for _, pr := range reasonRows {
		reasons = append(reasons, trichDevSQLPart{
			At:   trichDevCellInt64(pr["time_created"]),
			Data: trichDevCellString(pr["data"]),
		})
	}
	reasonsByID[sid] = reasons
	toolRows, err := st.queryTypedRowsBind(trichDevToolSQL, sid)
	if err != nil {
		return err
	}
	if len(toolRows) > 0 {
		pr := toolRows[0]
		toolByID[sid] = &trichDevSQLPart{
			At:   trichDevCellInt64(pr["time_created"]),
			Data: trichDevCellString(pr["data"]),
		}
	}
	partRows, err := st.queryTypedRowsBind(trichDevPartTimeSQL, sid)
	if err != nil {
		return err
	}
	if len(partRows) > 0 {
		partTimesByID[sid] = trichDevPartTimeAggregate{
			created: trichDevCellIntPtr(partRows[0]["max_created"]),
			updated: trichDevCellIntPtr(partRows[0]["max_updated"]),
		}
	}
	return nil
}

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
	rows, err := func() ([]trichDevSQLRaw, error) {
		out := make([]trichDevSQLRaw, 0, 16)
		err := st.queryDirect(sqlText, params, true, func(sc *sqliteRowScanner) error {
			out = append(out, trichDevSQLRaw{
				ID:          trichDevCellString(sc.Cell(0)),
				ParentID:    trichDevCellTextPtr(sc.Cell(1)),
				Title:       trichDevCellTextPtr(sc.Cell(2)),
				Directory:   trichDevCellTextPtr(sc.Cell(3)),
				Agent:       trichDevCellTextPtr(sc.Cell(4)),
				Model:       trichDevCellTextPtr(sc.Cell(5)),
				TimeCreated: trichDevCellInt64(sc.Cell(6)),
				TimeUpdated: trichDevCellInt64(sc.Cell(7)),
				TimeIdle:    trichDevCellIntPtr(sc.Cell(8)),
				TimeBusy:    trichDevCellIntPtr(sc.Cell(9)),
				IdleOutcome: trichDevCellTextPtr(sc.Cell(10)),
				Counts:      map[string]int64{},
				Reasons:     []trichDevSQLPart{},
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return rows, nil
	}

	ids := make([]string, 0, len(rows))
	seenIDs := make(map[string]bool, len(rows))
	for _, row := range rows {
		if !seenIDs[row.ID] {
			seenIDs[row.ID] = true
			ids = append(ids, row.ID)
		}
	}
	countsByID := make(map[string]map[string]int64, len(ids))
	reasonsByID := make(map[string][]trichDevSQLPart, len(ids))
	toolByID := make(map[string]*trichDevSQLPart, len(ids))
	partTimesByID := make(map[string]trichDevPartTimeAggregate, len(ids))
	for start := 0; start < len(ids); start += trichDevWatchBatchChunk {
		end := start + trichDevWatchBatchChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		chunkSet := make(map[string]bool, len(chunk))
		for _, sid := range chunk {
			chunkSet[sid] = true
		}
		marks := trichDevPlaceholders(len(chunk))
		unknownKey := false

		chunkCounts := make(map[string]map[string]int64, len(chunk))
		if err := st.queryDirect(fmt.Sprintf(trichDevCountPartsBatchSQL, marks), chunk, true, func(sc *sqliteRowScanner) error {
			sid := sc.Text(0)
			if !chunkSet[sid] {
				unknownKey = true
				return nil
			}
			typ := "null"
			if typeCell := sc.Cell(1); typeCell.Kind != sqliteCellNull {
				typ = trichDevCellString(typeCell)
			}
			counts := chunkCounts[sid]
			if counts == nil {
				counts = map[string]int64{}
				chunkCounts[sid] = counts
			}
			counts[typ] = trichDevCellInt64(sc.Cell(2))
			return nil
		}); err != nil {
			return nil, err
		}

		chunkReasons := make(map[string][]trichDevSQLPart, len(chunk))
		if err := st.queryDirect(fmt.Sprintf(trichDevReasonBatchSQL, marks), chunk, true, func(sc *sqliteRowScanner) error {
			sid := sc.Text(0)
			if !chunkSet[sid] {
				unknownKey = true
				return nil
			}
			chunkReasons[sid] = append(chunkReasons[sid], trichDevSQLPart{
				At:   trichDevCellInt64(sc.Cell(1)),
				Data: trichDevCellString(sc.Cell(2)),
			})
			return nil
		}); err != nil {
			return nil, err
		}

		chunkTool := make(map[string]*trichDevSQLPart, len(chunk))
		if err := st.queryDirect(fmt.Sprintf(trichDevToolBatchSQL, marks), chunk, true, func(sc *sqliteRowScanner) error {
			sid := sc.Text(0)
			if !chunkSet[sid] {
				unknownKey = true
				return nil
			}
			if _, ok := chunkTool[sid]; !ok {
				chunkTool[sid] = &trichDevSQLPart{
					At:   trichDevCellInt64(sc.Cell(1)),
					Data: trichDevCellString(sc.Cell(2)),
				}
			}
			return nil
		}); err != nil {
			return nil, err
		}

		chunkPartTimes := make(map[string]trichDevPartTimeAggregate, len(chunk))
		if err := st.queryDirect(fmt.Sprintf(trichDevPartTimeBatchSQL, marks), chunk, true, func(sc *sqliteRowScanner) error {
			sid := sc.Text(0)
			if !chunkSet[sid] {
				unknownKey = true
				return nil
			}
			chunkPartTimes[sid] = trichDevPartTimeAggregate{
				created: trichDevCellIntPtr(sc.Cell(1)),
				updated: trichDevCellIntPtr(sc.Cell(2)),
			}
			return nil
		}); err != nil {
			return nil, err
		}

		if unknownKey {
			for _, sid := range chunk {
				if err := trichDevQueryWatchLegacyParts(st, sid,
					countsByID, reasonsByID, toolByID, partTimesByID); err != nil {
					return nil, err
				}
			}
			continue
		}
		for sid, counts := range chunkCounts {
			countsByID[sid] = counts
		}
		for sid, reasons := range chunkReasons {
			reasonsByID[sid] = reasons
		}
		for sid, tool := range chunkTool {
			toolByID[sid] = tool
		}
		for sid, partTimes := range chunkPartTimes {
			partTimesByID[sid] = partTimes
		}
	}

	for i := range rows {
		r := &rows[i]
		if counts, ok := countsByID[r.ID]; ok {
			r.Counts = counts
		}
		if reasons, ok := reasonsByID[r.ID]; ok {
			r.Reasons = reasons
		}
		if tool, ok := toolByID[r.ID]; ok {
			r.Tool = tool
		}
		if partTimes, ok := partTimesByID[r.ID]; ok {
			r.MaxPartCreated = partTimes.created
			r.MaxPartUpdated = partTimes.updated
		}
	}
	return rows, nil
}
