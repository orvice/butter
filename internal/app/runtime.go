package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"butterfly.orx.me/core/log"
	"butterfly.orx.me/core/store/s3"
	"github.com/achetronic/adk-utils-go/plugin/langfuse"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/adk/v2/artifact"
	adkrunner "google.golang.org/adk/v2/runner"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	"go.orx.me/apps/butter/internal/runtime/tracing"
	"go.orx.me/apps/butter/pkg/adkutils"
)

// connectMongo returns the configured MongoDB database. The driver connects in
// the background, so only a mistake in the URI fails here. The URI holds
// credentials and is never logged.
func connectMongo(ctx context.Context, cfg *config.AppConfig) (*mongo.Database, error) {
	logger := log.FromContext(ctx)

	mongoURI := cfg.MongoURI
	if mongoURI == "" {
		mongoURI = "mongodb://localhost:27017"
	}
	dbName := cfg.MongoDB
	if dbName == "" {
		dbName = "butter"
	}

	opts := options.Client().ApplyURI(mongoURI)
	mongoClient, err := mongo.Connect(opts)
	if err != nil {
		err = mongoURIError(err)
		logger.Error("failed to connect to mongodb", "err", err)
		return nil, err
	}
	logger.Info("connecting to mongodb", "hosts", opts.Hosts, "database", dbName)

	return mongoClient.Database(dbName), nil
}

// mongoURIError reports what the driver found wrong with the URI, up to where
// it quotes the URI: with an "@" missing, it takes the password for a port.
func mongoURIError(err error) error {
	reason, _, quotes := strings.Cut(err.Error(), `"`)
	if quotes {
		reason += "… (the rest is left out, it can hold the password)"
	}
	return fmt.Errorf("mongo_uri: %s", reason)
}

// connectRedis establishes a connection to Redis.
func connectRedis(ctx context.Context, cfg *config.AppConfig) *redis.Client {
	logger := log.FromContext(ctx)

	redisAddr := cfg.RedisAddr
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	logger.Info("connecting to redis", "addr", redisAddr)

	rdb := redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: cfg.RedisPassword,
	})

	if err := rdb.Ping(ctx).Err(); err != nil {
		logger.Warn("redis ping failed, auth sessions and agent selection may fail", "err", err)
	} else {
		logger.Info("redis connected")
	}

	return rdb
}

// registeredS3 resolves a store key against the butterfly `store.s3`
// registry. ok is false when the key is empty or no client is registered
// under it — callers then apply their own fallback.
func registeredS3(storeKey string) (client *awss3.Client, bucket string, ok bool) {
	if storeKey == "" {
		return nil, "", false
	}
	client = s3.GetClient(storeKey)
	bucket = s3.GetBucket(storeKey)
	if client == nil || bucket == "" {
		return nil, "", false
	}
	return client, bucket, true
}

// setupArtifactService builds the ADK artifact.Service from cfg.Artifact.
// Returns nil when the bucket is not configured or the referenced S3 client
// is not registered — ADK then runs without artifact persistence.
func setupArtifactService(ctx context.Context, cfg *config.AppConfig) artifact.Service {
	logger := log.FromContext(ctx)
	if !cfg.Artifact.Enabled() {
		logger.Info("artifact service disabled (artifact.s3_bucket not set)")
		return nil
	}
	client, bucket, ok := registeredS3(cfg.Artifact.S3Bucket)
	if !ok {
		logger.Warn("artifact service disabled: s3 client not registered",
			"store_key", cfg.Artifact.S3Bucket,
		)
		return nil
	}
	var opts []adkutils.Option
	if cfg.Artifact.KeyPrefix != "" {
		opts = append(opts, adkutils.WithKeyPrefix(cfg.Artifact.KeyPrefix))
	}
	logger.Info("artifact service enabled",
		"store_key", cfg.Artifact.S3Bucket,
		"bucket", bucket,
		"key_prefix", cfg.Artifact.KeyPrefix,
	)
	return adkutils.NewS3ArtifactService(bucket, client, opts...)
}

func setupAgentFileContentStore(ctx context.Context, cfg *config.AppConfig) agentfile.ContentStore {
	logger := log.FromContext(ctx)
	if cfg.AgentFiles.S3Bucket == "" {
		logger.Info("agent files content store using memory (agent_files.s3_bucket not set)")
		return agentfile.NewMemoryContentStore()
	}
	client, bucket, ok := registeredS3(cfg.AgentFiles.S3Bucket)
	if !ok {
		logger.Warn("agent files content store falling back to memory: s3 client not registered",
			"store_key", cfg.AgentFiles.S3Bucket,
		)
		return agentfile.NewMemoryContentStore()
	}
	logger.Info("agent files content store enabled",
		"store_key", cfg.AgentFiles.S3Bucket,
		"bucket", bucket,
		"key_prefix", cfg.AgentFiles.KeyPrefix,
	)
	return agentfile.NewS3ContentStore(bucket, client, cfg.AgentFiles.KeyPrefix)
}

// requiredBucket opens the bucket that setting names. The PostgreSQL backend
// has no fallback for content it does not keep: it would be gone after a
// restart, and what refers to it would not.
func requiredBucket(setting, key, what string) (objectstore.S3Client, string, error) {
	if key == "" {
		return nil, "", fmt.Errorf("storage backend \"postgres\" needs %s, for %s", setting, what)
	}
	client, bucket, ok := registeredS3(key)
	if !ok {
		return nil, "", fmt.Errorf("%s: no S3 client is configured under store.s3.%s", setting, key)
	}
	return client, bucket, nil
}

func setupSessionObjects(cfg *config.AppConfig) (objectstore.Store, error) {
	client, bucket, err := requiredBucket("sessions.s3_bucket", cfg.Sessions.S3Bucket, "the images in conversations")
	if err != nil {
		return nil, err
	}
	return objectstore.NewS3(client, bucket, cfg.Sessions.KeyPrefix), nil
}

// checkPostgresBuckets reports every bucket the PostgreSQL backend lacks.
func checkPostgresBuckets(cfg *config.AppConfig) error {
	_, sessions := setupSessionObjects(cfg)
	_, _, skills := requiredBucket("skills.s3_bucket", cfg.Skills.S3Bucket, "the files of skills")
	_, _, files := requiredBucket("agent_files.s3_bucket", cfg.AgentFiles.S3Bucket, "the text of agent files")
	return errors.Join(sessions, skills, files)
}

// setupSkillContentStore builds the skill.ContentStore from cfg.Skills.
// Falls back to the in-memory store (with a warning) when no bucket is
// configured or the referenced S3 client is not registered, so local
// development needs zero infrastructure (issue #153).
func setupSkillContentStore(ctx context.Context, cfg *config.AppConfig) skillrepo.ContentStore {
	logger := log.FromContext(ctx)
	if cfg.Skills.S3Bucket == "" {
		logger.Warn("skills content store using memory (skills.s3_bucket not set); skill bodies will not survive restarts")
		return skillrepo.NewMemoryContentStore()
	}
	client, bucket, ok := registeredS3(cfg.Skills.S3Bucket)
	if !ok {
		logger.Warn("skills content store falling back to memory: s3 client not registered",
			"store_key", cfg.Skills.S3Bucket,
		)
		return skillrepo.NewMemoryContentStore()
	}
	logger.Info("skills content store enabled",
		"store_key", cfg.Skills.S3Bucket,
		"bucket", bucket,
		"key_prefix", cfg.Skills.KeyPrefix,
	)
	return skillrepo.NewS3ContentStore(bucket, client, cfg.Skills.KeyPrefix)
}

// setupLangfuse initializes the Langfuse plugin if configured.
func setupLangfuse(ctx context.Context, cfg *config.AppConfig) (adkrunner.PluginConfig, error) {
	logger := log.FromContext(ctx)

	var pluginConfig adkrunner.PluginConfig
	if cfg.Langfuse.IsEnabled() {
		logger.Info("setting up langfuse plugin")
		// One trace per invocation, named after its ID: the inverse of what
		// SessionEvent.trace_url addresses, and what keeps a workflow resumed in a
		// later request in the trace its pause started. See internal/runtime/tracing.
		cfg.Langfuse.TracerProviderOptions = append(cfg.Langfuse.TracerProviderOptions,
			sdktrace.WithIDGenerator(tracing.NewIDGenerator()),
		)
		pc, shutdown, err := langfuse.Setup(&cfg.Langfuse)
		if err != nil {
			logger.Error("failed to setup langfuse", "err", err)
			return pluginConfig, err
		}
		pluginConfig = pc
		go func() {
			<-ctx.Done()
			_ = shutdown(context.Background())
		}()
		logger.Info("langfuse plugin enabled")
	}
	return pluginConfig, nil
}
