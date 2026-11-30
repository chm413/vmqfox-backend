package tunables

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// settingsStub 只实现运行参数读取所需的仓储方法。
type settingsStub struct {
	values map[string]string
	err    error
}

func (s *settingsStub) Get(context.Context, string) (string, error) {
	return "", port.ErrNotFound
}

func (s *settingsStub) GetMany(_ context.Context, keys []string) (map[string]string, error) {
	if s.err != nil {
		return nil, s.err
	}
	result := make(map[string]string, len(keys))
	for _, key := range keys {
		if value, ok := s.values[key]; ok {
			result[key] = value
		}
	}
	return result, nil
}

func (s *settingsStub) GetManyForUpdate(ctx context.Context, keys []string) (map[string]string, error) {
	return s.GetMany(ctx, keys)
}

func (s *settingsStub) Set(context.Context, string, string) error { return nil }

func (s *settingsStub) SetMany(context.Context, map[string]string) error { return nil }

var _ port.SettingRepository = (*settingsStub)(nil)

func TestStoreReloadAppliesDatabaseValues(t *testing.T) {
	repo := &settingsStub{values: map[string]string{
		setting.RateLoginLimitKey:     "7",
		setting.NotifyPollIntervalKey: "3s",
	}}
	store := New(repo, config.DefaultTunables(), nil)
	if got := store.Current().RateLimits.Login.Limit; got != 10 {
		t.Fatalf("初始快照应为环境变量默认值 10，实际 %d", got)
	}

	if err := store.Reload(context.Background()); err != nil {
		t.Fatalf("加载合法设置应成功: %v", err)
	}
	current := store.Current()
	if current.RateLimits.Login.Limit != 7 {
		t.Fatalf("限流值未生效，实际 %d", current.RateLimits.Login.Limit)
	}
	if current.NotificationPollInterval != 3*time.Second {
		t.Fatalf("扫描周期未生效，实际 %v", current.NotificationPollInterval)
	}
	if store.RateRules().Login.Limit != 7 {
		t.Fatalf("RateRules 应返回最新快照")
	}
}

func TestStoreReloadKeepsOldSnapshotOnInvalidValue(t *testing.T) {
	repo := &settingsStub{values: map[string]string{
		setting.RateLoginLimitKey:     "7",
		setting.NotifyPollIntervalKey: "not-a-duration",
	}}
	store := New(repo, config.DefaultTunables(), nil)
	if err := store.Reload(context.Background()); err == nil {
		t.Fatal("非法值必须返回错误")
	}
	if got := store.Current().RateLimits.Login.Limit; got != 10 {
		t.Fatalf("加载失败时必须保留旧快照，实际 %d", got)
	}
}

func TestStoreReloadSurfacesRepositoryError(t *testing.T) {
	repo := &settingsStub{err: errors.New("db down")}
	store := New(repo, config.DefaultTunables(), nil)
	if err := store.Reload(context.Background()); err == nil {
		t.Fatal("仓储错误必须上抛")
	}
}

func TestStoreWithoutRepositoryIsNoop(t *testing.T) {
	store := New(nil, config.DefaultTunables(), nil)
	if err := store.Reload(context.Background()); err != nil {
		t.Fatalf("无仓储时 Reload 应为空操作: %v", err)
	}
}
