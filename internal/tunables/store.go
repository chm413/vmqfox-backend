// Package tunables 持有「运行参数」的进程内快照，并负责从 settings 表热加载。
//
// 设计取舍：这些参数读取频繁（每个请求的限流、每次通知投递），不能每次查库；
// 但后台修改后必须生效，所以用 atomic.Pointer 保存不可变快照，
// 由后台协程每 10 秒刷新一次，设置保存成功后也会立即 Reload 一次。
package tunables

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// Store 是运行参数的只读快照 + 刷新器。
type Store struct {
	repo     port.SettingRepository
	defaults config.Tunables
	logger   *log.Logger

	current  atomic.Pointer[config.Tunables]
	reloadMu sync.Mutex
}

func New(repo port.SettingRepository, defaults config.Tunables, logger *log.Logger) *Store {
	if logger == nil {
		logger = log.Default()
	}
	store := &Store{repo: repo, defaults: defaults, logger: logger}
	store.current.Store(&defaults)
	return store
}

// Current 返回当前快照。返回值是副本，调用方修改不会影响其他读者。
func (s *Store) Current() config.Tunables {
	return *s.current.Load()
}

// RateRules 是中间件所需的限流额度快照。
func (s *Store) RateRules() config.RateLimitRules {
	return s.Current().RateLimitRules()
}

// Reload 从数据库重新解析运行参数；失败时保留旧快照并返回错误。
// 后台保存成功后调用它可以立即生效；后台协程也会周期调用兜底。
func (s *Store) Reload(ctx context.Context) error {
	if s.repo == nil {
		return nil
	}
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()

	values, err := s.repo.GetMany(ctx, setting.TunableKeys())
	if err != nil {
		return err
	}
	next, err := config.ParseTunables(values, s.defaults)
	if err != nil {
		return err
	}
	s.current.Store(&next)
	return nil
}

// Run 周期性刷新，直到 ctx 结束。刷新失败只记日志，绝不让旧值失效。
func (s *Store) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Reload(ctx); err != nil && ctx.Err() == nil {
				s.logger.Printf("运行参数刷新失败，继续使用上一次快照: %v", err)
			}
		}
	}
}
