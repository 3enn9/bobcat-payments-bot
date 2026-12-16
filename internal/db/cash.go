package db

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
)

var ErrLinkedCashEntrySourceFieldsChange = errors.New("linked cash entry fields are controlled by the haul message")

type WorkerCashEntry struct {
	ID          int64     `json:"id"`
	WorkerName  string    `json:"workerName"`
	EntryType   string    `json:"entryType"`
	Amount      float64   `json:"amount"`
	Description string    `json:"description"`
	EntryDate   string    `json:"entryDate"`
	CreatedAt   time.Time `json:"createdAt"`
	LinkedKind  string    `json:"linkedKind,omitempty"`
}

func (d *Database) CreateWorkerCashEntry(workerName, entryType string, amount float64, description, entryDate string) (int64, error) {
	result, err := d.DB.Exec(`
		INSERT INTO worker_cash_entries (worker_name, entry_type, amount, description, entry_date)
		VALUES (?, ?, ?, ?, ?)
	`, workerName, entryType, amount, description, entryDate)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (d *Database) ListWorkerCashEntries(workerName string, limit int) ([]WorkerCashEntry, error) {
	workerName = strings.TrimSpace(workerName)
	if limit <= 0 {
		limit = 20
	}
	rows, err := d.DB.Query(`
		SELECT e.id, e.worker_name, e.entry_type, e.amount, e.description,
		       DATE_FORMAT(e.entry_date, '%Y-%m-%d') AS entry_date, e.created_at,
		       COALESCE(link.kind, '') AS linked_kind
		FROM worker_cash_entries e
		LEFT JOIN bunker_haul_cash_entries link ON link.cash_entry_id = e.id
		WHERE LOWER(e.worker_name) = LOWER(?)
		ORDER BY e.entry_date DESC, e.id DESC
		LIMIT ?
	`, workerName, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WorkerCashEntry, 0)
	for rows.Next() {
		item, err := scanWorkerCashEntryWithLink(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (d *Database) ListWorkerCashEntriesByMonth(workerName string, month time.Time) ([]WorkerCashEntry, error) {
	workerName = strings.TrimSpace(workerName)
	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, month.Location())
	end := start.AddDate(0, 1, 0)
	rows, err := d.DB.Query(`
		SELECT e.id, e.worker_name, e.entry_type, e.amount, e.description,
		       DATE_FORMAT(e.entry_date, '%Y-%m-%d') AS entry_date, e.created_at,
		       COALESCE(link.kind, '') AS linked_kind
		FROM worker_cash_entries e
		LEFT JOIN bunker_haul_cash_entries link ON link.cash_entry_id = e.id
		WHERE LOWER(e.worker_name) = LOWER(?)
		  AND e.entry_date >= ? AND e.entry_date < ?
		ORDER BY e.entry_date DESC, e.id DESC
	`, workerName, start.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WorkerCashEntry, 0)
	for rows.Next() {
		item, err := scanWorkerCashEntryWithLink(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (d *Database) ListWorkerCashEntriesByDate(workerName, entryDate string) ([]WorkerCashEntry, error) {
	workerName = strings.TrimSpace(workerName)
	rows, err := d.DB.Query(`
		SELECT e.id, e.worker_name, e.entry_type, e.amount, e.description,
		       DATE_FORMAT(e.entry_date, '%Y-%m-%d') AS entry_date, e.created_at,
		       COALESCE(link.kind, '') AS linked_kind
		FROM worker_cash_entries e
		LEFT JOIN bunker_haul_cash_entries link ON link.cash_entry_id = e.id
		WHERE LOWER(e.worker_name) = LOWER(?)
		  AND e.entry_date = ?
		ORDER BY id
	`, workerName, entryDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WorkerCashEntry, 0)
	for rows.Next() {
		item, err := scanWorkerCashEntryWithLink(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (d *Database) CountWorkerCashEntries(workerName string) (int, error) {
	workerName = strings.TrimSpace(workerName)
	var count int
	err := d.DB.QueryRow(`
		SELECT COUNT(*)
		FROM worker_cash_entries
		WHERE LOWER(worker_name) = LOWER(?)
	`, workerName).Scan(&count)
	return count, err
}

func (d *Database) UpdateWorkerCashEntry(
	id int64,
	workerName, entryType string,
	amount float64,
	description, entryDate string,
) (bool, error) {
	tx, err := d.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var entryID int64
	var currentEntryType, currentDescription, currentEntryDate string
	err = tx.QueryRow(`
		SELECT id, entry_type, description, DATE_FORMAT(entry_date, '%Y-%m-%d')
		FROM worker_cash_entries
		WHERE id = ? AND LOWER(worker_name) = LOWER(?)
		FOR UPDATE
	`, id, workerName).Scan(&entryID, &currentEntryType, &currentDescription, &currentEntryDate)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var haulID int64
	var linkedKind string
	err = tx.QueryRow(`
		SELECT haul_id, kind
		FROM bunker_haul_cash_entries
		WHERE cash_entry_id = ?
		FOR UPDATE
	`, id).Scan(&haulID, &linkedKind)
	linked := err == nil
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if linked {
		expectedType := "income"
		if linkedKind == "dubki" {
			expectedType = "expense"
		} else if linkedKind != "cash" {
			return false, fmt.Errorf("unknown linked cash entry kind %q", linkedKind)
		}
		if entryType != expectedType || description != currentDescription || entryDate != currentEntryDate {
			return false, ErrLinkedCashEntrySourceFieldsChange
		}
	}

	if _, err := tx.Exec(`
		UPDATE worker_cash_entries
		SET entry_type = ?, amount = ?, description = ?, entry_date = ?
		WHERE id = ?
	`, entryType, amount, description, entryDate, id); err != nil {
		return false, err
	}
	if linked {
		if _, err := tx.Exec(`
			INSERT INTO bunker_haul_annotations (haul_id, kind, value)
			VALUES (?, ?, ?)
			ON DUPLICATE KEY UPDATE value = ?
		`, haulID, linkedKind, amount, amount); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (d *Database) DeleteWorkerCashEntry(id int64, workerName string) (bool, error) {
	result, err := d.DB.Exec(`
		DELETE FROM worker_cash_entries
		WHERE id = ?
		  AND LOWER(worker_name) = LOWER(?)
	`, id, workerName)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (d *Database) GetWorkerCashBalance(workerName string) (float64, error) {
	workerName = strings.TrimSpace(workerName)
	var balance sql.NullFloat64
	err := d.DB.QueryRow(`
		SELECT COALESCE(SUM(
			CASE entry_type
				WHEN 'income' THEN amount
				ELSE -amount
			END
		), 0)
		FROM worker_cash_entries
		WHERE LOWER(worker_name) = LOWER(?)
	`, workerName).Scan(&balance)
	if err != nil {
		return 0, err
	}
	if !balance.Valid {
		return 0, nil
	}
	return balance.Float64, nil
}

func (d *Database) ListWorkerCashEntriesByIDs(workerName string, entryDate time.Time, ids []int64) ([]WorkerCashEntry, error) {
	if len(ids) == 0 {
		return []WorkerCashEntry{}, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+2)
	args = append(args, strings.TrimSpace(workerName), entryDate.Format("2006-01-02"))
	for _, id := range ids {
		args = append(args, id)
	}

	rows, err := d.DB.Query(fmt.Sprintf(`
		SELECT id, worker_name, entry_type, amount, description,
		       DATE_FORMAT(entry_date, '%%Y-%%m-%%d') AS entry_date, created_at
		FROM worker_cash_entries
		WHERE LOWER(worker_name) = LOWER(?)
		  AND entry_date = ?
		  AND id IN (%s)
		ORDER BY id
	`, placeholders), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]WorkerCashEntry, 0, len(ids))
	for rows.Next() {
		entry, err := scanWorkerCashEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func scanWorkerCashEntry(scanner interface {
	Scan(dest ...any) error
}) (WorkerCashEntry, error) {
	var item WorkerCashEntry
	if err := scanner.Scan(
		&item.ID,
		&item.WorkerName,
		&item.EntryType,
		&item.Amount,
		&item.Description,
		&item.EntryDate,
		&item.CreatedAt,
	); err != nil {
		return WorkerCashEntry{}, err
	}
	return item, nil
}

func scanWorkerCashEntryWithLink(scanner interface {
	Scan(dest ...any) error
}) (WorkerCashEntry, error) {
	var item WorkerCashEntry
	if err := scanner.Scan(
		&item.ID,
		&item.WorkerName,
		&item.EntryType,
		&item.Amount,
		&item.Description,
		&item.EntryDate,
		&item.CreatedAt,
		&item.LinkedKind,
	); err != nil {
		return WorkerCashEntry{}, err
	}
	return item, nil
}

func (d *Database) ListCashWorkerNames() ([]string, error) {
	seen := make(map[string]string)

	addFromQuery := func(query string) error {
		rows, err := d.DB.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; !ok {
				seen[key] = name
			}
		}
		return rows.Err()
	}

	if err := addFromQuery(`
		SELECT DISTINCT worker_name
		FROM worker_cash_entries
		WHERE worker_name IS NOT NULL AND TRIM(worker_name) <> ''
	`); err != nil {
		return nil, err
	}

	for _, query := range []string{
		`SELECT DISTINCT worker_name FROM garage_work_logs WHERE worker_name IS NOT NULL AND TRIM(worker_name) <> ''`,
		`SELECT DISTINCT worker_name FROM worker_days_off WHERE worker_name IS NOT NULL AND TRIM(worker_name) <> ''`,
	} {
		if err := addFromQuery(query); err != nil {
			log.Printf("list cash workers: optional source skipped: %v", err)
		}
	}

	names := make([]string, 0, len(seen))
	for _, name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
