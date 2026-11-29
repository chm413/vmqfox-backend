package usecase

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/domain/epay"
	"github.com/hulisang/vmqfox-backend/internal/domain/merchant"
	"github.com/hulisang/vmqfox-backend/internal/domain/order"
	"github.com/hulisang/vmqfox-backend/internal/domain/secret"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// 本文件的替身刻意不放在 fakes_test.go：商户用例要断言「密钥只回一次」这类性质，
// 依赖共享替身会让别的测试改动间接打断这里的断言。

type merchantServiceTestClock struct{ now time.Time }

func (c merchantServiceTestClock) Now() time.Time { return c.now }

// merchantServiceTestRepo 是 port.MerchantRepository 的内存实现。
type merchantServiceTestRepo struct {
	items     map[int64]merchant.Merchant
	nextID    int64
	createErr error
}

func newMerchantServiceTestRepo() *merchantServiceTestRepo {
	return &merchantServiceTestRepo{items: make(map[int64]merchant.Merchant)}
}

func (r *merchantServiceTestRepo) Create(_ context.Context, value merchant.Merchant) (merchant.Merchant, error) {
	if r.createErr != nil {
		return merchant.Merchant{}, r.createErr
	}
	r.nextID++
	value.ID = r.nextID
	r.items[value.ID] = value
	return value, nil
}

func (r *merchantServiceTestRepo) FindByID(_ context.Context, id int64) (merchant.Merchant, error) {
	value, ok := r.items[id]
	if !ok {
		return merchant.Merchant{}, port.ErrNotFound
	}
	return value, nil
}

func (r *merchantServiceTestRepo) FindByNo(_ context.Context, no string) (merchant.Merchant, error) {
	for _, value := range r.items {
		if value.No == no {
			return value, nil
		}
	}
	return merchant.Merchant{}, port.ErrNotFound
}

func (r *merchantServiceTestRepo) List(context.Context) ([]merchant.Merchant, error) {
	items := make([]merchant.Merchant, 0, len(r.items))
	for id := int64(1); id <= r.nextID; id++ {
		if value, ok := r.items[id]; ok {
			items = append(items, value)
		}
	}
	return items, nil
}

func (r *merchantServiceTestRepo) Update(_ context.Context, value merchant.Merchant) error {
	if _, ok := r.items[value.ID]; !ok {
		return port.ErrNotFound
	}
	r.items[value.ID] = value
	return nil
}

func (r *merchantServiceTestRepo) Delete(_ context.Context, id int64) error {
	if _, ok := r.items[id]; !ok {
		return port.ErrNotFound
	}
	delete(r.items, id)
	return nil
}

func (r *merchantServiceTestRepo) Count(context.Context) (int64, error) {
	return int64(len(r.items)), nil
}

// merchantServiceTestKeys 复刻真实仓储的两代制语义，轮换后能查回上一代。
type merchantServiceTestKeys struct {
	rows      map[string]merchant.Key
	upsertErr error
	rotateErr error
	openErr   error
	rotated   []merchant.Key
}

func newMerchantServiceTestKeys() *merchantServiceTestKeys {
	return &merchantServiceTestKeys{rows: make(map[string]merchant.Key)}
}

func merchantServiceTestKeyID(merchantID int64, protocol merchant.Protocol, generation int8) string {
	return protocol.String() + "|" + strconv.FormatInt(merchantID, 10) + "|" + strconv.Itoa(int(generation))
}

func (k *merchantServiceTestKeys) FindActive(_ context.Context, merchantID int64, protocol merchant.Protocol) (merchant.Key, error) {
	value, ok := k.rows[merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationCurrent)]
	if !ok {
		return merchant.Key{}, port.ErrNotFound
	}
	return value, nil
}

func (k *merchantServiceTestKeys) FindAllForVerify(_ context.Context, merchantID int64, protocol merchant.Protocol) ([]merchant.Key, error) {
	items := make([]merchant.Key, 0, 2)
	for _, generation := range []int8{merchant.GenerationCurrent, merchant.GenerationPrevious} {
		if value, ok := k.rows[merchantServiceTestKeyID(merchantID, protocol, generation)]; ok {
			items = append(items, value)
		}
	}
	return items, nil
}

func (k *merchantServiceTestKeys) Upsert(_ context.Context, value merchant.Key) error {
	if k.upsertErr != nil {
		return k.upsertErr
	}
	k.rows[merchantServiceTestKeyID(value.MerchantID, value.Protocol, value.Generation)] = value
	return nil
}

// OpenProtocol 与真实仓储一致：仅当当前代不存在时写入，否则返回冲突。
func (k *merchantServiceTestKeys) OpenProtocol(_ context.Context, merchantID int64, protocol merchant.Protocol, next merchant.Key) error {
	if k.openErr != nil {
		return k.openErr
	}
	slot := merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationCurrent)
	if _, ok := k.rows[slot]; ok {
		return port.ErrConflict
	}
	next.MerchantID = merchantID
	next.Protocol = protocol
	next.Generation = merchant.GenerationCurrent
	k.rows[slot] = next
	return nil
}

// UpdatePeerPublicKey 与真实仓储一致：覆盖该商户该协议的全部代。
func (k *merchantServiceTestKeys) UpdatePeerPublicKey(_ context.Context, merchantID int64, protocol merchant.Protocol, peerPublicKey string) error {
	found := false
	for id, value := range k.rows {
		if value.MerchantID == merchantID && value.Protocol == protocol {
			value.PeerPublicKey = peerPublicKey
			k.rows[id] = value
			found = true
		}
	}
	if !found {
		return port.ErrNotFound
	}
	return nil
}

func (k *merchantServiceTestKeys) Rotate(_ context.Context, merchantID int64, protocol merchant.Protocol, next merchant.Key) error {
	if k.rotateErr != nil {
		return k.rotateErr
	}
	k.rotated = append(k.rotated, next)

	delete(k.rows, merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationPrevious))
	if current, ok := k.rows[merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationCurrent)]; ok {
		current.Generation = merchant.GenerationPrevious
		k.rows[merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationPrevious)] = current
	}
	next.MerchantID = merchantID
	next.Protocol = protocol
	next.Generation = merchant.GenerationCurrent
	k.rows[merchantServiceTestKeyID(merchantID, protocol, merchant.GenerationCurrent)] = next
	return nil
}

func (k *merchantServiceTestKeys) DeleteByMerchant(_ context.Context, merchantID int64) error {
	for key, value := range k.rows {
		if value.MerchantID == merchantID {
			delete(k.rows, key)
		}
	}
	return nil
}

var (
	_ port.MerchantRepository    = (*merchantServiceTestRepo)(nil)
	_ port.MerchantKeyRepository = (*merchantServiceTestKeys)(nil)
)

func newMerchantServiceTestBox(t *testing.T) *secret.Box {
	t.Helper()
	box, err := secret.New(map[int][]byte{1: []byte("0123456789abcdef0123456789abcdef")}, 1)
	if err != nil {
		t.Fatalf("构造主密钥失败: %v", err)
	}
	return box
}

func newMerchantServiceUnderTest(t *testing.T, box *secret.Box) (*MerchantService, *merchantServiceTestRepo, *merchantServiceTestKeys) {
	t.Helper()
	repo := newMerchantServiceTestRepo()
	keys := newMerchantServiceTestKeys()
	clock := merchantServiceTestClock{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}
	service, err := NewMerchantService(MerchantServiceDeps{
		Merchants: repo,
		Keys:      keys,
		Secrets:   box,
		Now:       clock.Now,
	})
	if err != nil {
		t.Fatalf("构造商户用例失败: %v", err)
	}
	return service, repo, keys
}

// TestMerchantServiceCreateReturnsSecretOnce 覆盖「创建时下发 V1 密钥、之后只能看到 hint」。
func TestMerchantServiceCreateReturnsSecretOnce(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)

	result, err := service.Create(context.Background(), CreateMerchantInput{
		Name:         " 自营站 ",
		CloseMinutes: 30,
		Note:         "联系人 13800000000",
	})
	if err != nil {
		t.Fatalf("创建商户失败: %v", err)
	}

	if !merchant.IsValidV1Secret(result.SecretPlain) {
		t.Fatalf("下发的 V1 密钥不符合规范: %q", result.SecretPlain)
	}
	if result.SecretHint != merchant.HintV1(result.SecretPlain) || len(result.SecretHint) != 4 {
		t.Fatalf("hint 应为密钥末 4 位，实际 %q", result.SecretHint)
	}
	if !strings.HasPrefix(result.Merchant.No, "M") || len(result.Merchant.No) != 14 {
		t.Fatalf("商户号应为 14 位且以 M 开头，实际 %q", result.Merchant.No)
	}
	if result.Merchant.Name != "自营站" {
		t.Fatalf("商户名称应被去掉首尾空白，实际 %q", result.Merchant.Name)
	}
	if !result.Merchant.Enabled {
		t.Fatal("新建商户应默认启用，停用会让运营以为创建失败")
	}
	if result.PublicKeyPEM != "" {
		t.Fatalf("V2 默认不开通，创建时不应下发平台公钥，实际 %q", result.PublicKeyPEM)
	}

	// 明文必须能用 AAD 解回来：这是「解密点 fail-fast」的前提。
	key, err := keys.FindActive(context.Background(), result.Merchant.ID, merchant.ProtocolEPayV1)
	if err != nil {
		t.Fatalf("未写入 V1 密钥: %v", err)
	}
	if key.Generation != merchant.GenerationCurrent || key.Hint != result.SecretHint {
		t.Fatalf("写入的密钥代或 hint 不正确: %+v", key)
	}
	if key.PeerPublicKey != "" {
		t.Fatalf("V1 行不应写入 peer_public_key，实际 %q", key.PeerPublicKey)
	}
	plain, err := box.Open(key.SecretCipher, key.SecretNonce, key.AAD(), key.KeyVersion)
	if err != nil {
		t.Fatalf("解密 V1 密钥失败: %v", err)
	}
	if string(plain) != result.SecretPlain {
		t.Fatalf("解回的密钥与下发的不一致")
	}

	views, err := service.List(context.Background())
	if err != nil {
		t.Fatalf("查询商户列表失败: %v", err)
	}
	if len(views) != 1 {
		t.Fatalf("列表应只有 1 个商户，实际 %d", len(views))
	}
	view := views[0]
	if !view.V1Enabled || view.V2Enabled {
		t.Fatalf("协议开通状态应为 V1 开、V2 关，实际 %+v", view)
	}
	if view.V1Hint != result.SecretHint || view.V2Hint != "" {
		t.Fatalf("列表 hint 不正确: %+v", view)
	}

	// 列表响应任何字段都不得携带明文或密文，用整体序列化做兜底断言。
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("序列化商户视图失败: %v", err)
	}
	if strings.Contains(string(raw), result.SecretPlain) {
		t.Fatalf("商户视图泄露了密钥明文: %s", raw)
	}
	for _, forbidden := range []string{"secret", "cipher", "nonce"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("商户视图出现了不该有的字段 %q: %s", forbidden, raw)
		}
	}
}

// TestMerchantServiceCreateRejectsMissingMasterKey 保证主密钥缺失时不 panic 也不写库。
func TestMerchantServiceCreateRejectsMissingMasterKey(t *testing.T) {
	service, repo, _ := newMerchantServiceUnderTest(t, nil)

	_, err := service.Create(context.Background(), CreateMerchantInput{Name: "自营站", CloseMinutes: 30})
	if err == nil {
		t.Fatal("主密钥缺失时创建商户必须失败")
	}
	code, ok := ErrorCodeOf(err)
	if !ok || code != CodeConfiguration {
		t.Fatalf("应返回配置错误，实际 %v（code=%v）", err, code)
	}
	if !strings.Contains(err.Error(), "VMQ_MASTER_KEY") {
		t.Fatalf("错误文案必须指明 VMQ_MASTER_KEY，实际 %q", err.Error())
	}
	if len(repo.items) != 0 {
		t.Fatalf("主密钥缺失时不应写入商户行，实际 %d 行", len(repo.items))
	}
}

// TestMerchantServiceCreateRollsBackWhenKeyWriteFails 避免留下「没有密钥的商户」。
func TestMerchantServiceCreateRollsBackWhenKeyWriteFails(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, repo, keys := newMerchantServiceUnderTest(t, box)
	keys.upsertErr = errors.New("写入被拒绝")

	if _, err := service.Create(context.Background(), CreateMerchantInput{Name: "自营站", CloseMinutes: 30}); err == nil {
		t.Fatal("密钥写入失败时创建必须失败")
	}
	if len(repo.items) != 0 {
		t.Fatalf("密钥写入失败后应补偿删除商户行，实际残留 %d 行", len(repo.items))
	}
}

// TestMerchantServiceRotateKeepsPreviousGenerationAndPeerPublicKey 覆盖两代制与 peer_public_key 保留。
func TestMerchantServiceRotateKeepsPreviousGenerationAndPeerPublicKey(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)
	ctx := context.Background()

	created, err := service.Create(ctx, CreateMerchantInput{Name: "合作方站", CloseMinutes: 0})
	if err != nil {
		t.Fatalf("创建商户失败: %v", err)
	}
	// 模拟已开通 V2 并粘贴了商户公钥：轮换时必须原样带入新代。
	privatePEM, publicPEM, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成平台密钥对失败: %v", err)
	}
	const peerPublicKey = "-----BEGIN PUBLIC KEY-----\nPEER\n-----END PUBLIC KEY-----\n"
	v2Key := merchant.Key{
		MerchantID:    created.Merchant.ID,
		Protocol:      merchant.ProtocolEPayV2,
		Generation:    merchant.GenerationCurrent,
		PeerPublicKey: peerPublicKey,
		Hint:          merchant.HintPublicKey(publicPEM),
	}
	cipherText, nonce, version, err := box.Seal(privatePEM, v2Key.AAD())
	if err != nil {
		t.Fatalf("加密平台私钥失败: %v", err)
	}
	v2Key.SecretCipher, v2Key.SecretNonce, v2Key.KeyVersion = cipherText, nonce, version
	if err := keys.Upsert(ctx, v2Key); err != nil {
		t.Fatalf("写入 V2 密钥失败: %v", err)
	}

	// V1 轮换：新密钥可解，旧密钥仍在 generation=0。
	oldV1, err := keys.FindActive(ctx, created.Merchant.ID, merchant.ProtocolEPayV1)
	if err != nil {
		t.Fatalf("读取 V1 当前代失败: %v", err)
	}
	if oldV1.Hint != created.SecretHint {
		t.Fatalf("轮换前当前代 hint 应与创建时下发的一致: %+v", oldV1)
	}
	rotated, err := service.RotateKey(ctx, created.Merchant.ID, merchant.ProtocolEPayV1)
	if err != nil {
		t.Fatalf("轮换 V1 密钥失败: %v", err)
	}
	if !merchant.IsValidV1Secret(rotated.Secret) || rotated.Hint != merchant.HintV1(rotated.Secret) {
		t.Fatalf("轮换结果不合法: %+v", rotated)
	}
	if rotated.Secret == created.SecretPlain {
		t.Fatal("轮换必须生成新密钥")
	}
	current, err := keys.FindActive(ctx, created.Merchant.ID, merchant.ProtocolEPayV1)
	if err != nil {
		t.Fatalf("轮换后读取当前代失败: %v", err)
	}
	newPlain, err := box.Open(current.SecretCipher, current.SecretNonce, current.AAD(), current.KeyVersion)
	if err != nil {
		t.Fatalf("解密新密钥失败: %v", err)
	}
	if string(newPlain) != rotated.Secret {
		t.Fatal("新密钥解密结果与下发值不一致")
	}
	if current.Hint != rotated.Hint {
		t.Fatalf("新代 hint 与下发值不一致: %+v", current)
	}
	previous, ok := keys.rows[merchantServiceTestKeyID(created.Merchant.ID, merchant.ProtocolEPayV1, merchant.GenerationPrevious)]
	if !ok {
		t.Fatal("旧密钥应降级为 generation=0 继续用于验签")
	}
	// 关键回归：仓储轮换只改 generation、不重新加密密文。
	// 上一代的密文与 nonce 必须原样保留，且按降级后的行仍能解开——
	// 这同时约束服务层不要再「偷偷重加密上一代」，那种补偿会把义务散给每个调用方。
	if !bytes.Equal(previous.SecretCipher, oldV1.SecretCipher) || !bytes.Equal(previous.SecretNonce, oldV1.SecretNonce) {
		t.Fatal("轮换不应重写上一代密文：密文与 nonce 必须原样保留")
	}
	oldPlain, err := box.Open(previous.SecretCipher, previous.SecretNonce, previous.AAD(), previous.KeyVersion)
	if err != nil {
		t.Fatalf("降级为 generation=0 后旧密文必须仍可解密，实际: %v", err)
	}
	if string(oldPlain) != created.SecretPlain {
		t.Fatal("generation=0 应保留轮换前的旧密钥")
	}

	// V2 轮换：换的是我方平台私钥，商户公钥必须原样带入。
	v2Rotated, err := service.RotateKey(ctx, created.Merchant.ID, merchant.ProtocolEPayV2)
	if err != nil {
		t.Fatalf("轮换 V2 密钥失败: %v", err)
	}
	if v2Rotated.Secret != "" {
		t.Fatalf("V2 轮换不应返回共享密钥明文，实际 %q", v2Rotated.Secret)
	}
	block, _ := pem.Decode([]byte(v2Rotated.PublicKey))
	if block == nil || block.Type != "PUBLIC KEY" {
		t.Fatalf("V2 轮换应下发新的平台公钥 PEM，实际 %q", v2Rotated.PublicKey)
	}
	if v2Rotated.Hint != merchant.HintPublicKey([]byte(v2Rotated.PublicKey)) {
		t.Fatalf("V2 hint 应为新公钥指纹，实际 %q", v2Rotated.Hint)
	}
	for _, generation := range []int8{merchant.GenerationCurrent, merchant.GenerationPrevious} {
		row, exists := keys.rows[merchantServiceTestKeyID(created.Merchant.ID, merchant.ProtocolEPayV2, generation)]
		if !exists {
			t.Fatalf("V2 generation=%d 缺失", generation)
		}
		if row.PeerPublicKey != peerPublicKey {
			t.Fatalf("轮换后 generation=%d 的 peer_public_key 被改动: %q", generation, row.PeerPublicKey)
		}
	}
	// 上一代平台私钥必须仍可用旧公钥解出，否则在途 V2 验签会整段失效。
	previousV2 := keys.rows[merchantServiceTestKeyID(created.Merchant.ID, merchant.ProtocolEPayV2, merchant.GenerationPrevious)]
	if !bytes.Equal(previousV2.SecretCipher, v2Key.SecretCipher) {
		t.Fatal("V2 轮换同样不应重写上一代密文")
	}
	previousPrivate, err := box.Open(previousV2.SecretCipher, previousV2.SecretNonce, previousV2.AAD(), previousV2.KeyVersion)
	if err != nil {
		t.Fatalf("解密上一代平台私钥失败: %v", err)
	}
	if string(previousPrivate) != string(privatePEM) {
		t.Fatal("generation=0 应保留轮换前的平台私钥")
	}
}

// TestMerchantServiceRotateRejectsUnopenedProtocol 保证「未开通」不会退化成「写入一把新密钥」。
func TestMerchantServiceRotateRejectsUnopenedProtocol(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, _ := newMerchantServiceUnderTest(t, box)
	ctx := context.Background()

	created, err := service.Create(ctx, CreateMerchantInput{Name: "自营站", CloseMinutes: 30})
	if err != nil {
		t.Fatalf("创建商户失败: %v", err)
	}
	_, err = service.RotateKey(ctx, created.Merchant.ID, merchant.ProtocolEPayV2)
	code, ok := ErrorCodeOf(err)
	if !ok || code != CodeInvalidState {
		t.Fatalf("未开通 V2 时轮换应返回状态错误，实际 %v（code=%v）", err, code)
	}
	if !strings.Contains(err.Error(), "未开通 V2") {
		t.Fatalf("错误文案应指明协议未开通，实际 %q", err.Error())
	}

	if _, err := service.RotateKey(ctx, created.Merchant.ID, merchant.ProtocolNative); err == nil {
		t.Fatal("原生协议不应参与商户密钥轮换")
	}
	if _, err := service.RotateKey(ctx, 999, merchant.ProtocolEPayV1); err == nil {
		t.Fatal("商户不存在时轮换必须失败")
	}
}

// TestMerchantServicePlatformPublicKeyRecomputedFromPrivate 证明公钥不需要单独入库。
func TestMerchantServicePlatformPublicKeyRecomputedFromPrivate(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)
	ctx := context.Background()

	created, err := service.Create(ctx, CreateMerchantInput{Name: "合作方站", CloseMinutes: 30})
	if err != nil {
		t.Fatalf("创建商户失败: %v", err)
	}

	// 未开通 V2 时导出公钥必须明确失败，而不是返回空串让商户去乱猜。
	if _, err := service.PlatformPublicKey(ctx, created.Merchant.ID); err == nil {
		t.Fatal("未开通 V2 时导出平台公钥必须失败")
	} else if code, ok := ErrorCodeOf(err); !ok || code != CodeNotFound {
		t.Fatalf("应返回未找到错误，实际 %v（code=%v）", err, code)
	}

	privatePEM, publicPEM, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成平台密钥对失败: %v", err)
	}
	v2Key := merchant.Key{
		MerchantID:    created.Merchant.ID,
		Protocol:      merchant.ProtocolEPayV2,
		Generation:    merchant.GenerationCurrent,
		PeerPublicKey: "商户公钥占位",
		Hint:          merchant.HintPublicKey(publicPEM),
	}
	cipherText, nonce, version, err := box.Seal(privatePEM, v2Key.AAD())
	if err != nil {
		t.Fatalf("加密平台私钥失败: %v", err)
	}
	v2Key.SecretCipher, v2Key.SecretNonce, v2Key.KeyVersion = cipherText, nonce, version
	if err := keys.Upsert(ctx, v2Key); err != nil {
		t.Fatalf("写入 V2 密钥失败: %v", err)
	}

	exported, err := service.PlatformPublicKey(ctx, created.Merchant.ID)
	if err != nil {
		t.Fatalf("导出平台公钥失败: %v", err)
	}
	if exported != string(publicPEM) {
		t.Fatal("导出的平台公钥应与私钥重算结果逐字节一致")
	}

	// 用主密钥以外的密钥解不出：证明密文确实受主密钥保护。
	otherBox, err := secret.New(map[int][]byte{1: []byte("ffffffffffffffffffffffffffffffff")}, 1)
	if err != nil {
		t.Fatalf("构造另一把主密钥失败: %v", err)
	}
	if _, err := otherBox.Open(v2Key.SecretCipher, v2Key.SecretNonce, v2Key.AAD(), v2Key.KeyVersion); err == nil {
		t.Fatal("换一把主密钥不应能解开平台私钥")
	}
}

// TestMerchantServiceUpdateAndValidation 覆盖字段校验与更新语义。
func TestMerchantServiceUpdateAndValidation(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, _ := newMerchantServiceUnderTest(t, box)
	ctx := context.Background()

	created, err := service.Create(ctx, CreateMerchantInput{Name: "自营站", CloseMinutes: 30})
	if err != nil {
		t.Fatalf("创建商户失败: %v", err)
	}

	updated, err := service.Update(ctx, created.Merchant.ID, UpdateMerchantInput{
		Name:         "自营站-停用",
		Enabled:      false,
		CloseMinutes: 0,
		Note:         "临时停用",
	})
	if err != nil {
		t.Fatalf("更新商户失败: %v", err)
	}
	if updated.Enabled || updated.Name != "自营站-停用" || updated.CloseMinutes != 0 || updated.Note != "临时停用" {
		t.Fatalf("更新结果不符合预期: %+v", updated)
	}
	// 停用不改动密钥：仍要能验签、能回调在途订单。
	if !updated.V1Enabled || updated.V1Hint != created.SecretHint {
		t.Fatalf("更新不应影响已开通的密钥: %+v", updated)
	}

	cases := []struct {
		name  string
		input UpdateMerchantInput
	}{
		{"空名称", UpdateMerchantInput{Name: "  ", CloseMinutes: 30}},
		{"名称超长", UpdateMerchantInput{Name: strings.Repeat("商", 65), CloseMinutes: 30}},
		{"有效期越界", UpdateMerchantInput{Name: "自营站", CloseMinutes: 1441}},
		{"有效期负数", UpdateMerchantInput{Name: "自营站", CloseMinutes: -1}},
		{"备注超长", UpdateMerchantInput{Name: "自营站", CloseMinutes: 30, Note: strings.Repeat("备", 256)}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := service.Update(ctx, created.Merchant.ID, testCase.input)
			code, ok := ErrorCodeOf(err)
			if !ok || code != CodeInvalidArgument {
				t.Fatalf("应返回参数错误，实际 %v（code=%v）", err, code)
			}
		})
	}

	if _, err := service.Update(ctx, 999, UpdateMerchantInput{Name: "自营站", CloseMinutes: 30}); err == nil {
		t.Fatal("商户不存在时更新必须失败")
	} else if code, ok := ErrorCodeOf(err); !ok || code != CodeNotFound {
		t.Fatalf("应返回未找到错误，实际 %v（code=%v）", err, code)
	}
}

// TestNewMerchantServiceRequiresRepositories 保证装配漏项在构造期就失败。
func TestNewMerchantServiceRequiresRepositories(t *testing.T) {
	if _, err := NewMerchantService(MerchantServiceDeps{}); err == nil {
		t.Fatal("缺少仓储时构造商户用例必须失败")
	}
}

// TestMerchantServiceUpdatePeerKeyCoversAllGenerations 锁定安全修复：
// 换商户公钥必须覆盖**全部代**，否则上一代残留的旧公钥仍能验签——
// 商户私钥泄露后走「换公钥」，旧私钥等于没吊销。
func TestMerchantServiceUpdatePeerKeyCoversAllGenerations(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)

	_, oldPeer, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成旧商户公钥失败: %v", err)
	}
	created, err := service.Create(context.Background(), CreateMerchantInput{
		Name:          "换钥商户",
		Protocol:      merchant.ProtocolEPayV2,
		PeerPublicKey: string(oldPeer),
	})
	if err != nil {
		t.Fatalf("创建 V2 商户失败: %v", err)
	}

	// 手工补一条上一代（模拟该商户已经轮换过平台密钥）：
	// 真实轮换会原样保留 peer_public_key，所以上一代此刻仍是旧公钥。
	previousID := merchantServiceTestKeyID(created.Merchant.ID, merchant.ProtocolEPayV2, merchant.GenerationPrevious)
	keys.rows[previousID] = merchant.Key{
		MerchantID:    created.Merchant.ID,
		Protocol:      merchant.ProtocolEPayV2,
		Generation:    merchant.GenerationPrevious,
		PeerPublicKey: string(oldPeer),
	}

	_, newPeer, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成新商户公钥失败: %v", err)
	}
	peerText := string(newPeer)
	if _, err := service.Update(context.Background(), created.Merchant.ID, UpdateMerchantInput{
		Name:          "换钥商户",
		Enabled:       true,
		CloseMinutes:  30,
		PeerPublicKey: &peerText,
	}); err != nil {
		t.Fatalf("更新商户公钥失败: %v", err)
	}

	normalized, err := merchant.NormalizeRSAPublicKeyPEM(peerText)
	if err != nil {
		t.Fatalf("规范化新公钥失败: %v", err)
	}
	current := keys.rows[merchantServiceTestKeyID(created.Merchant.ID, merchant.ProtocolEPayV2, merchant.GenerationCurrent)]
	if current.PeerPublicKey != normalized {
		t.Fatalf("当前代公钥未更新，实际 %q", current.PeerPublicKey)
	}
	previous := keys.rows[previousID]
	if previous.PeerPublicKey != normalized {
		t.Fatalf("上一代仍残留旧公钥（旧私钥可继续签单），实际 %q", previous.PeerPublicKey)
	}
}

// TestMerchantServiceUpdatePeerKeyRequiresV2 锁定 Low 修复：
// 未开通 V2 的商户提交公钥时，必须在写商户行之前失败，
// 不能「名字已改、接口报 400」。
func TestMerchantServiceUpdatePeerKeyRequiresV2(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, repo, _ := newMerchantServiceUnderTest(t, box)

	created, err := service.Create(context.Background(), CreateMerchantInput{Name: "V1 商户"})
	if err != nil {
		t.Fatalf("创建 V1 商户失败: %v", err)
	}

	_, peer, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成商户公钥失败: %v", err)
	}
	peerText := string(peer)
	_, err = service.Update(context.Background(), created.Merchant.ID, UpdateMerchantInput{
		Name:          "改名后应保持原名",
		Enabled:       true,
		CloseMinutes:  30,
		PeerPublicKey: &peerText,
	})
	if err == nil {
		t.Fatal("未开通 V2 的商户提交公钥必须失败")
	}
	if stored := repo.items[created.Merchant.ID]; stored.Name != "V1 商户" {
		t.Fatalf("失败时不得写入商户行，实际名称已变为 %q", stored.Name)
	}
}

// TestMerchantServiceRejectsPlatformKeyAsPeerKey 锁定「商户公钥 ≠ 平台公钥」守卫。
//
// 现场最常见的误操作：商户已拿到自己的平台公钥，改配置时又把它贴进「商户公钥」框。
// 两把公钥语义相反（一把验商户签名、一把给商户验我方签名），填反了双方都验不过，
// 而报错只有「签名错误」，排查方向会完全跑偏。
//
// 创建路径不校验：平台密钥对是创建时才生成的，调用方提交前不可能知道这把公钥。
func TestMerchantServiceRejectsPlatformKeyAsPeerKey(t *testing.T) {
	box := newMerchantServiceTestBox(t)
	service, repo, _ := newMerchantServiceUnderTest(t, box)

	_, peerPublic, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成商户密钥对失败: %v", err)
	}
	created, err := service.Create(context.Background(), CreateMerchantInput{
		Name:          "V2 商户",
		Protocol:      merchant.ProtocolEPayV2,
		PeerPublicKey: string(peerPublic),
	})
	if err != nil {
		t.Fatalf("创建 V2 商户失败: %v", err)
	}

	platformPEM, err := service.PlatformPublicKey(context.Background(), created.Merchant.ID)
	if err != nil {
		t.Fatalf("导出平台公钥失败: %v", err)
	}
	peerText := platformPEM
	_, err = service.Update(context.Background(), created.Merchant.ID, UpdateMerchantInput{
		Name:          "改名不应生效",
		Enabled:       false,
		CloseMinutes:  5,
		PeerPublicKey: &peerText,
	})
	if err == nil {
		t.Fatal("把平台公钥当商户公钥必须拒绝")
	}
	// 守卫必须在写商户行之前：否则「改名 + 误填公钥」会先落库再报 400。
	if stored := repo.items[created.Merchant.ID]; stored.Name != "V2 商户" || !stored.Enabled || stored.CloseMinutes != 0 {
		t.Fatalf("失败时不得写入商户行，实际 name=%q enabled=%v close=%d",
			stored.Name, stored.Enabled, stored.CloseMinutes)
	}
	if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("应为 CodeInvalidArgument，实际 code=%v err=%v", code, err)
	}

	// 合法的新商户公钥仍然可以保存（守卫不能把正常路径也拦了）。
	_, fresh, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成新商户密钥对失败: %v", err)
	}
	freshText := string(fresh)
	if _, err := service.Update(context.Background(), created.Merchant.ID, UpdateMerchantInput{
		Name:          "V2 商户",
		Enabled:       true,
		CloseMinutes:  30,
		PeerPublicKey: &freshText,
	}); err != nil {
		t.Fatalf("合法公钥应能保存，实际 %v", err)
	}
}

// TestMerchantServiceEnableProtocolOpensSecondProtocol 锁定「不换 pid 追加开通」：
//
// 接入方先用 V1 跑通、后来要上 V2 时，重建商户会换 merchant_no（对账主键），
// 所以必须在原商户上追加。追加不得影响已开通协议，也不得把已有密钥降级。
func TestMerchantServiceEnableProtocolOpensSecondProtocol(t *testing.T) {
	ctx := context.Background()
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)

	created, err := service.Create(ctx, CreateMerchantInput{
		Name:         "先 V1 后 V2",
		Protocol:     merchant.ProtocolEPayV1,
		CloseMinutes: 30,
	})
	if err != nil {
		t.Fatalf("创建 V1 商户失败: %v", err)
	}
	_, peerPublic, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成商户密钥对失败: %v", err)
	}

	opened, err := service.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolEPayV2, string(peerPublic))
	if err != nil {
		t.Fatalf("追加开通 V2 失败: %v", err)
	}
	if opened.MerchantNo != created.Merchant.No || opened.Protocol != merchant.ProtocolEPayV2 {
		t.Fatalf("开通结果归属错误: %+v（期望商户 %s / V2）", opened, created.Merchant.No)
	}
	if opened.PublicKey == "" || opened.Hint == "" {
		t.Fatalf("V2 开通必须返回平台公钥与指纹: %+v", opened)
	}
	if opened.Secret != "" {
		t.Fatal("V2 没有共享密钥，不得下发 secret")
	}

	// 平台公钥必须与导出接口一致：两条路径都从同一把私钥重算，不能出现两个版本。
	exported, err := service.PlatformPublicKey(ctx, created.Merchant.ID)
	if err != nil {
		t.Fatalf("导出平台公钥失败: %v", err)
	}
	if exported != opened.PublicKey {
		t.Fatal("开通返回的平台公钥与导出接口不一致")
	}

	// V1 必须原样保留；V2 必须落在当前代并带上商户公钥。
	if _, err := keys.FindActive(ctx, created.Merchant.ID, merchant.ProtocolEPayV1); err != nil {
		t.Fatalf("追加 V2 后 V1 密钥不应消失: %v", err)
	}
	v2, err := keys.FindActive(ctx, created.Merchant.ID, merchant.ProtocolEPayV2)
	if err != nil {
		t.Fatalf("V2 当前代密钥未写入: %v", err)
	}
	if v2.Generation != merchant.GenerationCurrent || strings.TrimSpace(v2.PeerPublicKey) == "" {
		t.Fatalf("V2 密钥行不完整: generation=%d peer=%q", v2.Generation, v2.PeerPublicKey)
	}

	// 重复开通不是幂等：必须报「已开通」，否则会静默覆盖商户端正在用的密钥。
	if _, err := service.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolEPayV2, string(peerPublic)); err == nil {
		t.Fatal("重复开通 V2 必须被拒绝")
	} else if code, _ := ErrorCodeOf(err); code != CodeInvalidState {
		t.Fatalf("重复开通应为 CodeInvalidState，实际 code=%v err=%v", code, err)
	}

	// 管理端列表应同时显示两个协议已开通。
	views, err := service.List(ctx)
	if err != nil || len(views) != 1 {
		t.Fatalf("商户列表异常: views=%d err=%v", len(views), err)
	}
	if !views[0].V1Enabled || !views[0].V2Enabled {
		t.Fatalf("列表应显示 V1/V2 均已开通: %+v", views[0])
	}
}

// TestMerchantServiceEnableProtocolRejectsBadInput 锁定追加开通的失败面：
// 非法协议、无效公钥必须在生成/写库之前拒绝；并发冲突要映射成可重试的业务错误。
func TestMerchantServiceEnableProtocolRejectsBadInput(t *testing.T) {
	ctx := context.Background()
	box := newMerchantServiceTestBox(t)
	service, _, keys := newMerchantServiceUnderTest(t, box)

	created, err := service.Create(ctx, CreateMerchantInput{Name: "V1 商户", Protocol: merchant.ProtocolEPayV1})
	if err != nil {
		t.Fatalf("创建 V1 商户失败: %v", err)
	}

	if _, err := service.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolNative, ""); err == nil {
		t.Fatal("原生协议不允许追加开通")
	} else if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("非法协议应为 CodeInvalidArgument，实际 code=%v", code)
	}

	if _, err := service.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolEPayV2, "not-a-pem"); err == nil {
		t.Fatal("无效商户公钥必须被拒绝")
	} else if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("无效公钥应为 CodeInvalidArgument，实际 code=%v", code)
	}
	if _, err := keys.FindActive(ctx, created.Merchant.ID, merchant.ProtocolEPayV2); !errors.Is(err, port.ErrNotFound) {
		t.Fatalf("失败时不得残留 V2 密钥行: %v", err)
	}

	// 并发开通：仓储返回冲突时必须是 CodeConflict，而不是 500。
	_, peerPublic, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成商户密钥对失败: %v", err)
	}
	keys.openErr = port.ErrConflict
	if _, err := service.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolEPayV2, string(peerPublic)); err == nil {
		t.Fatal("并发冲突必须报错")
	} else if code, _ := ErrorCodeOf(err); code != CodeConflict {
		t.Fatalf("并发冲突应为 CodeConflict，实际 code=%v err=%v", code, err)
	}
}

// TestMerchantServiceEnableProtocolRequiresMasterKey 锁定部署缺主密钥时的失败面：
// 必须在写库之前拒绝，且文案要指向环境变量，而不是让管理员去猜参数。
func TestMerchantServiceEnableProtocolRequiresMasterKey(t *testing.T) {
	service, err := NewMerchantService(MerchantServiceDeps{
		Merchants: newMerchantServiceTestRepo(),
		Keys:      newMerchantServiceTestKeys(),
	})
	if err != nil {
		t.Fatalf("构造用例失败: %v", err)
	}
	if _, err := service.EnableProtocol(context.Background(), 1, merchant.ProtocolEPayV2, "x"); err == nil {
		t.Fatal("未配置主密钥时必须拒绝开通")
	} else if code, _ := ErrorCodeOf(err); code != CodeConfiguration {
		t.Fatalf("应为 CodeConfiguration，实际 code=%v err=%v", code, err)
	}
}

// TestEnabledProtocolServesEPayRequests 串起「管理端开通 → EPay 验签入口」：
// 同一个商户先用 V1 共享密钥签下单报文，再在原商户上追加 V2、用商户私钥签同一报文，
// 真实 EPayService 必须分别认出 V1 / V2 并回传正确协议。
//
// 这条用例补的是「开通成功但协议实际不可用」的空洞：只断言密钥行落库，
// 无法证明验签路径真的读到了新协议；而协议回传错了，商户收到的回调会验不过。
func TestEnabledProtocolServesEPayRequests(t *testing.T) {
	ctx := context.Background()
	box := newMerchantServiceTestBox(t)
	merchantService, repo, keys := newMerchantServiceUnderTest(t, box)

	created, err := merchantService.Create(ctx, CreateMerchantInput{
		Name:     "协议联调商户",
		Protocol: merchant.ProtocolEPayV1,
	})
	if err != nil {
		t.Fatalf("创建 V1 商户失败: %v", err)
	}

	core, err := NewOrderService(OrderServiceDeps{
		Transactions: &passthroughTransactions{},
		Orders:       &epayV1Orders{byKey: make(map[string]order.Order)},
		PriceLocks:   &epayV1PriceLocks{taken: make(map[int64]bool)},
		QRCodes:      &epayV1QRCodes{exact: make(map[int64]string)},
		Settings:     newMapSettings(map[string]string{}),
		Outbox:       &recordingOutbox{},
		Clock:        fakeClock{now: epayTestNow},
		OrderIDs:     fakeOrderIDs{value: "20261129000001"},
		PublicTokens: &scriptedTokens{tokens: []string{testToken(1)}},
		FrontendURL:  "https://pay.example.test",
	})
	if err != nil {
		t.Fatalf("构造订单用例失败: %v", err)
	}
	epayService, err := NewEPayService(EPayServiceDeps{
		Orders:       core,
		Merchants:    repo,
		MerchantKeys: keys,
		MasterKeys:   box,
		NotifyURLs:   epayV1NotifyURLs{},
	})
	if err != nil {
		t.Fatalf("构造 EPay 用例失败: %v", err)
	}

	baseParams := map[string]string{
		"pid":          created.Merchant.No,
		"type":         "alipay",
		"out_trade_no": "T20261129001",
		"notify_url":   "https://m.example.com/notify",
		"return_url":   "https://m.example.com/return",
		"name":         "协议联调商品",
		"money":        "12.50",
	}

	// V1：共享密钥签名必须被认出。
	v1Params := make(map[string]string, len(baseParams)+2)
	for name, value := range baseParams {
		v1Params[name] = value
	}
	v1Sign, err := epay.SignV1(v1Params, created.SecretPlain)
	if err != nil {
		t.Fatalf("V1 签名失败: %v", err)
	}
	v1Params["sign"] = v1Sign
	v1Params["sign_type"] = "MD5"
	identity, protocol, err := epayService.Authenticate(ctx, v1Params)
	if err != nil {
		t.Fatalf("V1 验签应通过，实际 %v", err)
	}
	if identity.ID != created.Merchant.ID || protocol != merchant.ProtocolEPayV1 {
		t.Fatalf("V1 商户身份/协议不正确: id=%d protocol=%v", identity.ID, protocol)
	}

	// 追加 V2，然后用商户私钥签同一报文。
	merchantPrivate, merchantPublic, err := merchant.NewRSAKeyPair()
	if err != nil {
		t.Fatalf("生成商户密钥对失败: %v", err)
	}
	opened, err := merchantService.EnableProtocol(ctx, created.Merchant.ID, merchant.ProtocolEPayV2, string(merchantPublic))
	if err != nil {
		t.Fatalf("追加开通 V2 失败: %v", err)
	}
	if opened.PublicKey == "" {
		t.Fatal("开通 V2 必须返回平台公钥")
	}

	v2Params := make(map[string]string, len(baseParams)+2)
	for name, value := range baseParams {
		v2Params[name] = value
	}
	v2Params["timestamp"] = strconv.FormatInt(epayTestNow.Unix(), 10)
	v2Sign, err := epay.SignV2(v2Params, merchantPrivate)
	if err != nil {
		t.Fatalf("V2 签名失败: %v", err)
	}
	v2Params["sign"] = v2Sign
	v2Params["sign_type"] = "RSA"

	identity, protocol, err = epayService.Authenticate(ctx, v2Params)
	if err != nil {
		t.Fatalf("追加开通后 V2 验签应通过，实际 %v", err)
	}
	if identity.ID != created.Merchant.ID || protocol != merchant.ProtocolEPayV2 {
		t.Fatalf("V2 商户身份/协议不正确: id=%d protocol=%v", identity.ID, protocol)
	}

	// 篡改金额必须失败：证明 V2 分支验的是真签名，而不是「有 sign 就放行」。
	tampered := make(map[string]string, len(v2Params))
	for name, value := range v2Params {
		tampered[name] = value
	}
	tampered["money"] = "13.50"
	if _, _, err := epayService.Authenticate(ctx, tampered); err == nil {
		t.Fatal("篡改金额后 V2 必须验签失败")
	}
}
