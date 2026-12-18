// Package mongo implements bark.Repository backed by MongoDB.
package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const barkDestinationsCollection = "bark_destinations"

// destDoc keeps the credential in dedicated columns, never inside the
// protojson spec, so the secret cannot leak through a decoded public model
// and the derived credential fields cannot contradict storage.
type destDoc struct {
	ID                string    `bson:"_id"`
	WorkspaceID       string    `bson:"workspace_id"`
	Key               string    `bson:"key"`
	Spec              string    `bson:"spec"`
	Credential        string    `bson:"credential,omitempty"`
	CredentialKeyID   string    `bson:"credential_key_id,omitempty"`
	CredentialUpdated time.Time `bson:"credential_updated_at,omitempty"`
}

// Store implements bark.Repository backed by MongoDB.
type Store struct {
	dests *mongo.Collection
}

var _ barkrepo.Repository = (*Store)(nil)

func New(db *mongo.Database) *Store {
	return &Store{dests: db.Collection(barkDestinationsCollection)}
}

func (s *Store) EnsureIndexes(ctx context.Context) error {
	_, err := s.dests.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys:    bson.D{{Key: "workspace_id", Value: 1}, {Key: "key", Value: 1}},
			Options: options.Index().SetUnique(true).SetName("uniq_workspace_key"),
		},
	})
	if err != nil {
		return fmt.Errorf("bark destination indexes: %w", err)
	}
	return nil
}

func mapError(id string, err error) error {
	if err == nil {
		return nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrKeyExists)
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	return fmt.Errorf("bark destination %q: %w", id, err)
}

func decode(doc destDoc) (*agentsv1.BarkDestination, error) {
	dest := &agentsv1.BarkDestination{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(doc.Spec), dest); err != nil {
		return nil, fmt.Errorf("unmarshal bark destination %q: %w", doc.ID, err)
	}
	dest.WorkspaceId = doc.WorkspaceID
	dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_MISSING
	dest.CredentialUpdatedAt = nil
	if doc.Credential != "" {
		dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET
		if !doc.CredentialUpdated.IsZero() {
			dest.CredentialUpdatedAt = timestamppb.New(doc.CredentialUpdated)
		}
	}
	return dest, nil
}

// encodeSpec strips the derived fields before marshalling so the spec can never
// contradict the credential columns.
func encodeSpec(dest *agentsv1.BarkDestination) (string, error) {
	stored := proto.Clone(dest).(*agentsv1.BarkDestination)
	stored.WorkspaceId = ""
	stored.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_UNSPECIFIED
	stored.CredentialUpdatedAt = nil
	spec, err := protojson.Marshal(stored)
	if err != nil {
		return "", fmt.Errorf("marshal bark destination %q: %w", dest.GetId(), err)
	}
	return string(spec), nil
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]*agentsv1.BarkDestination, error) {
	cursor, err := s.dests.Find(ctx, bson.M{"workspace_id": workspaceID},
		options.Find().SetSort(bson.D{{Key: "key", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list bark destinations: %w", err)
	}
	defer cursor.Close(ctx)
	var docs []destDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode bark destinations: %w", err)
	}
	out := make([]*agentsv1.BarkDestination, 0, len(docs))
	for _, doc := range docs {
		dest, err := decode(doc)
		if err != nil {
			return nil, err
		}
		out = append(out, dest)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.BarkDestination, error) {
	var doc destDoc
	if err := s.dests.FindOne(ctx, bson.M{"_id": id, "workspace_id": workspaceID}).Decode(&doc); err != nil {
		return nil, mapError(id, err)
	}
	return decode(doc)
}

func (s *Store) Create(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	clone := proto.Clone(dest).(*agentsv1.BarkDestination)
	now := timestamppb.New(time.Now().UTC())
	clone.CreatedAt = now
	clone.UpdatedAt = now
	spec, err := encodeSpec(clone)
	if err != nil {
		return nil, err
	}
	doc := destDoc{
		ID:          clone.GetId(),
		WorkspaceID: workspaceID,
		Key:         clone.GetKey(),
		Spec:        spec,
	}
	if cred.Set() {
		doc.Credential = cred.Ciphertext
		doc.CredentialKeyID = cred.KeyID
		doc.CredentialUpdated = time.Now().UTC()
	}
	if _, err := s.dests.InsertOne(ctx, doc); err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	return decode(doc)
}

func (s *Store) Update(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination) (*agentsv1.BarkDestination, error) {
	prev, err := s.Get(ctx, workspaceID, dest.GetId())
	if err != nil {
		return nil, err
	}
	clone := proto.Clone(dest).(*agentsv1.BarkDestination)
	clone.Key = prev.GetKey()
	clone.CreatedAt = prev.GetCreatedAt()
	clone.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := encodeSpec(clone)
	if err != nil {
		return nil, err
	}
	res, err := s.dests.UpdateOne(ctx,
		bson.M{"_id": clone.GetId(), "workspace_id": workspaceID},
		bson.M{"$set": bson.M{"spec": spec}})
	if err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, fmt.Errorf("bark destination %q: %w", clone.GetId(), barkrepo.ErrNotFound)
	}
	return s.Get(ctx, workspaceID, clone.GetId())
}

func (s *Store) Delete(ctx context.Context, workspaceID, id string) error {
	res, err := s.dests.DeleteOne(ctx, bson.M{"_id": id, "workspace_id": workspaceID})
	if err != nil {
		return mapError(id, err)
	}
	if res.DeletedCount == 0 {
		return fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	return nil
}

func (s *Store) SetCredential(ctx context.Context, workspaceID, id string, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	var update bson.M
	if cred.Set() {
		update = bson.M{"$set": bson.M{
			"credential":            cred.Ciphertext,
			"credential_key_id":     cred.KeyID,
			"credential_updated_at": time.Now().UTC(),
		}}
	} else {
		update = bson.M{"$unset": bson.M{
			"credential":            "",
			"credential_key_id":     "",
			"credential_updated_at": "",
		}}
	}
	res, err := s.dests.UpdateOne(ctx, bson.M{"_id": id, "workspace_id": workspaceID}, update)
	if err != nil {
		return nil, mapError(id, err)
	}
	if res.MatchedCount == 0 {
		return nil, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNotFound)
	}
	return s.Get(ctx, workspaceID, id)
}

func (s *Store) GetCredential(ctx context.Context, workspaceID, id string) (barkrepo.Credential, error) {
	var doc destDoc
	if err := s.dests.FindOne(ctx, bson.M{"_id": id, "workspace_id": workspaceID}).Decode(&doc); err != nil {
		return barkrepo.Credential{}, mapError(id, err)
	}
	if doc.Credential == "" {
		return barkrepo.Credential{}, fmt.Errorf("bark destination %q: %w", id, barkrepo.ErrNoCredential)
	}
	return barkrepo.Credential{Ciphertext: doc.Credential, KeyID: doc.CredentialKeyID}, nil
}
