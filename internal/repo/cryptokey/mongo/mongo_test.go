package mongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/cryptokey"
	"go.orx.me/apps/butter/internal/repo/cryptokey/mongo"
	"go.orx.me/apps/butter/internal/repo/cryptokey/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) cryptokey.Repository { return mongo.New(mongotest.New(t)) })
}
