package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/auth"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const usersCollection = "users"

type userDoc struct {
	ID           string    `bson:"_id"`
	Username     string    `bson:"username"`
	DisplayName  string    `bson:"display_name,omitempty"`
	AvatarURL    string    `bson:"avatar_url,omitempty"`
	Email        string    `bson:"email,omitempty"`
	Provider     string    `bson:"provider,omitempty"`
	ExternalID   string    `bson:"external_id,omitempty"`
	PasswordHash string    `bson:"password_hash,omitempty"`
	Role         string    `bson:"role,omitempty"`
	Disabled     bool      `bson:"disabled,omitempty"`
	CreatedAt    time.Time `bson:"created_at"`
	UpdatedAt    time.Time `bson:"updated_at"`
}

// Store implements auth.UserRepository backed by MongoDB.
type Store struct {
	users *mongo.Collection
}

var _ auth.UserRepository = (*Store)(nil)

func New(db *mongo.Database) *Store {
	return &Store{users: db.Collection(usersCollection)}
}

func (s *Store) EnsureIndexes(ctx context.Context) error {
	_, err := s.users.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "username", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return fmt.Errorf("create users username index: %w", err)
	}

	_, err = s.users.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "provider", Value: 1}, {Key: "external_id", Value: 1}},
		Options: options.Index().SetUnique(true).SetSparse(true),
	})
	if err != nil {
		return fmt.Errorf("create users provider+external_id index: %w", err)
	}

	return nil
}

func (s *Store) CountUsers(ctx context.Context) (int64, error) {
	count, err := s.users.CountDocuments(ctx, bson.M{})
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return count, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]*agentsv1.User, error) {
	return s.list(ctx, bson.M{})
}

func (s *Store) GetUsers(ctx context.Context, ids []string) ([]*agentsv1.User, error) {
	if len(ids) == 0 {
		return nil, nil // $in refuses null
	}
	return s.list(ctx, bson.M{"_id": bson.M{"$in": ids}})
}

func (s *Store) list(ctx context.Context, filter bson.M) ([]*agentsv1.User, error) {
	cursor, err := s.users.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer cursor.Close(ctx)

	var users []*agentsv1.User
	for cursor.Next(ctx) {
		var doc userDoc
		if err := cursor.Decode(&doc); err != nil {
			return nil, fmt.Errorf("decode user: %w", err)
		}
		users = append(users, userToProto(&doc))
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return users, nil
}

func (s *Store) CreateUser(ctx context.Context, user *agentsv1.User, passwordHash string) error {
	doc := userDoc{
		ID:           user.GetId(),
		Username:     user.GetUsername(),
		DisplayName:  user.GetDisplayName(),
		AvatarURL:    user.GetAvatarUrl(),
		Email:        user.GetEmail(),
		Provider:     user.GetProvider(),
		ExternalID:   user.GetExternalId(),
		PasswordHash: passwordHash,
		Role:         user.GetRole(),
		Disabled:     user.GetDisabled(),
		CreatedAt:    user.GetCreatedAt().AsTime(),
		UpdatedAt:    user.GetUpdatedAt().AsTime(),
	}
	if _, err := s.users.InsertOne(ctx, doc); err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return auth.ErrUserAlreadyExists
		}
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

func (s *Store) FindUserByExternalID(ctx context.Context, provider, externalID string) (*agentsv1.User, error) {
	if provider == "" || externalID == "" {
		return nil, auth.ErrUserNotFound
	}
	var doc userDoc
	err := s.users.FindOne(ctx, bson.M{
		"provider":    provider,
		"external_id": externalID,
	}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, auth.ErrUserNotFound
		}
		return nil, fmt.Errorf("find user by external id: %w", err)
	}
	return userToProto(&doc), nil
}

func (s *Store) UpdateUserProfile(ctx context.Context, id string, displayName string, avatarURL *string, updatedAt time.Time) (*agentsv1.User, error) {
	set := bson.M{
		"display_name": displayName,
		"updated_at":   updatedAt,
	}
	if avatarURL != nil {
		set["avatar_url"] = *avatarURL
	}
	res := s.users.FindOneAndUpdate(
		ctx,
		bson.M{"_id": id},
		bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	)
	var doc userDoc
	if err := res.Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, auth.ErrUserNotFound
		}
		return nil, fmt.Errorf("update user profile: %w", err)
	}
	return userToProto(&doc), nil
}

func (s *Store) UpdateUserPassword(ctx context.Context, id string, passwordHash string, updatedAt time.Time) (*agentsv1.User, error) {
	res := s.users.FindOneAndUpdate(
		ctx,
		bson.M{"_id": id},
		bson.M{"$set": bson.M{"password_hash": passwordHash, "updated_at": updatedAt}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	)
	var doc userDoc
	if err := res.Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, auth.ErrUserNotFound
		}
		return nil, fmt.Errorf("update user password: %w", err)
	}
	return userToProto(&doc), nil
}

func (s *Store) SetUserDisabled(ctx context.Context, id string, disabled bool, updatedAt time.Time) (*agentsv1.User, error) {
	res := s.users.FindOneAndUpdate(
		ctx,
		bson.M{"_id": id},
		bson.M{"$set": bson.M{"disabled": disabled, "updated_at": updatedAt}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	)
	var doc userDoc
	if err := res.Decode(&doc); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, auth.ErrUserNotFound
		}
		return nil, fmt.Errorf("set user disabled: %w", err)
	}
	return userToProto(&doc), nil
}

func (s *Store) FindUserByUsername(ctx context.Context, username string) (*agentsv1.User, string, error) {
	var doc userDoc
	err := s.users.FindOne(ctx, bson.M{"username": username}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, "", auth.ErrUserNotFound
		}
		return nil, "", fmt.Errorf("find user by username: %w", err)
	}
	return userToProto(&doc), doc.PasswordHash, nil
}

func (s *Store) GetUser(ctx context.Context, id string) (*agentsv1.User, error) {
	user, _, err := s.FindUserByID(ctx, id)
	return user, err
}

func (s *Store) FindUserByID(ctx context.Context, id string) (*agentsv1.User, string, error) {
	var doc userDoc
	err := s.users.FindOne(ctx, bson.M{"_id": id}).Decode(&doc)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, "", auth.ErrUserNotFound
		}
		return nil, "", fmt.Errorf("find user by id: %w", err)
	}
	return userToProto(&doc), doc.PasswordHash, nil
}

func userToProto(doc *userDoc) *agentsv1.User {
	user := &agentsv1.User{
		Id:          doc.ID,
		Username:    doc.Username,
		DisplayName: doc.DisplayName,
		AvatarUrl:   doc.AvatarURL,
		Email:       doc.Email,
		Provider:    doc.Provider,
		ExternalId:  doc.ExternalID,
		Role:        doc.Role,
		Disabled:    doc.Disabled,
		CreatedAt:   timestamppb.New(doc.CreatedAt),
		UpdatedAt:   timestamppb.New(doc.UpdatedAt),
	}
	return user
}
