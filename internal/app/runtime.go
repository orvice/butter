package app

import (
	"context"
	"errors"
	"fmt"

	"butterfly.orx.me/core/log"
	"butterfly.orx.me/core/store/s3"
	"github.com/achetronic/adk-utils-go/plugin/langfuse"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/redis/go-redis/v9"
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

// openPostgresContent opens the buckets that hold what the PostgreSQL backend does
// not. The error names every one that is missing.
func openPostgresContent(cfg *config.AppConfig) (postgresContent, error) {
	sessions, sessionsBucket, sessionsErr := requiredBucket("sessions.s3_bucket", cfg.Sessions.S3Bucket, "the images in conversations")
	skills, skillsBucket, skillsErr := requiredBucket("skills.s3_bucket", cfg.Skills.S3Bucket, "the files of skills")
	files, filesBucket, filesErr := requiredBucket("agent_files.s3_bucket", cfg.AgentFiles.S3Bucket, "the text of agent files")
	if err := errors.Join(sessionsErr, skillsErr, filesErr); err != nil {
		return postgresContent{}, err
	}
	return postgresContent{
		sessions:   objectstore.NewS3(sessions, sessionsBucket, cfg.Sessions.KeyPrefix),
		skills:     skillrepo.NewS3ContentStore(skillsBucket, skills, cfg.Skills.KeyPrefix),
		agentFiles: agentfile.NewS3ContentStore(filesBucket, files, cfg.AgentFiles.KeyPrefix),
		avatars:    avatarObjects(cfg),
	}, nil
}

// avatarObjects returns the bucket for static files, or nil if there is none. The keys
// of avatars include static.key_prefix, so those stored earlier are still found after
// it changes.
func avatarObjects(cfg *config.AppConfig) objectstore.Store {
	client, bucket, ok := registeredS3(cfg.Static.S3Bucket)
	if !ok {
		return nil
	}
	return objectstore.NewS3(client, bucket, "")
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
