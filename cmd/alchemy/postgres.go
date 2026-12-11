package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/liliang-cn/alchemy/pkg/budget"
	"github.com/liliang-cn/alchemy/pkg/cache"
	"github.com/liliang-cn/alchemy/pkg/job"
)

// storeInitTimeout bounds how long startup waits for Postgres to answer and
// migrate its tables before refusing to start.
const storeInitTimeout = 30 * time.Second

// storeBundle is the job store, concurrency budget and extraction cache wired
// for one deployment mode, plus the cleanup that releases shared connections on
// shutdown.
type storeBundle struct {
	jobs   job.Store
	budget budget.Budget
	cache  cache.Cache
	close  func()
}

// openStore builds either the in-memory single-node bundle or the Postgres
// clustered bundle (§8.3). One shared pgxpool serves the job store, the cluster
// model budget and the content-addressed extraction cache so a node opens one
// pool per process rather than three.
func openStore(ctx context.Context, s settings) (storeBundle, error) {
	switch s.store {
	case "", storeMemory:
		b, err := modelBudget(s)
		if err != nil {
			return storeBundle{}, err
		}
		return storeBundle{
			jobs:   job.New(job.Config{Capacity: s.capacity}),
			budget: b,
			cache:  extractCache(s),
		}, nil

	case storePostgres:
		if s.storeDSN == "" {
			return storeBundle{}, errNoStoreDSN
		}
		return openPostgres(ctx, s)

	default:
		return storeBundle{}, fmt.Errorf("alchemy: unknown -store %q; want %q or %q", s.store, storeMemory, storePostgres)
	}
}

func openPostgres(ctx context.Context, s settings) (storeBundle, error) {
	initCtx, cancel := context.WithTimeout(ctx, storeInitTimeout)
	defer cancel()

	pool, err := pgxpool.New(initCtx, s.storeDSN)
	if err != nil {
		return storeBundle{}, fmt.Errorf("alchemy: postgres pool: %w", err)
	}
	if err := pool.Ping(initCtx); err != nil {
		pool.Close()
		return storeBundle{}, fmt.Errorf("alchemy: postgres ping: %w", err)
	}

	pgJobs, err := job.NewPG(pool, job.PGConfig{
		Config: job.Config{Capacity: s.capacity},
		Schema: s.storeSchema,
	})
	if err != nil {
		pool.Close()
		return storeBundle{}, fmt.Errorf("alchemy: postgres job store: %w", err)
	}
	if err := pgJobs.Migrate(initCtx); err != nil {
		pool.Close()
		return storeBundle{}, fmt.Errorf("alchemy: postgres job migrate: %w", err)
	}

	var pgBudget *budget.Postgres
	if s.modelConcurrency > 0 {
		pgBudget, err = budget.NewPostgres(initCtx, pool, budget.PostgresConfig{
			Limit: s.modelConcurrency,
		})
		if err != nil {
			pool.Close()
			return storeBundle{}, fmt.Errorf("alchemy: postgres budget: %w", err)
		}
	}

	var pgCache cache.Cache
	if s.extractCache > 0 {
		pgCache, err = cache.NewPostgres(initCtx, pool, cache.PostgresConfig{
			MaxEntries: s.extractCache,
		})
		if err != nil {
			if pgBudget != nil {
				pgBudget.Close()
			}
			pool.Close()
			return storeBundle{}, fmt.Errorf("alchemy: postgres cache: %w", err)
		}
	}

	var b budget.Budget
	if pgBudget != nil {
		b = pgBudget
	}
	return storeBundle{
		jobs:   pgJobs,
		budget: b,
		cache:  pgCache,
		close: func() {
			if pgBudget != nil {
				pgBudget.Close()
			}
			pool.Close()
		},
	}, nil
}
