package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// sessionTitleStore adapts a sessionstore.Store to application.SessionTitleStore.
type sessionTitleStore struct{ store sessionstore.Store }

func (s sessionTitleStore) SetSessionTitle(ctx context.Context, appName, userID, sessionID, title string) (*agentsv1.SessionInfo, error) {
	record, err := s.store.SetSessionTitle(ctx, appName, userID, sessionID, title)
	if err != nil {
		return nil, sessionError(err, appName, userID, sessionID)
	}
	return titledSessionInfo(record), nil
}

func (s sessionTitleStore) SetSessionTitleIfEmpty(ctx context.Context, appName, userID, sessionID, title string) (*agentsv1.SessionInfo, bool, error) {
	record, written, err := s.store.SetSessionTitleIfEmpty(ctx, appName, userID, sessionID, title)
	if err != nil {
		return nil, false, sessionError(err, appName, userID, sessionID)
	}
	return titledSessionInfo(record), written, nil
}

// sessionReadStore adapts a sessionstore.Store to application.SessionReadStore.
type sessionReadStore struct{ store sessionstore.Store }

func (s sessionReadStore) MarkRead(ctx context.Context, appName, userID, sessionID string, readAt time.Time) (application.SessionReadResult, error) {
	record, err := s.store.MarkRead(ctx, appName, userID, sessionID, readAt)
	if err != nil {
		return application.SessionReadResult{}, sessionError(err, appName, userID, sessionID)
	}
	result := application.SessionReadResult{
		SessionID:      record.SessionID,
		AppName:        record.AppName,
		UserID:         record.UserID,
		Title:          record.Title,
		LastUpdateTime: record.LastUpdateTime,
		LastReadAt:     readAt,
		WorkspaceID:    record.WorkspaceID,
	}
	if record.LastReadAt != nil {
		result.LastReadAt = *record.LastReadAt
	}
	return result, nil
}

// sessionError turns the store's not-found error into the application's.
func sessionError(err error, appName, userID, sessionID string) error {
	if errors.Is(err, sessionstore.ErrSessionNotFound) {
		return fmt.Errorf("%w: %s/%s/%s", application.ErrSessionNotFound, appName, userID, sessionID)
	}
	return err
}

func titledSessionInfo(r sessionstore.Record) *agentsv1.SessionInfo {
	return &agentsv1.SessionInfo{
		SessionId:      r.SessionID,
		AppName:        r.AppName,
		UserId:         r.UserID,
		Title:          r.Title,
		LastUpdateTime: timestamppb.New(r.LastUpdateTime),
	}
}
