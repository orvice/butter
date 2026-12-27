package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"butterfly.orx.me/core/log"
)

const (
	janitorInterval = time.Minute
	// janitorPassTimeout bounds one pass over every task.
	janitorPassTimeout = 5 * time.Minute
	// deleteBatch keeps each DELETE short, so it holds few row locks.
	deleteBatch = 1000
)

// CleanupTask deletes one kind of expired data and reports how many rows went.
type CleanupTask struct {
	Name string
	Run  func(ctx context.Context, conn *sql.Conn) (int64, error)
}

// DeleteWhere is a CleanupTask that deletes the rows of table matching where,
// in batches. table and where are SQL text and must be constants; values go
// through args as $1, $2 and so on. A row that stops matching while the task
// waits for it is kept.
func DeleteWhere(name, table, where string, args ...any) CleanupTask {
	query := fmt.Sprintf(
		`DELETE FROM %[1]s WHERE ctid = ANY(ARRAY(SELECT ctid FROM %[1]s WHERE %[2]s LIMIT %[3]d FOR UPDATE SKIP LOCKED))`,
		table, where, deleteBatch)
	return CleanupTask{Name: name, Run: func(ctx context.Context, conn *sql.Conn) (int64, error) {
		var total int64
		for {
			res, err := conn.ExecContext(ctx, query, args...)
			if err != nil {
				return total, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return total, err
			}
			total += n
			if n < deleteBatch {
				return total, nil
			}
		}
	}}
}

// Janitor stands in for MongoDB's TTL indexes. It only frees space: rows stay
// readable until a pass deletes them, so reads must filter expired rows out.
type Janitor struct {
	db    *sql.DB
	tasks []CleanupTask
}

func NewJanitor(db *sql.DB, tasks ...CleanupTask) *Janitor {
	return &Janitor{db: db, tasks: tasks}
}

// Start runs a pass every minute until ctx ends.
func (j *Janitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(janitorInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if _, err := j.RunOnce(ctx); err != nil && ctx.Err() == nil {
				log.FromContext(ctx).Warn("postgres janitor pass failed; expired rows stay until a later pass", "err", err)
			}
		}
	}()
}

// RunOnce makes one pass, unless another Pod is making one: ran is then false.
// A failing task does not keep the others from running.
func (j *Janitor) RunOnce(ctx context.Context) (ran bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, janitorPassTimeout)
	defer cancel()

	// An advisory lock belongs to a session, so the whole pass stays on one
	// connection.
	conn, err := j.db.Conn(ctx)
	if err != nil {
		return false, fmt.Errorf("janitor connection: %w", err)
	}
	defer conn.Close()

	const key = `hashtextextended('butter:janitor:' || current_schema(), 0)`
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(`+key+`)`).Scan(&ran); err != nil {
		return false, fmt.Errorf("janitor lock: %w", err)
	}
	if !ran {
		return false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, unlockErr := conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock(`+key+`)`); unlockErr != nil {
			// Drop the connection instead of pooling it with the lock held.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()

	var errs []error
	for _, task := range j.tasks {
		n, err := task.Run(ctx, conn)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", task.Name, err))
			continue
		}
		if n > 0 {
			log.FromContext(ctx).Info("postgres janitor deleted expired rows", "task", task.Name, "rows", n)
		}
	}
	return true, errors.Join(errs...)
}
