package application

import (
	"context"
	"errors"
	"log/slog"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/transport/connectx"
)

// logFailure logs an error, unless a limit refused the request. That is no fault, and
// a script can cause any number.
func logFailure(ctx context.Context, msg string, err error, args ...any) {
	level := slog.LevelError
	if quotaExceeded(err) != nil {
		level = slog.LevelInfo
	}
	log.FromContext(ctx).Log(ctx, level, msg, append(args, "err", err)...)
}

func toConnectError(err error) *connect.Error {
	var cerr *connect.Error
	if errors.As(err, &cerr) {
		return cerr
	}
	if exceeded := quotaExceeded(err); exceeded != nil {
		return exceeded
	}
	if errors.Is(err, configrepo.ErrNotFound) {
		return connectx.NotFound(err.Error())
	}
	if errors.Is(err, configrepo.ErrAlreadyExists) {
		return connect.NewError(connect.CodeAlreadyExists, errors.New(err.Error()))
	}
	return connectx.InternalWith(err)
}
