package buylist

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrNotFound: there is no list with that id.
var ErrNotFound = errors.New("no such list")

// All returns every list, oldest first.
func All(ctx context.Context, db *sql.DB) ([]List, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, data FROM buy_list ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []List
	for rows.Next() {
		var id int64
		var data string
		if err := rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		var l List
		if err := json.Unmarshal([]byte(data), &l); err != nil {
			return nil, fmt.Errorf("list %d: %w", id, err)
		}
		l.ID = id
		out = append(out, l)
	}
	return out, rows.Err()
}

// Create stores a new list and returns its id.
func Create(ctx context.Context, db *sql.DB, l List) (int64, error) {
	if err := l.check(); err != nil {
		return 0, err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return 0, err
	}
	r, err := db.ExecContext(ctx, `INSERT INTO buy_list (data) VALUES (?)`, string(b))
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// Update applies one change to a list as it is now, so ticking a card on the phone doesn't undo
// what was ticked on the PC.
func Update(ctx context.Context, db *sql.DB, id int64, change func(*List) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var data string
	err = tx.QueryRowContext(ctx, `SELECT data FROM buy_list WHERE id=?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	var l List
	if err := json.Unmarshal([]byte(data), &l); err != nil {
		return err
	}
	if err := change(&l); err != nil {
		return err
	}
	if err := l.check(); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE buy_list SET data=? WHERE id=?`, string(b), id); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes a list.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	r, err := db.ExecContext(ctx, `DELETE FROM buy_list WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}
