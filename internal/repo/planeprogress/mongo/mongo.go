package planprogressmongo

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"go.orx.me/apps/butter/internal/repo/planeprogress"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

type doc struct {
	Key            string    `bson:"key"`
	WorkspaceID    string    `bson:"workspace_id"`
	AppID          string    `bson:"app_id"`
	InstallationID string    `bson:"installation_id"`
	RunID          string    `bson:"run_id"`
	ActivityID     string    `bson:"activity_id"`
	WorkflowID     string    `bson:"workflow_id"`
	DeliveryID     string    `bson:"delivery_id"`
	Sequence       int64     `bson:"sequence"`
	State          string    `bson:"state"`
	Error          string    `bson:"error"`
	UpdatedAt      time.Time `bson:"updated_at"`
}

type Store struct{ c *mongo.Collection }

var _ planeprogress.Repository = (*Store)(nil)

func New(db *mongo.Database) *Store { return &Store{c: db.Collection("plane_progress")} }
func (s *Store) EnsureIndexes(ctx context.Context) error {
	if _, err := s.c.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "workspace_id", Value: 1}, {Key: "app_id", Value: 1}, {Key: "updated_at", Value: -1}}}); err != nil {
		return err
	}
	unique := mongo.IndexModel{Keys: bson.D{{Key: "workspace_id", Value: 1}, {Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)}
	_, err := s.c.Indexes().CreateOne(ctx, unique)
	if mongo.IsDuplicateKeyError(err) {
		// Before there was a unique index, late events added rows.
		if err := s.deleteDuplicates(ctx); err != nil {
			return fmt.Errorf("delete duplicate plane progress: %w", err)
		}
		_, err = s.c.Indexes().CreateOne(ctx, unique)
	}
	return err
}

// deleteDuplicates keeps the row with the highest sequence of every key.
func (s *Store) deleteDuplicates(ctx context.Context) error {
	cur, err := s.c.Aggregate(ctx, bson.A{
		bson.M{"$sort": bson.D{{Key: "sequence", Value: -1}, {Key: "updated_at", Value: -1}}},
		bson.M{"$group": bson.M{"_id": bson.M{"workspace_id": "$workspace_id", "key": "$key"}, "ids": bson.M{"$push": "$_id"}}},
		bson.M{"$match": bson.M{"ids.1": bson.M{"$exists": true}}},
	}, options.Aggregate().SetAllowDiskUse(true))
	if err != nil {
		return err
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var group struct {
			IDs []any `bson:"ids"`
		}
		if err := cur.Decode(&group); err != nil {
			return err
		}
		if _, err := s.c.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": group.IDs[1:]}}); err != nil {
			return err
		}
	}
	return cur.Err()
}

func (s *Store) EmitProgress(ctx context.Context, e *plane.Event, p plane.ProgressEvent) error {
	if e == nil {
		return planeprogress.ErrNoEvent
	}
	d := doc{Key: p.Key, WorkspaceID: e.WorkspaceID, AppID: e.AppID, InstallationID: e.InstallationID, RunID: e.AgentRunID, ActivityID: e.ActivityID, WorkflowID: p.WorkflowID, DeliveryID: p.DeliveryID, Sequence: p.Sequence, State: string(p.State), Error: p.Error, UpdatedAt: time.Now().UTC()}
	_, err := s.c.ReplaceOne(ctx, bson.M{"key": p.Key, "workspace_id": e.WorkspaceID, "sequence": bson.M{"$lt": p.Sequence}}, d, options.Replace().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		return nil // the stored event is as late or later
	}
	return err
}

func (s *Store) List(ctx context.Context, q planeprogress.Query) ([]planeprogress.Record, error) {
	filter := bson.M{"workspace_id": q.WorkspaceID}
	if q.AppID != "" {
		filter["app_id"] = q.AppID
	}
	if q.InstallationID != "" {
		filter["installation_id"] = q.InstallationID
	}
	if q.RunID != "" {
		filter["run_id"] = q.RunID
	}
	if q.ActivityID != "" {
		filter["activity_id"] = q.ActivityID
	}
	find := options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "sequence", Value: -1}})
	if q.Limit > 0 {
		find.SetLimit(int64(q.Limit))
	}
	cur, err := s.c.Find(ctx, filter, find)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var ds []doc
	if err = cur.All(ctx, &ds); err != nil {
		return nil, err
	}
	out := make([]planeprogress.Record, 0, len(ds))
	for _, d := range ds {
		out = append(out, planeprogress.Record{Key: d.Key, WorkspaceID: d.WorkspaceID, AppID: d.AppID, InstallationID: d.InstallationID, RunID: d.RunID, ActivityID: d.ActivityID, WorkflowID: d.WorkflowID, DeliveryID: d.DeliveryID, Sequence: d.Sequence, State: d.State, Error: d.Error, UpdatedAt: d.UpdatedAt})
	}
	return out, nil
}
