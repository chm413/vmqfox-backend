import React, { useState, useEffect } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { settingsApi, SystemSettings } from '@/api'
import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { CopyButton } from '@/components/common/copy-button'
import { QRCodeView } from '@/components/common/qr-code-view'
import { decodeQRFromFile } from '@/lib/decode-qr'
import { Settings, Key, Shield, RefreshCw, Save, QrCode, Upload, Smartphone, Gauge } from 'lucide-react'
import { toast } from 'sonner'

type TunableKey = keyof SystemSettings

interface TunableField {
  key: TunableKey
  label: string
  placeholder?: string
  hint?: string
}

interface TunableGroup {
  title: string
  hint: string
  fields: TunableField[]
}

// 运行参数表单：key 必须与后端 setting.TunableKeys() 一致。
// 环境变量只作为首次启动的默认值，保存后由后端热加载（最长 10 秒生效）。
const tunableGroups: TunableGroup[] = [
  {
    title: '通知投递（Outbox）',
    hint: '回调失败按指数退避重试；租约必须大于单次投递超时。',
    fields: [
      { key: 'notifyPollInterval', label: '扫描周期', placeholder: '2s' },
      { key: 'notifyAttemptTimeout', label: '单次超时', placeholder: '10s' },
      { key: 'notifyLeaseDuration', label: '租约时长', placeholder: '45s' },
      { key: 'notifyBatchSize', label: '批次大小', placeholder: '20' },
      { key: 'notifyConcurrency', label: '并发数', placeholder: '4' },
      { key: 'notifyMaxAttempts', label: '最大尝试次数', placeholder: '20' },
    ],
  },
  {
    title: '生命周期任务',
    hint: '关单扫描与历史清理；保留时长为 0 表示不清理。',
    fields: [
      { key: 'lifecyclePollInterval', label: '扫描周期', placeholder: '10s' },
      { key: 'lifecycleAttemptTimeout', label: '单次超时', placeholder: '10s' },
      { key: 'lifecycleBatchSize', label: '批次大小', placeholder: '100' },
      { key: 'historyRetention', label: '历史保留时长', placeholder: '720h', hint: '0 表示不清理' },
    ],
  },
  {
    title: '监控端匹配',
    hint: '签名时间窗越小越安全，但设备时钟误差大时容易误拒；匹配偏差不得大于签名窗口。',
    fields: [
      { key: 'monitorHeartbeatTimeout', label: '心跳离线阈值', placeholder: '3m' },
      { key: 'monitorSignTtl', label: '签名时间窗', placeholder: '5m' },
      { key: 'monitorMatchSkew', label: '订单匹配偏差', placeholder: '1m' },
    ],
  },
]

interface RateLimitRow {
  label: string
  limitKey: TunableKey
  windowKey: TunableKey
}

const rateLimitRows: RateLimitRow[] = [
  { label: '登录', limitKey: 'rateLoginLimit', windowKey: 'rateLoginWindow' },
  { label: 'EPay 下单', limitKey: 'rateCreateLimit', windowKey: 'rateCreateWindow' },
  { label: '公开查询（IP）', limitKey: 'ratePublicReadLimit', windowKey: 'ratePublicReadWindow' },
  { label: '公开查询（令牌）', limitKey: 'ratePublicTokenLimit', windowKey: 'ratePublicTokenWindow' },
  { label: '二维码生成', limitKey: 'rateQrcodeLimit', windowKey: 'rateQrcodeWindow' },
  { label: '监控心跳', limitKey: 'rateMonitorHeartLimit', windowKey: 'rateMonitorHeartWindow' },
  { label: '到账推送', limitKey: 'rateMonitorPushLimit', windowKey: 'rateMonitorPushWindow' },
]

interface FallbackQrFieldProps {
  label: string
  payType: 1 | 2
  placeholder: string
  value: string
  onChange: (value: string) => void
}

// 兜底收款码输入项：支持手动填写或上传图片识别，有内容时展示预览
const FallbackQrField: React.FC<FallbackQrFieldProps> = ({ label, payType, placeholder, value, onChange }) => {
  const handleFileUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    // 重置选择，保证重复上传同一张图片也能触发识别
    e.target.value = ''
    if (!file) return

    const content = await decodeQRFromFile(file)
    if (content) {
      onChange(content)
      toast.success('二维码识别成功')
    } else {
      toast.error('未能识别出有效的二维码内容，请手动输入')
    }
  }

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <label className="text-xs font-medium text-muted-foreground">{label}</label>
        <Button
          variant="ghost"
          size="sm"
          asChild
          className="h-7 px-2 text-xs rounded-xl hover:bg-primary/10 hover:text-primary cursor-pointer"
        >
          <label>
            <Upload className="size-3" />
            上传识别
            <input type="file" accept="image/*" onChange={handleFileUpload} className="hidden" />
          </label>
        </Button>
      </div>
      <Input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        className="font-mono text-xs"
      />
      {value && (
        <div className="pt-2 flex justify-center">
          <QRCodeView url={value} size={120} payType={payType} />
        </div>
      )}
    </div>
  )
}

export const SettingsView: React.FC = () => {
  const queryClient = useQueryClient()

  const { data } = useQuery({
    queryKey: ['system-settings'],
    queryFn: settingsApi.get,
  })

  const [formData, setFormData] = useState<Partial<SystemSettings>>({
    user: '',
    pass: '',
    key: '',
    close: '5',
    wxpay: '',
    zfbpay: '',
    alipayAccount: '',
  })

  useEffect(() => {
    if (data) {
      setFormData({ ...data, pass: '' })
    }
  }, [data])

  const updateMutation = useMutation({
    mutationFn: (values: Partial<SystemSettings>) => settingsApi.update(values),
    onSuccess: () => {
      toast.success('系统配置已成功保存')
      queryClient.invalidateQueries({ queryKey: ['system-settings'] })
    },
    onError: (err) => {
      toast.error(err instanceof Error ? err.message : '保存配置失败')
    },
  })

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    updateMutation.mutate(formData)
  }

  // 随机生成 32 位安全 Key：使用 crypto.getRandomValues，避免 Math.random 产生可预测密钥
  const generateRandomKey = () => {
    const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'
    const randomBytes = new Uint32Array(32)
    crypto.getRandomValues(randomBytes)
    let res = ''
    for (let i = 0; i < randomBytes.length; i++) {
      res += chars.charAt(randomBytes[i] % chars.length)
    }
    setFormData((prev) => ({ ...prev, key: res }))
  }

  return (
    <div className="space-y-6">
      <form onSubmit={handleSubmit}>
        <Card className="p-6">
          <CardHeader className="p-0 pb-6 flex flex-row items-center justify-between">
            <div className="flex items-center gap-2">
              <div className="p-2 rounded-2xl bg-primary/10 text-primary">
                <Settings className="size-4" />
              </div>
              <div>
                <CardTitle className="text-base">全局核心配置</CardTitle>
                <p className="text-xs text-muted-foreground mt-0.5">修改通讯密钥、订单有效期与收款配置</p>
              </div>
            </div>
            <Button type="submit" disabled={updateMutation.isPending} className="gap-1.5 rounded-2xl">
              <Save className="size-3.5" />
              保存配置
            </Button>
          </CardHeader>

          <CardContent className="p-0 space-y-5">
            {/* 通讯密钥 */}
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-xs font-medium text-muted-foreground flex items-center gap-1">
                  <Key className="size-3.5 text-primary" /> 通讯密钥 (Key)
                </label>
                <div className="flex items-center gap-1">
                  <CopyButton text={formData.key || ''} label="通讯密钥" />
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={generateRandomKey}
                    className="h-7 px-2 text-xs rounded-xl hover:bg-primary/10 hover:text-primary"
                  >
                    <RefreshCw className="size-3" />
                    随机生成
                  </Button>
                </div>
              </div>
              <Input
                value={formData.key}
                onChange={(e) => setFormData({ ...formData, key: e.target.value })}
                placeholder="用于挂机端心跳与到账推送的签名密钥"
                className="font-mono text-xs"
              />
              <p className="text-xs text-muted-foreground">
                仅用于挂机端心跳/到账推送签名；商户密钥在商户管理里。
              </p>
            </div>

            {/* 订单超时 */}
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">订单超时自动关闭 (分钟)</label>
                <Input
                  type="number"
                  value={formData.close}
                  onChange={(e) => setFormData({ ...formData, close: e.target.value })}
                  placeholder="默认 5 分钟"
                />
              </div>
            </div>

            {/* 微信/支付宝收款码 */}
            <div className="pt-4 border-t border-border/60">
              <div className="text-xs font-semibold text-foreground mb-1 flex items-center gap-1.5">
                <QrCode className="size-3.5 text-primary" /> 微信/支付宝收款码
              </div>
              <p className="text-xs text-muted-foreground mb-3">
                全站共用一张，支付宝可留空并用下面的收款账号走转账确认单
              </p>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <FallbackQrField
                  label="微信收款码 (wxpay)"
                  payType={1}
                  placeholder="wxp://..."
                  value={formData.wxpay || ''}
                  onChange={(value) => setFormData((prev) => ({ ...prev, wxpay: value }))}
                />
                <FallbackQrField
                  label="支付宝收款码 (zfbpay)"
                  payType={2}
                  placeholder="https://qr.alipay.com/..."
                  value={formData.zfbpay || ''}
                  onChange={(value) => setFormData((prev) => ({ ...prev, zfbpay: value }))}
                />
              </div>
            </div>

            {/* 支付宝转账确认单 */}
            <div className="pt-4 border-t border-border/60">
              <div className="text-xs font-semibold text-foreground mb-1 flex items-center gap-1.5">
                <Smartphone className="size-3.5 text-primary" /> 支付宝转账确认单
              </div>
              <p className="text-xs text-muted-foreground mb-3">
                填写后，支付宝订单的收银台会多一个「打开支付宝付款」按钮：点开直接进入转账界面，
                金额已预填，只需确认即可完成支付。留空则保持原来的扫码方式，两种方式互不影响。
              </p>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">
                  支付宝收款账号（手机号或邮箱）
                </label>
                <Input
                  value={formData.alipayAccount || ''}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, alipayAccount: e.target.value }))
                  }
                  placeholder="例如 13800138000 或 pay@example.com"
                />
                <p className="text-xs text-muted-foreground">
                  必须是能正常收款的支付宝账号；填错会导致跳转后转账页空白。
                </p>
              </div>
            </div>

            {/* 修改管理员凭据 */}
            <div className="pt-4 border-t border-border/60">
              <div className="text-xs font-semibold text-foreground mb-3 flex items-center gap-1.5">
                <Shield className="size-3.5 text-primary" /> 管理员凭据修改
              </div>
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-muted-foreground">管理员用户名</label>
                  <Input
                    value={formData.user}
                    onChange={(e) => setFormData({ ...formData, user: e.target.value })}
                    placeholder="管理员用户名"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-muted-foreground">新密码 (留空则不修改)</label>
                  <Input
                    type="password"
                    value={formData.pass}
                    onChange={(e) => setFormData({ ...formData, pass: e.target.value })}
                    placeholder="不修改请留空"
                  />
                </div>
              </div>
            </div>
          </CardContent>
        </Card>

        {/* 运行参数：原先由环境变量控制，V3.9 起改为后台管理（密钥/网段仍留在环境变量） */}
        <Card className="p-6 mt-6">
          <CardHeader className="p-0 pb-6">
            <div className="flex items-center gap-2">
              <div className="p-2 rounded-2xl bg-amber-500/10 text-amber-600">
                <Gauge className="size-4" />
              </div>
              <div>
                <CardTitle className="text-base">运行参数</CardTitle>
                <p className="text-xs text-muted-foreground mt-0.5">
                  保存后由后端热加载（最长 10 秒生效，限流立即生效）；环境变量只作为首次启动默认值
                </p>
              </div>
            </div>
          </CardHeader>
          <CardContent className="p-0 space-y-6">
            {tunableGroups.map((group) => (
              <section key={group.title} className="space-y-3">
                <div>
                  <div className="text-xs font-semibold text-foreground">{group.title}</div>
                  <p className="text-[11px] text-muted-foreground mt-1">{group.hint}</p>
                </div>
                <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
                  {group.fields.map((field) => (
                    <div key={field.key} className="space-y-1.5">
                      <label className="text-xs font-medium text-muted-foreground">{field.label}</label>
                      <Input
                        value={formData[field.key] ?? ''}
                        onChange={(e) =>
                          setFormData((prev) => ({ ...prev, [field.key]: e.target.value }) as Partial<SystemSettings>)
                        }
                        placeholder={field.placeholder}
                        className="font-mono text-xs"
                      />
                      {field.hint && <p className="text-[11px] text-muted-foreground">{field.hint}</p>}
                    </div>
                  ))}
                </div>
              </section>
            ))}

            <section className="space-y-3">
              <div>
                <div className="text-xs font-semibold text-foreground">限流（固定窗口）</div>
                <p className="text-[11px] text-muted-foreground mt-1">
                  按客户端 IP 或公开令牌计数；限流值填 0 视为关闭该桶（不推荐）。窗口示例：30s、1m、1h
                </p>
              </div>
              <div className="space-y-2">
                {rateLimitRows.map((row) => (
                  <div key={row.limitKey} className="grid grid-cols-1 md:grid-cols-3 gap-3 items-end">
                    <label className="text-xs font-medium text-muted-foreground">{row.label}</label>
                    <Input
                      type="number"
                      min={0}
                      value={formData[row.limitKey] ?? ''}
                      onChange={(e) =>
                        setFormData((prev) => ({ ...prev, [row.limitKey]: e.target.value }) as Partial<SystemSettings>)
                      }
                      placeholder="次数"
                      className="font-mono text-xs"
                    />
                    <Input
                      value={formData[row.windowKey] ?? ''}
                      onChange={(e) =>
                        setFormData((prev) => ({ ...prev, [row.windowKey]: e.target.value }) as Partial<SystemSettings>)
                      }
                      placeholder="窗口，如 1m"
                      className="font-mono text-xs"
                    />
                  </div>
                ))}
              </div>
            </section>
          </CardContent>
        </Card>
      </form>
    </div>
  )
}
