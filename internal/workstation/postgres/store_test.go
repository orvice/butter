package postgres_test

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	ws "go.orx.me/apps/butter/internal/workstation"
	wspostgres "go.orx.me/apps/butter/internal/workstation/postgres"
	"go.orx.me/apps/butter/internal/workstation/repotest"
)

func open(t *testing.T) (*wspostgres.Store, *sql.DB) {
	t.Helper()
	client, db := pgtest.New(t)
	return wspostgres.New(client), db
}

func newRepo(t *testing.T) ws.Repository {
	store, _ := open(t)
	return store
}

func TestContract(t *testing.T) { repotest.Run(t, newRepo) }

func TestReferenceQueries(t *testing.T) { repotest.RunReferenceQueries(t, newRepo(t)) }

// Rows from before the column have no creation time until the next scan.
func TestSortWithoutCreationTimes(t *testing.T) {
	store, db := open(t)
	repotest.RunSorts(t, store)
	if _, err := db.ExecContext(t.Context(), `UPDATE work_station_observations SET created = NULL`); err != nil {
		t.Fatal(err)
	}
	now, err := store.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.Query(t.Context(), "A", ws.Query{Now: now, Sort: ws.SortCreatedDesc})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 23 || items[0].GetSourceUpdatedAt().AsTime().Before(items[22].GetSourceUpdatedAt().AsTime()) {
		t.Fatalf("%d items, not in the order of their updates", len(items))
	}
}

func TestDurableBatchResume(t *testing.T) {
	store, db := open(t)
	repotest.RunBatches(t, store, func(age time.Duration) {
		repotest.MakeDue(t, store, "A")
		if _, err := db.ExecContext(t.Context(), `UPDATE work_station_snapshots SET observed_at = now() - make_interval(secs => $1)`, age.Seconds()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReclamation(t *testing.T) {
	repotest.RunReclamation(t, func(t *testing.T) (ws.Repository, func() int64) {
		store, db := open(t)
		return store, func() (n int64) {
			if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM work_station_observations`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
	})
}

const processSchema = "BUTTER_WS_PROCESS_SCHEMA"

func TestWorkStationProcessHelper(t *testing.T) {
	repotest.ProcessHelper(t, func(t *testing.T) ws.Repository {
		return wspostgres.New(postgres.NewClient(pgtest.OpenSchema(t, os.Getenv(processSchema))))
	})
}

func TestIndependentProcesses(t *testing.T) {
	store, db := open(t)
	var schema string
	if err := db.QueryRowContext(t.Context(), `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	repotest.RunProcesses(t, store, []string{processSchema + "=" + schema}, func(token string, until time.Time) error {
		_, err := db.ExecContext(t.Context(), `UPDATE work_station_scopes SET lease_until = $2, spec = jsonb_set(spec::jsonb, '{lease_until}', to_jsonb($2::timestamptz))::json WHERE claim = $1`, token, until)
		return err
	})
}
