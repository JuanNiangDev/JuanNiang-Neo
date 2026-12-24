// Package memory 是 Agent Memory V2 的自包含装配层。
//
// 分层:
//
//	Runtime (装配/生命周期) ──▶ service (形成/召回/索引/GC) ──▶ dao (Postgres)
//	                                      └──────────────▶ cache (Redis 工作窗口)
//
// 使用: CreateRuntime(WithDB(db), WithCache(cache)) → rt.Service → ReleaseRuntime().
package memory

import (
	"context"
	"fmt"

	"JuanNiang-Neo/infrastructure/postgres"
	corecache "JuanNiang-Neo/internal/core/cache"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/logging"
	memcache "JuanNiang-Neo/internal/memory/cache"
	"JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/service"

	"gorm.io/gorm"
)

var log = logging.NewModule("memory-v2")

type Service = service.Service
type FormationFunc = service.FormationFunc
type Indexer = service.Indexer
type DenseHit = service.DenseHit

type Runtime struct {
	Service *service.Service

	db    *gorm.DB
	ownDB bool
}

type Option func(*options)

type options struct {
	db        *gorm.DB
	cache     *corecache.Cache
	formation service.FormationFunc
	indexer   service.Indexer
	conf      service.Config
}

func WithDB(db *gorm.DB) Option { return func(o *options) { o.db = db } }

func WithCache(c *corecache.Cache) Option { return func(o *options) { o.cache = c } }

func WithFormation(fn service.FormationFunc) Option { return func(o *options) { o.formation = fn } }

func WithIndexer(indexer service.Indexer) Option { return func(o *options) { o.indexer = indexer } }

func WithConfig(conf service.Config) Option { return func(o *options) { o.conf = conf } }

var defaultRuntime *Runtime

func CreateRuntime(opts ...Option) (*Runtime, error) {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	db := o.db
	ownDB := false
	if db == nil {
		var err error
		db, err = postgres.NewPostgresClient()
		if err != nil {
			return nil, fmt.Errorf("memory runtime -> connect postgres: %w", err)
		}
		ownDB = true
	}
	d := dao.NewDao(db)
	if err := d.Setup(context.Background()); err != nil {
		if ownDB {
			if sqlDB, derr := db.DB(); derr == nil {
				_ = sqlDB.Close()
			}
		}
		return nil, err
	}
	if err := d.MigrateLegacy(context.Background()); err != nil {
		log.Warn("Memory V2 legacy 迁移失败，将继续以空 V2 数据启动", "err", err)
	}
	var working service.WorkingStore
	if o.cache != nil {
		working = memcache.NewStore(o.cache)
	}
	o.conf.CheckWorkingEvidence = db.Migrator().HasTable(&models.ChatRecord{})
	svc := service.NewService(d, working, o.formation, o.indexer, o.conf)
	svc.Start()
	rt := &Runtime{Service: svc, db: db, ownDB: ownDB}
	defaultRuntime = rt
	log.Info("Memory V2 runtime 已启动", "own_db", ownDB, "redis", o.cache != nil, "rag", o.indexer != nil)
	return rt, nil
}

func (r *Runtime) ReleaseRuntime() error {
	if r == nil {
		return nil
	}
	if r.Service != nil {
		_ = r.Service.Close()
	}
	if r.ownDB && r.db != nil {
		if sqlDB, err := r.db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	if defaultRuntime == r {
		defaultRuntime = nil
	}
	return nil
}

func ReleaseRuntime() error {
	if defaultRuntime == nil {
		return nil
	}
	return defaultRuntime.ReleaseRuntime()
}

// ForgetEvidence 允许关闭 Memory V2 时撤销审计和已有的派生记忆。
func ForgetEvidence(ctx context.Context, db *gorm.DB, recordID, actor int64, reason string) (int64, error) {
	return dao.NewDao(db).ForgetEvidence(ctx, recordID, actor, reason)
}
