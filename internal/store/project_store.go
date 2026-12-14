package store

import (
	"context"
	"database/sql"
	"errors"

	"odysseus/internal/db"
	"odysseus/internal/id"
)

// ListProjects は案件を終了日順で返します。status が空なら全状態、そうでなければその状態だけです。
func (s *Store) ListProjects(ctx context.Context, status string) ([]Project, error) {
	query := projectSelect
	var args []any
	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY CASE WHEN end_date IS NULL THEN '9999-12-31' ELSE end_date END, code`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjects(rows)
}

// GetProject は projectID の案件を返します。無ければ ErrNotFound です。
func (s *Store) GetProject(ctx context.Context, projectID string) (Project, error) {
	return scanProject(s.db.QueryRow(ctx, projectSelect+` WHERE id = ?`, projectID))
}

// SaveProject は project と lines をまとめて保存します。project.ID が空なら新規です。
// アサインが残っている工程を lines から外すと ErrInUse です。戻り値は案件 ID です。
func (s *Store) SaveProject(ctx context.Context, project Project, lines []LineWrite) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := saveProjectTx(ctx, tx, project, lines)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// SaveProjectAll は案件、工程明細、タスク、責任者を1つのトランザクションで保存します。
// project と lines は SaveProject、tasksByProcess は ReplaceTasksByProcess、managerIDs は ReplaceProjectManagers と同じ意味です。
// どこかで失敗したら全部戻します。戻り値は案件 ID です。
func (s *Store) SaveProjectAll(ctx context.Context, project Project, lines []LineWrite, tasksByProcess map[string][]TaskWrite, managerIDs []string) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := saveProjectTx(ctx, tx, project, lines)
	if err != nil {
		return "", err
	}
	if err := replaceTasksTx(ctx, tx, id, tasksByProcess); err != nil {
		return "", err
	}
	if err := replaceManagersTx(ctx, tx, id, managerIDs); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

// saveProjectTx は SaveProject の中身を、呼び出し側のトランザクション tx で行います。
func saveProjectTx(ctx context.Context, tx *db.Tx, project Project, lines []LineWrite) (string, error) {
	var err error
	stamp := now()
	if project.ID == "" {
		project.ID = newID()
		_, err = tx.Exec(ctx, `
			INSERT INTO project (id, code, name, order_amount, start_date, end_date, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			project.ID, project.Code, project.Name, ni(project.OrderAmount), ns(project.StartDate), ns(project.EndDate), project.Status, stamp, stamp)
	} else {
		res, execErr := tx.Exec(ctx, `
			UPDATE project
			SET code = ?, name = ?, order_amount = ?, start_date = ?, end_date = ?, status = ?, updated_at = ?
			WHERE id = ?`,
			project.Code, project.Name, ni(project.OrderAmount), ns(project.StartDate), ns(project.EndDate), project.Status, stamp, project.ID)
		if execErr != nil {
			err = execErr
		} else {
			err = missing(res)
		}
	}
	if err != nil {
		return "", mapWriteErr(err)
	}
	existing, err := listLines(ctx, tx, project.ID)
	if err != nil {
		return "", err
	}
	byProcess := map[string]ProcessLine{}
	for _, line := range existing {
		byProcess[line.ProcessID] = line
	}
	kept := map[string]bool{}
	for _, line := range lines {
		if ex, ok := byProcess[line.ProcessID]; ok {
			_, err = tx.Exec(ctx, `
				UPDATE project_process
				SET start_date = ?, end_date = ?, planned_minutes = ?, budget_yen = ?, updated_at = ?
				WHERE id = ?`,
				ns(line.StartDate), ns(line.EndDate), line.PlannedMinutes, ni(line.BudgetYen), stamp, ex.ID)
			kept[ex.ID] = true
		} else {
			_, err = tx.Exec(ctx, `
				INSERT INTO project_process (
					id, project_id, process_id, start_date, end_date, planned_minutes, budget_yen, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				newID(), project.ID, line.ProcessID, ns(line.StartDate), ns(line.EndDate), line.PlannedMinutes, ni(line.BudgetYen), stamp, stamp)
		}
		if err != nil {
			return "", mapWriteErr(err)
		}
	}
	for _, ex := range existing {
		if kept[ex.ID] {
			continue
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM assignment WHERE project_process_id = ?`, ex.ID).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "", &InUseError{Name: ex.ProcessName}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM project_process WHERE id = ?`, ex.ID); err != nil {
			return "", err
		}
	}
	return project.ID, nil
}

// DeleteProject は projectID の案件を、工程、アサイン、実績ごと削除します。
func (s *Store) DeleteProject(ctx context.Context, projectID string) error {
	res, err := s.db.Exec(ctx, `DELETE FROM project WHERE id = ?`, projectID)
	if err != nil {
		return mapWriteErr(err)
	}
	return missing(res)
}

// ListProjectManagerIDs は projectID の責任者（人材 ID）を、コード順で返します。
func (s *Store) ListProjectManagerIDs(ctx context.Context, projectID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT pm.person_id
		FROM project_manager pm
		JOIN person ON person.id = pm.person_id
		WHERE pm.project_id = ?
		ORDER BY person.code, person.name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ListManagedProjectIDs は personID が責任者になっている案件 ID を返します。
func (s *Store) ListManagedProjectIDs(ctx context.Context, personID string) ([]string, error) {
	rows, err := s.db.Query(ctx, `
		SELECT project_id FROM project_manager WHERE person_id = ? ORDER BY project_id`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// IsProjectManager は personID が projectID の責任者なら真です。
func (s *Store) IsProjectManager(ctx context.Context, projectID, personID string) (bool, error) {
	var n int
	err := s.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM project_manager WHERE project_id = ? AND person_id = ?`,
		projectID, personID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ReplaceProjectManagers は projectID の責任者を personIDs で置き換えます。
// 存在しない人材や責任者権限のない人材は ErrNotFound です。無効でも権限があれば残せます。
func (s *Store) ReplaceProjectManagers(ctx context.Context, projectID string, personIDs []string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := replaceManagersTx(ctx, tx, projectID, personIDs); err != nil {
		return err
	}
	return tx.Commit()
}

// replaceManagersTx は ReplaceProjectManagers の中身を、呼び出し側のトランザクション tx で行います。
func replaceManagersTx(ctx context.Context, tx *db.Tx, projectID string, personIDs []string) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM project WHERE id = ?`, projectID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	seen := map[string]bool{}
	var unique []string
	for _, id := range personIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	for _, id := range unique {
		var manager int
		err := tx.QueryRow(ctx, `SELECT is_manager FROM person WHERE id = ?`, id).Scan(&manager)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if manager == 0 {
			return ErrNotFound
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM project_manager WHERE project_id = ?`, projectID); err != nil {
		return err
	}
	stamp := now()
	for _, id := range unique {
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_manager (project_id, person_id, created_at) VALUES (?, ?, ?)`,
			projectID, id, stamp); err != nil {
			return mapWriteErr(err)
		}
	}
	return nil
}

// ListAssigneesOnManagedProjects は personID が責任者の完了前案件にアサインがある人材を返します。
func (s *Store) ListAssigneesOnManagedProjects(ctx context.Context, personID string) ([]OpenAssignee, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT person.id, person.code, person.name
		FROM person
		JOIN assignment a ON a.person_id = person.id
		JOIN project_process pp ON pp.id = a.project_process_id
		JOIN project ON project.id = pp.project_id
		JOIN project_manager pm ON pm.project_id = project.id
		WHERE pm.person_id = ? AND project.status <> 'closed'
		ORDER BY person.code, person.name`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpenAssignee
	for rows.Next() {
		var a OpenAssignee
		if err := rows.Scan(&a.ID, &a.Code, &a.Name); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListProcessLines は projectID の工程明細を、工程の並び順で返します。
func (s *Store) ListProcessLines(ctx context.Context, projectID string) ([]ProcessLine, error) {
	return listLines(ctx, s.db, projectID)
}

// ListProcessLinesForProjects は projectIDs の工程明細を、工程の並び順で返します。
func (s *Store) ListProcessLinesForProjects(ctx context.Context, projectIDs []string) ([]ProcessLine, error) {
	return s.linesForProjects(ctx, projectIDs)
}

// GetProcessLine は lineID の工程明細を返します。
func (s *Store) GetProcessLine(ctx context.Context, lineID string) (ProcessLine, error) {
	row := s.db.QueryRow(ctx, lineSelect+` WHERE pp.id = ?`, lineID)
	return scanLine(row)
}

// ListAssignmentsByProject は projectID のアサインを、工程順、人材コード順で返します。
func (s *Store) ListAssignmentsByProject(ctx context.Context, projectID string) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, assignmentSelect+`
		WHERE pp.project_id = ?
		ORDER BY process.sort_order, process.name, person.code`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

// ListPersonAssignments は projectID のうち、personID 本人のアサインだけを返します。
func (s *Store) ListPersonAssignments(ctx context.Context, projectID, personID string) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, assignmentSelect+`
		WHERE pp.project_id = ? AND a.person_id = ?
		ORDER BY process.sort_order, process.name`, projectID, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

// GetAssignment は assignmentID のアサインを返します。
func (s *Store) GetAssignment(ctx context.Context, assignmentID string) (Assignment, error) {
	return scanAssignment(s.db.QueryRow(ctx, assignmentSelect+` WHERE a.id = ?`, assignmentID))
}

// CreateAssignment は in を登録し、新しいアサイン ID を返します。
// 同じ工程に同じ人がいると ErrConflict です。
func (s *Store) CreateAssignment(ctx context.Context, in AssignmentWrite) (string, error) {
	assignmentID := newID()
	_, err := s.db.Exec(ctx, `
		INSERT INTO assignment (
			id, project_process_id, person_id, role_id, start_date, end_date, rate_kind, planned_cost_yen, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		assignmentID, in.ProjectProcessID, in.PersonID, in.RoleID, in.StartDate, in.EndDate, in.RateKind, in.PlannedCostYen, now(), now())
	if err != nil {
		return "", mapWriteErr(err)
	}
	return assignmentID, nil
}

// UpdateAssignment は assignmentID のアサインを in の内容に更新します。工程の付け替えはしません。
func (s *Store) UpdateAssignment(ctx context.Context, assignmentID string, in AssignmentWrite) error {
	res, err := s.db.Exec(ctx, `
		UPDATE assignment
		SET person_id = ?, role_id = ?, start_date = ?, end_date = ?, rate_kind = ?, planned_cost_yen = ?, updated_at = ?
		WHERE id = ?`,
		in.PersonID, in.RoleID, in.StartDate, in.EndDate, in.RateKind, in.PlannedCostYen, now(), assignmentID)
	if err != nil {
		return mapWriteErr(err)
	}
	return missing(res)
}

// DeleteAssignment は assignmentID のアサインと、それにぶら下がる実績を削除します。
func (s *Store) DeleteAssignment(ctx context.Context, assignmentID string) error {
	res, err := s.db.Exec(ctx, `DELETE FROM assignment WHERE id = ?`, assignmentID)
	if err != nil {
		return mapWriteErr(err)
	}
	return missing(res)
}

// RecalcPlannedCosts は projectID の予定原価を、各アサインの開始日時点の単価と単価種別で計算し直します。
// updated は更新した件数、missingNames は単価が無くて見送った人の「人材名 / 役割名 (単価種別)」です。
func (s *Store) RecalcPlannedCosts(ctx context.Context, projectID string) (updated int, missingNames []string, err error) {
	assignments, err := s.ListAssignmentsByProject(ctx, projectID)
	if err != nil {
		return 0, nil, err
	}
	for _, a := range assignments {
		rate, ok, err := s.FindRate(ctx, a.PersonID, a.RoleID, a.StartDate)
		if err != nil {
			return updated, missingNames, err
		}
		cost, okCost := plannedCostForKind(a.StartDate, a.EndDate, a.RateKind, rate, ok)
		if !okCost {
			missingNames = append(missingNames, a.PersonName+" / "+a.RoleName+" ("+a.RateKind+")")
			continue
		}
		if _, err := s.db.Exec(ctx, `UPDATE assignment SET planned_cost_yen = ?, updated_at = ? WHERE id = ?`, cost, now(), a.ID); err != nil {
			return updated, missingNames, err
		}
		updated++
	}
	return updated, missingNames, nil
}

// RateKindOK は kind に合う単価が rate にあるとき true です。0 円も有効です。
func RateKindOK(kind string, rate Rate, hasRate bool) bool {
	if !hasRate {
		return false
	}
	switch kind {
	case RateKindMonthly:
		return rate.MonthlyYen != nil
	case RateKindHourly:
		return rate.HourlyYen != nil
	default:
		return false
	}
}

// RatePositive は kind に合う単価が設定済みかつ 0 円超のとき true です。
// 0 円単価（OJT など）はアサイン可能でも、スケジュールのキャパと実績表示には含めません。
func RatePositive(kind string, rate Rate, hasRate bool) bool {
	if !RateKindOK(kind, rate, hasRate) {
		return false
	}
	if kind == RateKindMonthly {
		return *rate.MonthlyYen > 0
	}
	return *rate.HourlyYen > 0
}

// plannedCostForKind は start〜end の予定原価です。kind に合う単価が rate に無いときは false です。
// 準委任は案件横断の受注金額比按分で求めるため、アサインには 0 を保存します。
func plannedCostForKind(start, end, kind string, rate Rate, hasRate bool) (int64, bool) {
	if !RateKindOK(kind, rate, hasRate) {
		return 0, false
	}
	if kind == RateKindMonthly {
		return 0, true
	}
	return 0, true
}

// HasPersonActualEntries は personID に from 以上 until 未満の実績が1件でもあれば真です。
// 完了案件も含みます。Excel 出力ボタンの表示判定に使います。
func (s *Store) HasPersonActualEntries(ctx context.Context, personID, from, until string) (bool, error) {
	query := `
		SELECT 1
		FROM time_entry e
		JOIN assignment a ON a.id = e.assignment_id
		WHERE a.person_id = ?`
	args := []any{personID}
	if from != "" {
		query += ` AND e.work_date >= ?`
		args = append(args, from)
	}
	if until != "" {
		query += ` AND e.work_date < ?`
		args = append(args, until)
	}
	query += ` LIMIT 1`
	var one int
	err := s.db.QueryRow(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ListPersonActualEntries は personID の実績を、案件・工程・タスク名付きで返します。
// from 以上 until 未満の作業日に限ります。完了案件も含みます。
func (s *Store) ListPersonActualEntries(ctx context.Context, personID, from, until string) ([]ActualEntry, error) {
	query := `
		SELECT project.id, project.code, project.name, process.name,
			COALESCE(t.id, ''), COALESCE(t.name, ''), e.work_date, e.minutes
		FROM time_entry e
		JOIN assignment a ON a.id = e.assignment_id
		JOIN project_process pp ON pp.id = a.project_process_id
		JOIN project ON project.id = pp.project_id
		JOIN process ON process.id = pp.process_id
		LEFT JOIN project_task t ON t.id = e.task_id
		WHERE a.person_id = ?`
	args := []any{personID}
	if from != "" {
		query += ` AND e.work_date >= ?`
		args = append(args, from)
	}
	if until != "" {
		query += ` AND e.work_date < ?`
		args = append(args, until)
	}
	query += ` ORDER BY project.code, process.sort_order, process.name, t.sort_order, t.name, e.work_date`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActualEntry
	for rows.Next() {
		var e ActualEntry
		if err := rows.Scan(
			&e.ProjectID, &e.ProjectCode, &e.ProjectName, &e.ProcessName,
			&e.TaskID, &e.TaskName, &e.WorkDate, &e.Minutes,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListEntries は assignmentIDs の実績を返します。
// from 以上 until 未満の作業日に限ります。どちらかが空なら、その端は制限しません。
func (s *Store) ListEntries(ctx context.Context, assignmentIDs []string, from, until string) ([]TimeEntry, error) {
	if len(assignmentIDs) == 0 {
		return nil, nil
	}
	query := `
		SELECT id, assignment_id, task_id, work_date, minutes
		FROM time_entry
		WHERE assignment_id IN (` + placeholders(len(assignmentIDs)) + `)`
	args := argsOf(assignmentIDs)
	if from != "" {
		query += ` AND work_date >= ?`
		args = append(args, from)
	}
	if until != "" {
		query += ` AND work_date < ?`
		args = append(args, until)
	}
	query += ` ORDER BY work_date, assignment_id, task_id`
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimeEntry
	for rows.Next() {
		var e TimeEntry
		var taskID sql.NullString
		if err := rows.Scan(&e.ID, &e.AssignmentID, &taskID, &e.WorkDate, &e.Minutes); err != nil {
			return nil, err
		}
		if taskID.Valid {
			e.TaskID = taskID.String
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveDay は cells を1つのトランザクションで保存します。分が 0 以下の要素は削除です。
// 同じアサイン・作業日でも、タスクが違えば別行です。TaskID が空なら task_id IS NULL を対象にします。
func (s *Store) SaveDay(ctx context.Context, cells []DayCell) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now()
	for _, cell := range cells {
		if cell.Minutes <= 0 {
			if err := deleteDayCell(ctx, tx, cell); err != nil {
				return err
			}
			continue
		}
		entryID, err := findDayCellID(ctx, tx, cell)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.Exec(ctx, `
				INSERT INTO time_entry (id, assignment_id, task_id, work_date, minutes, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				newID(), cell.AssignmentID, nullIfEmpty(cell.TaskID), cell.WorkDate, cell.Minutes, stamp, stamp)
		} else if err == nil {
			_, err = tx.Exec(ctx, `UPDATE time_entry SET minutes = ?, updated_at = ? WHERE id = ?`, cell.Minutes, stamp, entryID)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// deleteDayCell は cell に対応する実績行を消します。
func deleteDayCell(ctx context.Context, tx *db.Tx, cell DayCell) error {
	if cell.TaskID == "" {
		_, err := tx.Exec(ctx, `DELETE FROM time_entry WHERE assignment_id = ? AND work_date = ? AND task_id IS NULL`,
			cell.AssignmentID, cell.WorkDate)
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM time_entry WHERE assignment_id = ? AND work_date = ? AND task_id = ?`,
		cell.AssignmentID, cell.WorkDate, cell.TaskID)
	return err
}

// findDayCellID は cell に対応する実績行の ID を返します。無ければ sql.ErrNoRows です。
func findDayCellID(ctx context.Context, tx *db.Tx, cell DayCell) (string, error) {
	var entryID string
	var err error
	if cell.TaskID == "" {
		err = tx.QueryRow(ctx, `SELECT id FROM time_entry WHERE assignment_id = ? AND work_date = ? AND task_id IS NULL`,
			cell.AssignmentID, cell.WorkDate).Scan(&entryID)
	} else {
		err = tx.QueryRow(ctx, `SELECT id FROM time_entry WHERE assignment_id = ? AND work_date = ? AND task_id = ?`,
			cell.AssignmentID, cell.WorkDate, cell.TaskID).Scan(&entryID)
	}
	return entryID, err
}

// nullIfEmpty は value が空なら NULL、そうでなければ value を返します（SQL バインド用）。
func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// ListPersonOpenAssignments は personID の、完了前案件へのアサインを案件・工程順で返します。
func (s *Store) ListPersonOpenAssignments(ctx context.Context, personID string) ([]Assignment, error) {
	rows, err := s.db.Query(ctx, assignmentSelect+`
		WHERE a.person_id = ? AND project.status <> 'closed'
		ORDER BY project.code, process.sort_order, process.name`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

// ListAssigneesOnOpenProjects は完了前案件にアサインがある人材を、コード順で返します。
func (s *Store) ListAssigneesOnOpenProjects(ctx context.Context) ([]OpenAssignee, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT person.id, person.code, person.name
		FROM person
		JOIN assignment a ON a.person_id = person.id
		JOIN project_process pp ON pp.id = a.project_process_id
		JOIN project ON project.id = pp.project_id
		WHERE project.status <> 'closed'
		ORDER BY person.code, person.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpenAssignee
	for rows.Next() {
		var a OpenAssignee
		if err := rows.Scan(&a.ID, &a.Code, &a.Name); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAssignedProjects は personID がアサインされ、まだ完了していない案件を返します。
func (s *Store) ListAssignedProjects(ctx context.Context, personID string) ([]Project, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT p.id, p.code, p.name, p.order_amount, p.start_date, p.end_date, p.status
		FROM project p
		JOIN project_process pp ON pp.project_id = p.id
		JOIN assignment a ON a.project_process_id = pp.id
		WHERE a.person_id = ? AND p.status <> 'closed'
		ORDER BY p.code`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjects(rows)
}

// ListOpenProjectsWithAssignments はアサインがあり、まだ完了していない案件を返します。
// 管理者が他人の実績を入れるときの一覧に使います。
func (s *Store) ListOpenProjectsWithAssignments(ctx context.Context) ([]Project, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT p.id, p.code, p.name, p.order_amount, p.start_date, p.end_date, p.status
		FROM project p
		JOIN project_process pp ON pp.project_id = p.id
		JOIN assignment a ON a.project_process_id = pp.id
		WHERE p.status <> 'closed'
		ORDER BY p.code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanProjects(rows)
}

// LoadBundle は projectID の予実計算に必要な明細をまとめて返します。
func (s *Store) LoadBundle(ctx context.Context, projectID string) (Bundle, error) {
	project, err := s.GetProject(ctx, projectID)
	if err != nil {
		return Bundle{}, err
	}
	bundles, err := s.loadBundles(ctx, []Project{project})
	if err != nil {
		return Bundle{}, err
	}
	return bundles[0], nil
}

// LoadBundlesByStatus は status の案件全部について、予実計算用の明細を返します。
func (s *Store) LoadBundlesByStatus(ctx context.Context, status string) ([]Bundle, error) {
	projects, err := s.ListProjects(ctx, status)
	if err != nil {
		return nil, err
	}
	return s.loadBundles(ctx, projects)
}

// LoadBundlesByIDs は projectIDs の予実用 Bundle を、渡した ID の順で返します。
// 存在しない ID は飛ばします。
func (s *Store) LoadBundlesByIDs(ctx context.Context, projectIDs []string) ([]Bundle, error) {
	if len(projectIDs) == 0 {
		return nil, nil
	}
	var projects []Project
	for _, id := range projectIDs {
		project, err := s.GetProject(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		projects = append(projects, project)
	}
	return s.loadBundles(ctx, projects)
}

// ExpandMonthlyPeers は seeds にいる準委任人材が他案件にも入っているとき、その案件の Bundle を足して返します。
// 準委任の受注金額比按分の母数用です。seeds に無い案件だけ追加し、seeds の後ろに続けます。
func (s *Store) ExpandMonthlyPeers(ctx context.Context, seeds []Bundle) ([]Bundle, error) {
	personSeen := map[string]struct{}{}
	var personIDs []string
	projectSeen := map[string]struct{}{}
	for _, b := range seeds {
		projectSeen[b.Project.ID] = struct{}{}
		for _, a := range b.Assignments {
			if a.RateKind != RateKindMonthly {
				continue
			}
			if _, ok := personSeen[a.PersonID]; ok {
				continue
			}
			personSeen[a.PersonID] = struct{}{}
			personIDs = append(personIDs, a.PersonID)
		}
	}
	if len(personIDs) == 0 {
		return seeds, nil
	}
	peerIDs, err := s.projectIDsWithMonthlyPeople(ctx, personIDs)
	if err != nil {
		return nil, err
	}
	var extra []string
	for _, id := range peerIDs {
		if _, ok := projectSeen[id]; ok {
			continue
		}
		projectSeen[id] = struct{}{}
		extra = append(extra, id)
	}
	if len(extra) == 0 {
		return seeds, nil
	}
	more, err := s.LoadBundlesByIDs(ctx, extra)
	if err != nil {
		return nil, err
	}
	return append(append([]Bundle{}, seeds...), more...), nil
}

// projectIDsWithMonthlyPeople は personIDs が準委任で入っている案件 ID を返します。
func (s *Store) projectIDsWithMonthlyPeople(ctx context.Context, personIDs []string) ([]string, error) {
	if len(personIDs) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT pp.project_id
		FROM assignment a
		JOIN project_process pp ON pp.id = a.project_process_id
		WHERE a.rate_kind = ? AND a.person_id IN (`+placeholders(len(personIDs))+`)`,
		append([]any{RateKindMonthly}, argsOf(personIDs)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// loadBundles は projects の並びに合わせて、工程、アサイン、実績、単価を読みます。
func (s *Store) loadBundles(ctx context.Context, projects []Project) ([]Bundle, error) {
	out := make([]Bundle, len(projects))
	if len(projects) == 0 {
		return out, nil
	}
	index := map[string]int{}
	ids := make([]string, len(projects))
	for i, project := range projects {
		out[i].Project = project
		index[project.ID] = i
		ids[i] = project.ID
	}
	lines, err := s.linesForProjects(ctx, ids)
	if err != nil {
		return nil, err
	}
	lineIDs := make([]string, 0, len(lines))
	lineProject := map[string]string{}
	for _, line := range lines {
		out[index[line.ProjectID]].Lines = append(out[index[line.ProjectID]].Lines, line)
		lineIDs = append(lineIDs, line.ID)
		lineProject[line.ID] = line.ProjectID
	}
	tasks, err := s.ListTasksForProjects(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		out[index[task.ProjectID]].Tasks = append(out[index[task.ProjectID]].Tasks, task)
	}
	assignments, err := s.assignmentsForLines(ctx, lineIDs)
	if err != nil {
		return nil, err
	}
	assignmentIDs := make([]string, 0, len(assignments))
	personIDs := map[string]struct{}{}
	assignmentProject := map[string]string{}
	for _, a := range assignments {
		projectID := lineProject[a.ProjectProcessID]
		out[index[projectID]].Assignments = append(out[index[projectID]].Assignments, a)
		assignmentIDs = append(assignmentIDs, a.ID)
		personIDs[a.PersonID] = struct{}{}
		assignmentProject[a.ID] = projectID
	}
	entries, err := s.ListEntries(ctx, assignmentIDs, "", "")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		out[index[assignmentProject[e.AssignmentID]]].Entries = append(out[index[assignmentProject[e.AssignmentID]]].Entries, e)
	}
	var people []string
	for personID := range personIDs {
		people = append(people, personID)
	}
	rates, err := s.ratesForPeople(ctx, people)
	if err != nil {
		return nil, err
	}
	for _, rate := range rates {
		for i := range out {
			for _, a := range out[i].Assignments {
				if a.PersonID == rate.PersonID {
					out[i].Rates = append(out[i].Rates, rate)
					break
				}
			}
		}
	}
	return out, nil
}

// linesForProjects は projectIDs に属する工程明細を返します。
func (s *Store) linesForProjects(ctx context.Context, projectIDs []string) ([]ProcessLine, error) {
	if len(projectIDs) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, lineSelect+` WHERE pp.project_id IN (`+placeholders(len(projectIDs))+`) ORDER BY process.sort_order, process.name`, argsOf(projectIDs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanLines(rows)
}

// AssignmentsForLines は lineIDs（工程明細の ID）に属するアサインを返します。
func (s *Store) AssignmentsForLines(ctx context.Context, lineIDs []string) ([]Assignment, error) {
	return s.assignmentsForLines(ctx, lineIDs)
}

// assignmentsForLines は lineIDs（工程明細の ID）に属するアサインを返します。
func (s *Store) assignmentsForLines(ctx context.Context, lineIDs []string) ([]Assignment, error) {
	if len(lineIDs) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, assignmentSelect+` WHERE a.project_process_id IN (`+placeholders(len(lineIDs))+`) ORDER BY person.code`, argsOf(lineIDs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssignments(rows)
}

// ratesForPeople は personIDs の時間単価を全部返します。
func (s *Store) ratesForPeople(ctx context.Context, personIDs []string) ([]Rate, error) {
	if len(personIDs) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, person_id, role_id, '', from_date, hourly_yen, monthly_yen
		FROM person_rate
		WHERE person_id IN (`+placeholders(len(personIDs))+`)`, argsOf(personIDs)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRates(rows)
}

const projectSelect = `SELECT id, code, name, order_amount, start_date, end_date, status FROM project`

const lineSelect = `
	SELECT pp.id, pp.project_id, pp.process_id, process.name, process.color, pp.start_date, pp.end_date, pp.planned_minutes, pp.budget_yen, process.sort_order
	FROM project_process pp
	JOIN process ON process.id = pp.process_id`

const assignmentSelect = `
	SELECT a.id, a.project_process_id, pp.project_id, project.code, project.name, process.name,
		a.person_id, person.code,
		CASE WHEN person.name_kana = '' THEN person.name ELSE person.name || ' ' || person.name_kana END,
		a.role_id, role.name, a.start_date, a.end_date, a.rate_kind, a.planned_cost_yen
	FROM assignment a
	JOIN project_process pp ON pp.id = a.project_process_id
	JOIN project ON project.id = pp.project_id
	JOIN process ON process.id = pp.process_id
	JOIN person ON person.id = a.person_id
	JOIN role ON role.id = a.role_id`

// listLines は q から、projectID の工程明細を読みます。保存処理の途中でも使います。
func listLines(ctx context.Context, q db.Querier, projectID string) ([]ProcessLine, error) {
	rows, err := q.Query(ctx, lineSelect+` WHERE pp.project_id = ? ORDER BY process.sort_order, process.name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanLines(rows)
}

// scanProjects は rows を最後まで Project の列に読みます。
func scanProjects(rows *sql.Rows) ([]Project, error) {
	var out []Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, project)
	}
	return out, rows.Err()
}

// scanProject は row の1件を Project に読みます。無ければ ErrNotFound です。
func scanProject(row scanner) (Project, error) {
	var project Project
	var order sql.NullInt64
	var start, end sql.NullString
	err := row.Scan(&project.ID, &project.Code, &project.Name, &order, &start, &end, &project.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	if order.Valid {
		v := order.Int64
		project.OrderAmount = &v
	}
	if start.Valid {
		project.StartDate = start.String
	}
	if end.Valid {
		project.EndDate = end.String
	}
	return project, nil
}

// scanLines は rows を最後まで ProcessLine の列に読みます。
func scanLines(rows *sql.Rows) ([]ProcessLine, error) {
	var out []ProcessLine
	for rows.Next() {
		line, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, rows.Err()
}

// scanLine は row の1件を ProcessLine に読みます。
func scanLine(row scanner) (ProcessLine, error) {
	var line ProcessLine
	var start, end sql.NullString
	var budget sql.NullInt64
	err := row.Scan(&line.ID, &line.ProjectID, &line.ProcessID, &line.ProcessName, &line.ProcessColor, &start, &end, &line.PlannedMinutes, &budget, &line.SortOrder)
	if errors.Is(err, sql.ErrNoRows) {
		return ProcessLine{}, ErrNotFound
	}
	if err != nil {
		return ProcessLine{}, err
	}
	if start.Valid {
		line.StartDate = start.String
	}
	if end.Valid {
		line.EndDate = end.String
	}
	if budget.Valid {
		v := budget.Int64
		line.BudgetYen = &v
	}
	return line, nil
}

// scanAssignments は rows を最後まで Assignment の列に読みます。
func scanAssignments(rows *sql.Rows) ([]Assignment, error) {
	var out []Assignment
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// scanAssignment は row の1件を Assignment に読みます。
func scanAssignment(row scanner) (Assignment, error) {
	var a Assignment
	err := row.Scan(
		&a.ID, &a.ProjectProcessID, &a.ProjectID, &a.ProjectCode, &a.ProjectName, &a.ProcessName,
		&a.PersonID, &a.PersonCode, &a.PersonName,
		&a.RoleID, &a.RoleName, &a.StartDate, &a.EndDate, &a.RateKind, &a.PlannedCostYen)
	if errors.Is(err, sql.ErrNoRows) {
		return Assignment{}, ErrNotFound
	}
	return a, err
}

// newID は新しい主キーを返します。
func newID() string { return id.New() }
