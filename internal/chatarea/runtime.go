// Package chatarea 装配 ChatArea 交互审计和统计模块。
//
//	Agent / Plugin / HTTP → Service → DAO → Postgres
package chatarea

import (
	"context"
	"fmt"

	"JuanNiang-Neo/internal/chatarea/dao"
	"JuanNiang-Neo/internal/chatarea/service"

	"gorm.io/gorm"
)

type Service = service.Service
type MetadataAdapter = service.MetadataAdapter

type options struct {
	db      *gorm.DB
	adapter MetadataAdapter
}

type Option func(*options)

func WithDB(db *gorm.DB) Option                  { return func(o *options) { o.db = db } }
func WithAdapter(adapter MetadataAdapter) Option { return func(o *options) { o.adapter = adapter } }

type Runtime struct{ Service *Service }

func CreateRuntime(ctx context.Context, opts ...Option) (*Runtime, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if o.db == nil {
		return nil, fmt.Errorf("chatarea: database is required")
	}
	d := dao.NewDAO(o.db)
	cutover, err := d.Setup(ctx)
	if err != nil {
		return nil, fmt.Errorf("chatarea schema: %w", err)
	}
	svc, err := service.NewService(d, o.adapter, cutover)
	if err != nil {
		return nil, err
	}
	return &Runtime{Service: svc}, nil
}

func (r *Runtime) Release(ctx context.Context) error {
	if r == nil {
		return nil
	}
	return r.Service.Close(ctx)
}

var AuditContext = service.AuditContext
var ReportFailure = service.ReportFailure
var SensitiveText = service.SensitiveText
var CleanText = service.CleanText
var MessageText = service.MessageText
