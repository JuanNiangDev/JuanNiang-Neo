// Package groupactivity 装配群聊主动活跃模块。
// Runtime → service（调度/取消/回执）→ dao → Postgres；Agent 通过回调注入。
package groupactivity

import (
	"context"
	"errors"
	"sync"

	"gorm.io/gorm"

	"JuanNiang-Neo/internal/groupactivity/dao"
	"JuanNiang-Neo/internal/groupactivity/modules"
	"JuanNiang-Neo/internal/groupactivity/service"
)

type Service = service.Service
type Config = modules.Config
type State = modules.State
type Record = modules.Record
type Request = modules.Request
type Result = modules.Result
type Filter = modules.Filter
type Group = modules.Group
type Action = modules.Action
type Dependencies = service.Dependencies

// Runtime 只持有模块服务，数据库由宿主所有。
type Runtime struct{ Service *service.Service }
type options struct {
	db        *gorm.DB
	deps      Dependencies
	autoStart bool
}
type Option func(*options)

// WithDB 注入宿主持有的数据库；模块不会关闭该连接。
func WithDB(db *gorm.DB) Option { return func(o *options) { o.db = db } }

// WithDependencies 注入 Agent 与 Adapter 的窄回调。
func WithDependencies(d Dependencies) Option { return func(o *options) { o.deps = d } }

// WithAutoStart 允许宿主完成反向引用装配后再启动 worker，避免初始化时序竞争。
func WithAutoStart(enabled bool) Option { return func(o *options) { o.autoStart = enabled } }

// CreateRuntime 增量初始化表结构并装配群活动服务。
func CreateRuntime(ctx context.Context, opts ...Option) (*Runtime, error) {
	o := options{autoStart: true}
	for _, opt := range opts {
		opt(&o)
	}
	if o.db == nil || o.deps.Run == nil {
		return nil, errors.New("group activity requires DB and Runner")
	}
	d := dao.NewDAO(o.db)
	if e := d.Setup(ctx); e != nil {
		return nil, e
	}
	s := service.NewService(d, o.deps)
	if o.autoStart {
		s.Start()
	}
	rt := &Runtime{Service: s}
	defaultMu.Lock()
	defaultRuntime = rt
	defaultMu.Unlock()
	return rt, nil
}

// Release 停止本模块所有后台任务；重复调用安全。
func (r *Runtime) Release() error {
	if r == nil {
		return nil
	}
	return r.Service.Close()
}

var defaultMu sync.Mutex
var defaultRuntime *Runtime

// ReleaseRuntime 释放最近装配的运行时，注入的数据库保持由宿主管理。
func ReleaseRuntime() error {
	defaultMu.Lock()
	r := defaultRuntime
	defaultRuntime = nil
	defaultMu.Unlock()
	return r.Release()
}
