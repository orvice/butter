package mongostore_test

import (
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"go.orx.me/apps/butter/internal/mongotest"
	ws "go.orx.me/apps/butter/internal/workstation"
	"go.orx.me/apps/butter/internal/workstation/mongostore"
	"go.orx.me/apps/butter/internal/workstation/repotest"
)

func open(t *testing.T) (*mongostore.Store, *mongo.Database) {
	t.Helper()
	db := mongotest.New(t)
	store := mongostore.New(db)
	if err := store.EnsureIndexes(t.Context()); err != nil {
		t.Fatal(err)
	}
	return store, db
}

func newRepo(t *testing.T) ws.Repository {
	store, _ := open(t)
	return store
}

func TestContract(t *testing.T) { repotest.Run(t, newRepo) }

func TestReferenceQueries(t *testing.T) { repotest.RunReferenceQueries(t, newRepo(t)) }

func TestMongoDurableBatchResume(t *testing.T) {
	store, db := open(t)
	repotest.RunBatches(t, store, func(age time.Duration) {
		// Move due times and orphan ages, without substituting a fake clock for
		// Mongo's actual $$NOW publication fence or sleeping several minutes.
		repotest.MakeDue(t, store, "A")
		if _, err := db.Collection("work_station_observations").UpdateMany(t.Context(), bson.M{}, bson.M{"$set": bson.M{"observed": time.Now().Add(-age)}}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReclamation(t *testing.T) {
	repotest.RunReclamation(t, func(t *testing.T) (ws.Repository, func() int64) {
		store, db := open(t)
		return store, func() int64 {
			n, err := db.Collection("work_station_observations").CountDocuments(t.Context(), bson.M{})
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
	})
}

const processDB = "BUTTER_WS_PROCESS_DB"

func TestWorkStationProcessHelper(t *testing.T) {
	repotest.ProcessHelper(t, func(t *testing.T) ws.Repository {
		client, err := mongo.Connect(options.Client().ApplyURI(os.Getenv(mongotest.EnvURI)).SetTimeout(10 * time.Second))
		if err != nil {
			t.Fatal("subprocess Mongo connection failed")
		}
		return mongostore.New(client.Database(os.Getenv(processDB)))
	})
}

func TestIndependentProcesses(t *testing.T) {
	store, db := open(t)
	repotest.RunProcesses(t, store, []string{processDB + "=" + db.Name()}, func(token string, until time.Time) error {
		_, err := db.Collection("work_station_connections").UpdateOne(t.Context(), bson.M{"scopes.claim": token}, bson.M{"$set": bson.M{"scopes.$.lease_until": until}})
		return err
	})
}
