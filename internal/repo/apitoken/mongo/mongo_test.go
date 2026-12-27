package mongo_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/apitoken/mongo"
	"go.orx.me/apps/butter/internal/repo/apitoken/repotest"
)

func TestMongoRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) apitoken.Repository {
		repo := mongo.New(mongotest.New(t))
		return repo
	})
}
