package sqlite

import (
	"database/sql"
	"errors"
)

// Two P0.3 releases assigned version 2 to different run journals. Check
// column order under the migration write lock before choosing either path.
func checkV2(tx *sql.Tx) error {
	columns := map[string]string{}
	rows, err := tx.Query(`SELECT m.name, p.name FROM sqlite_schema m, pragma_table_info(m.name) p
 WHERE m.type='table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name,p.cid`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return err
		}
		if columns[table] != "" {
			columns[table] += ","
		}
		columns[table] += column
	}
	if err := rows.Err(); err != nil {
		return err
	}
	const events = "global_id,event_id,mission_id,task_id,sequence,type,source,timestamp,payload_json"
	unknown := errors.New("unrecognized schema v2: expected either the P0.3 runs or attempts layout; preserve the database for inspection")
	if len(columns) != 5 ||
		columns["missions"] != "mission_id,revision,state,reason,goal_json,created_at,updated_at" ||
		columns["tasks"] != "mission_id,task_id,state,contract_digest" ||
		columns["dependencies"] != "mission_id,task_id,prerequisite_id,required_output" {
		return unknown
	}
	switch {
	case columns["events"] == events+",run_id,attempt" && columns["attempts"] == "mission_id,attempt,run_id,workspace,argv_json,pid,pid_start,outcome,exit_code,signal,reason,started_at,ended_at":
		return nil
	case columns["events"] == events && columns["runs"] == "run_id,mission_id,revision,state,record_json":
		return errors.New("legacy P0.3 runs schema v2: back up the database and reconcile runs with the original CLI before upgrading")
	default:
		return unknown
	}
}
