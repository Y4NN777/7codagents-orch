package sqlite

import (
	"database/sql"
	"errors"
)

// Two P0.3 releases assigned version 2 to different run journals. Check
// column order under the migration write lock before choosing either path.
func prepareV2(tx *sql.Tx) error {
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
		return upgradeLegacyRuns(tx)
	default:
		return unknown
	}
}

// The original CLI did not record all the fields of an attempt. Retain
// completed records verbatim and keep the original run.* events readable.
// Never infer termination from the mission state. The caller commits these
// changes together with v3, or rolls back to the original v2 layout.
func upgradeLegacyRuns(tx *sql.Tx) error {
	var unresolved, invalid int
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM runs WHERE state IS NOT 'Finished')`).Scan(&unresolved); err != nil {
		return err
	}
	if unresolved != 0 {
		return errors.New("legacy P0.3: reconcile outstanding runs with the original CLI before upgrading")
	}
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM runs WHERE
 CASE WHEN json_valid(record_json) THEN
 json_extract(record_json,'$.schema_version') IS NOT '1' OR
 json_extract(record_json,'$.state') IS NOT 'Finished' OR
 json_type(record_json,'$.termination_confirmed') IS NOT 'true' OR
 json_extract(record_json,'$.run_id') IS NOT run_id OR
 json_extract(record_json,'$.mission_id') IS NOT mission_id OR
 json_extract(record_json,'$.revision') IS NOT revision OR
 coalesce(json_extract(record_json,'$.reason'),'')=''
 ELSE 1 END)`).Scan(&invalid); err != nil {
		return err
	}
	if invalid != 0 {
		return errors.New("legacy P0.3: inconsistent run record or unconfirmed termination; inspect the original database")
	}
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&invalid); err != nil {
		return err
	}
	if invalid != 0 {
		return errors.New("legacy P0.3: inconsistent foreign keys")
	}
	if _, err := tx.Exec("ALTER TABLE runs RENAME TO legacy_runs"); err != nil {
		return err
	}
	for _, step := range migrations {
		if step.version == 2 {
			for _, stmt := range step.stmts {
				if _, err := tx.Exec(stmt); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return errors.New("missing audited schema v2 migration")
}
