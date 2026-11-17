import React, { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { merchantApi, MerchantItem, MerchantRotateResult } from '@/api'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableHeader, TableBody, TableHead, TableRow, TableCell } from '@/components/ui/table'
import { Switch } from '@/components/ui/switch'
import { CopyButton } from '@/components/common/copy-button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Plus, Store, KeyRound, Pencil, ShieldCheck, AlertTriangle, Plug } from 'lucide-react'
import { toast } from 'sonner'

/**
 * 网关对外地址。接入方后台（独角数卡/彩虹等）第一个要填的就是「易支付接口地址」，
 * 填错了表现为「签名错误」或「返回非 JSON」，是最常见的对接事故。
 *
 * 默认取当前访问地址（管理台与网关同源）；但管理台经常是走内网 IP 或反代访问的，
 * 那时 origin 不是接入方能访问的公网域名，所以允许手工改并持久化。
 */
const GATEWAY_BASE_STORAGE = 'vmq.gatewayBase'

const loadGatewayBase = (): string => {
  try {
    const saved = localStorage.getItem(GATEWAY_BASE_STORAGE)
    if (saved) return saved
  } catch {
    // 隐私模式下 localStorage 会抛异常，退回 origin 即可。
  }
  return window.location.origin
}

const saveGatewayBase = (value: string) => {
  try {
    localStorage.setItem(GATEWAY_BASE_STORAGE, value)
  } catch {
    // 忽略：存不下不影响本次会话使用。
  }
}

/** 拼交接文本：运营复制一次就能整段发给接入方，不用来回凑字段。 */
const buildAccessText = (item: MerchantItem, base: string, publicKey: string): string => {
  const lines = [
    '【EPay 接入信息】',
    `接口地址：${base}/`,
    `商户ID（pid）：${item.merchantNo}`,
    '下单端点：POST /mapi.php（API 下单，返回 JSON）；GET /submit.php（页面跳转）',
  ]
  const keyNote = '商户密钥：创建/轮换时一次性下发，服务端不保存明文。遗失请在商户管理里点钥匙图标重新轮换（旧配置会立即失效）。'
  if (item.v1Enabled && !item.v2Enabled) {
    lines.push('签名方式：MD5（EPay V1）', keyNote)
  } else if (item.v2Enabled && !item.v1Enabled) {
    lines.push(
      '签名方式：RSA2（SHA256withRSA，双向签名）',
      '时间戳：下单必须带 10 位秒级 timestamp，与网关偏差不得超过 300 秒',
      '平台公钥（用于验证网关响应与回调签名）：',
      publicKey || '（公钥加载失败，请在商户管理里点盾牌图标重新导出）',
    )
  } else {
    lines.push(
      '可用协议：V1（MD5）/ V2（RSA2）二选一',
      keyNote,
      '平台公钥（V2 用，验证网关响应与回调签名）：',
      publicKey || '（公钥加载失败，请在商户管理里点盾牌图标重新导出）',
    )
  }
  return lines.join('\n')
}

/**
 * 一次性密钥弹窗的载荷。
 * 明文只存在于 create / rotateKey 的响应里，关掉这个弹窗就再也拿不到——
 * 所以这里必须把「商户号 + 密钥 + 配置到哪」一次讲清，且不允许误关后重查。
 */
interface SecretPayload {
  title: string
  merchantNo: string
  protocol: number
  secret?: string
  publicKey?: string
  hint?: string
}

const protocolLabel = (protocol: number) => {
  if (protocol === 1) return 'EPay V1'
  if (protocol === 2) return 'EPay V2'
  return 'VMQ 原生'
}

export const MerchantsView: React.FC = () => {
  const queryClient = useQueryClient()

  const { data, isLoading } = useQuery({
    queryKey: ['merchants'],
    queryFn: () => merchantApi.list(),
  })

  // 创建
  const [createOpen, setCreateOpen] = useState(false)
  const [createName, setCreateName] = useState('')
  const [createClose, setCreateClose] = useState('30')
  const [createNote, setCreateNote] = useState('')
  /** 1=V1 共享密钥（默认）；2=V2 RSA 双向签名，需要商户公钥 */
  const [createProtocol, setCreateProtocol] = useState<1 | 2>(1)
  const [createPeerKey, setCreatePeerKey] = useState('')

  // 编辑
  const [editTarget, setEditTarget] = useState<MerchantItem | null>(null)
  const [editName, setEditName] = useState('')
  const [editClose, setEditClose] = useState('30')
  const [editNote, setEditNote] = useState('')
  // 留空表示不改公钥：列表接口不返回公钥明文，回显一个「看不见的旧值」只会误导运营。
  const [editPeerKey, setEditPeerKey] = useState('')

  // 轮换
  const [rotateTarget, setRotateTarget] = useState<MerchantItem | null>(null)
  const [rotateProtocol, setRotateProtocol] = useState<1 | 2>(1)

  // 一次性密钥 / 公钥展示
  const [secret, setSecret] = useState<SecretPayload | null>(null)

  // 接入信息（交接给接入方用的汇总面板）
  const [infoTarget, setInfoTarget] = useState<MerchantItem | null>(null)
  /**
   * 公钥连商户 id 一起存：慢请求回来时用户可能已经切到别的商户，
   * 只存字符串会把 A 的公钥显示在 B 的面板上。
   */
  const [infoKey, setInfoKey] = useState<{ id: number; pem: string } | null>(null)

  const [gatewayBase, setGatewayBase] = useState<string>(loadGatewayBase)

  const updateGatewayBase = (value: string) => {
    setGatewayBase(value)
    saveGatewayBase(value)
  }

  const openInfo = async (item: MerchantItem) => {
    setInfoTarget(item)
    if (!item.v2Enabled) return
    try {
      const result = await merchantApi.publicKey(item.id)
      setInfoKey({ id: item.id, pem: result.publicKey })
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '获取平台公钥失败')
    }
  }

  const infoPublicKey = infoKey && infoTarget && infoKey.id === infoTarget.id ? infoKey.pem : ''

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['merchants'] })

  const createMutation = useMutation({
    mutationFn: () =>
      merchantApi.create({
        name: createName.trim(),
        closeMinutes: Number(createClose) || 0,
        note: createNote.trim(),
        protocol: createProtocol,
        // V1 不传公钥：多传一个空字段会让后端误以为要在 V1 上校验公钥。
        peerPublicKey: createProtocol === 2 ? createPeerKey.trim() : undefined,
      }),
    onSuccess: (result) => {
      toast.success(`商户 ${result.merchantNo} 已创建`)
      setCreateOpen(false)
      setCreateName('')
      setCreateClose('30')
      setCreateNote('')
      setCreatePeerKey('')
      const createdProtocol = createProtocol
      setCreateProtocol(1)
      invalidate()
      setSecret({
        title: createdProtocol === 2 ? '商户已创建 — 请把平台公钥交给商户' : '商户已创建 — 请立即保存密钥',
        merchantNo: result.merchantNo,
        protocol: createdProtocol,
        secret: result.secret,
        publicKey: result.publicKey,
        hint: result.hint,
      })
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '创建失败'),
  })

  // 查看平台公钥：V2 商户把平台公钥配到自己面板用，可反复导出（不是一次性机密）。
  const publicKeyMutation = useMutation({
    mutationFn: (item: MerchantItem) => merchantApi.publicKey(item.id),
    onSuccess: (result, item) => {
      setSecret({
        title: '平台公钥',
        merchantNo: item.merchantNo,
        protocol: 2,
        publicKey: result.publicKey,
      })
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '获取公钥失败'),
  })

  const updateMutation = useMutation({
    mutationFn: (params: { item: MerchantItem; enabled?: boolean }) =>
      merchantApi.update(params.item.id, {
        name: editName.trim() || params.item.name,
        enabled: params.enabled ?? params.item.enabled,
        closeMinutes: Number(editClose) || 0,
        note: editNote.trim(),
        // 空串不传：避免把「没填」当成「清空公钥」，那会让 V2 商户直接验不了签。
        peerPublicKey: editPeerKey.trim() ? editPeerKey.trim() : undefined,
      }),
    onSuccess: () => {
      toast.success('商户已更新')
      setEditTarget(null)
      invalidate()
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '更新失败'),
  })

  const toggleEnabledMutation = useMutation({
    mutationFn: (item: MerchantItem) =>
      merchantApi.update(item.id, {
        name: item.name,
        enabled: !item.enabled,
        closeMinutes: item.closeMinutes,
        note: item.note,
      }),
    onSuccess: () => {
      toast.success('状态已更新')
      invalidate()
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '状态切换失败'),
  })

  const rotateMutation = useMutation({
    mutationFn: (params: { id: number; protocol: 1 | 2 }) =>
      merchantApi.rotateKey(params.id, params.protocol),
    onSuccess: (result: MerchantRotateResult, params) => {
      const target = rotateTarget
      toast.success('密钥已轮换')
      setRotateTarget(null)
      invalidate()
      setSecret({
        title: '密钥已轮换 — 请配置到商户端',
        merchantNo: target?.merchantNo ?? '',
        protocol: result.protocol ?? params.protocol,
        secret: result.secret,
        publicKey: result.publicKey,
        hint: result.hint,
      })
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '轮换失败'),
  })

  const openEdit = (item: MerchantItem) => {
    setEditTarget(item)
    setEditName(item.name)
    setEditClose(String(item.closeMinutes))
    setEditNote(item.note)
    setEditPeerKey('')
  }

  const openRotate = (item: MerchantItem) => {
    setRotateTarget(item)
    // 已开通 V2 才默认 V2，否则 V1——避免给未接入的商户轮换出一把用不上的密钥。
    setRotateProtocol(item.v2Enabled ? 2 : 1)
  }

  return (
    <div className="space-y-6">
      {/* 顶部操作区 */}
      <div className="flex items-center justify-between bg-card/60 border border-border/60 p-4 rounded-3xl backdrop-blur-xs">
        <div className="flex items-center gap-2">
          <div className="p-2 rounded-2xl bg-indigo-500/10 text-indigo-600">
            <Store className="size-4" />
          </div>
          <div>
            <div className="text-sm font-semibold">EPay 商户</div>
            <div className="text-xs text-muted-foreground">
              共 {data?.total ?? 0} 个商户 · 密钥明文只在创建/轮换时展示一次
            </div>
          </div>
        </div>

        <Button size="sm" className="gap-1.5 rounded-2xl" onClick={() => setCreateOpen(true)}>
          <Plus className="size-3.5" />
          新建商户
        </Button>
      </div>

      {/* 商户列表 */}
      <Card className="p-6">
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>商户号</TableHead>
                <TableHead>名称 / 备注</TableHead>
                <TableHead>有效期</TableHead>
                <TableHead>密钥</TableHead>
                <TableHead>状态</TableHead>
                <TableHead className="text-right">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {isLoading ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-10 text-muted-foreground text-xs">
                    数据加载中...
                  </TableCell>
                </TableRow>
              ) : data?.items && data.items.length > 0 ? (
                data.items.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell>
                      <div className="flex items-center gap-1">
                        <span className="font-mono text-xs font-semibold">{item.merchantNo}</span>
                        <CopyButton text={item.merchantNo} label="商户号" />
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="text-xs font-medium">{item.name}</div>
                      {item.note && (
                        <div className="text-[11px] text-muted-foreground max-w-[180px] truncate">
                          {item.note}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground whitespace-nowrap">
                      {item.closeMinutes > 0 ? `${item.closeMinutes} 分钟` : '跟随全局'}
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-col gap-1">
                        {item.v1Enabled ? (
                          <span className="inline-flex items-center gap-1 text-[11px] text-emerald-600">
                            <ShieldCheck className="size-3" />
                            V1 ···{item.v1Hint || '----'}
                          </span>
                        ) : (
                          <span className="text-[11px] text-muted-foreground">V1 未启用</span>
                        )}
                        {item.v2Enabled && (
                          <span className="text-[11px] text-blue-600">V2 ···{item.v2Hint || '----'}</span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Switch
                        checked={item.enabled}
                        onCheckedChange={() => toggleEnabledMutation.mutate(item)}
                        disabled={toggleEnabledMutation.isPending}
                      />
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 px-2 text-xs"
                          onClick={() => openEdit(item)}
                        >
                          <Pencil className="size-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 px-2 text-xs"
                          onClick={() => openRotate(item)}
                        >
                          <KeyRound className="size-3.5" />
                        </Button>
                        {item.v2Enabled && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 px-2 text-xs"
                            onClick={() => publicKeyMutation.mutate(item)}
                            disabled={publicKeyMutation.isPending}
                            title="查看平台公钥"
                          >
                            <ShieldCheck className="size-3.5" />
                          </Button>
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 px-2 text-xs"
                          onClick={() => void openInfo(item)}
                          title="接入信息（交接给接入方）"
                        >
                          <Plug className="size-3.5" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              ) : (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-12 text-muted-foreground text-xs">
                    还没有商户。点击右上角「新建商户」创建第一个 EPay 接入方。
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      {/* 创建商户 */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>新建 EPay 商户</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">商户名称 *</label>
              <Input
                placeholder="例如：独角数卡"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">协议版本</label>
              <select
                className="w-full h-9 rounded-xl border border-border bg-background px-3 text-xs"
                value={createProtocol}
                onChange={(e) => setCreateProtocol(Number(e.target.value) === 2 ? 2 : 1)}
              >
                <option value={1}>EPay V1（共享密钥，MD5）</option>
                <option value={2}>EPay V2（RSA 双向签名）</option>
              </select>
            </div>
            {createProtocol === 2 && (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">
                  商户公钥（PKIX PEM，必填）
                </label>
                <textarea
                  value={createPeerKey}
                  onChange={(e) => setCreatePeerKey(e.target.value)}
                  rows={6}
                  placeholder={'-----BEGIN PUBLIC KEY-----\n...\n-----END PUBLIC KEY-----'}
                  className="w-full rounded-xl border border-border bg-muted/40 p-3 font-mono text-[10px] leading-relaxed"
                />
                <p className="text-[11px] text-muted-foreground">
                  V2 是双向签名：这把公钥用来验商户发来的请求。至少要 2048 位 RSA，
                  由商户用自己的工具生成，私钥不要给我们。
                </p>
              </div>
            )}
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">
                订单有效期（分钟，0 = 跟随系统全局）
              </label>
              <Input
                type="number"
                min={0}
                value={createClose}
                onChange={(e) => setCreateClose(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">备注</label>
              <Input
                placeholder="选填，便于运营区分"
                value={createNote}
                onChange={(e) => setCreateNote(e.target.value)}
              />
            </div>
            <p className="text-[11px] text-muted-foreground leading-relaxed">
              {createProtocol === 2 ? (
                <>
                  创建后会生成平台 RSA 密钥对：<strong>平台公钥在下一步显示</strong>，
                  交给商户配置即可（可反复导出，不是一次性机密）。
                </>
              ) : (
                <>
                  创建后会自动下发一把 V1 共享密钥，<strong>明文只在下一步显示一次</strong>，
                  请当场复制到商户后台。
                </>
              )}
            </p>
            <div className="flex justify-end gap-2 pt-2">
              <Button variant="outline" onClick={() => setCreateOpen(false)}>
                取消
              </Button>
              <Button
                onClick={() => createMutation.mutate()}
                disabled={
                  !createName.trim() ||
                  (createProtocol === 2 && !createPeerKey.trim()) ||
                  createMutation.isPending
                }
              >
                {createProtocol === 2 ? '创建并生成平台密钥' : '创建并生成密钥'}
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* 编辑商户 */}
      <Dialog open={!!editTarget} onOpenChange={(open) => !open && setEditTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>编辑商户 {editTarget?.merchantNo}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">商户名称</label>
              <Input value={editName} onChange={(e) => setEditName(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">
                订单有效期（分钟，0 = 跟随全局）
              </label>
              <Input
                type="number"
                min={0}
                value={editClose}
                onChange={(e) => setEditClose(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">备注</label>
              <Input value={editNote} onChange={(e) => setEditNote(e.target.value)} />
            </div>
            {editTarget?.v2Enabled && (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">
                  商户公钥（PKIX PEM，留空 = 不修改）
                </label>
                <textarea
                  value={editPeerKey}
                  onChange={(e) => setEditPeerKey(e.target.value)}
                  rows={5}
                  placeholder={'商户重新生成密钥对后，把新公钥贴在这里；不改就留空'}
                  className="w-full rounded-xl border border-border bg-muted/40 p-3 font-mono text-[10px] leading-relaxed"
                />
                <p className="text-[11px] text-muted-foreground">
                  只替换当前代商户公钥，不会轮换平台密钥；旧公钥立刻失效，商户必须先换好配置再保存。
                </p>
              </div>
            )}
            <div className="flex justify-end gap-2 pt-2">
              <Button variant="outline" onClick={() => setEditTarget(null)}>
                取消
              </Button>
              <Button
                onClick={() =>
                  editTarget && updateMutation.mutate({ item: editTarget, enabled: editTarget.enabled })
                }
                disabled={updateMutation.isPending}
              >
                保存
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* 轮换密钥 */}
      <Dialog open={!!rotateTarget} onOpenChange={(open) => !open && setRotateTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>轮换密钥 · {rotateTarget?.merchantNo}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="flex items-start gap-2 rounded-2xl bg-amber-500/10 border border-amber-500/20 p-3">
              <AlertTriangle className="size-4 text-amber-600 shrink-0 mt-0.5" />
              <p className="text-[11px] text-amber-700 leading-relaxed">
                轮换会立即生成新密钥。旧密钥仍可验证历史请求（按代次保留），
                但商户端要尽快替换，否则新发起的请求会签名失败。
              </p>
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">协议版本</label>
              <select
                className="w-full h-9 rounded-xl border border-border bg-background px-3 text-xs"
                value={rotateProtocol}
                onChange={(e) => setRotateProtocol(Number(e.target.value) === 2 ? 2 : 1)}
              >
                {/* 只列已开通的协议：给 V2-only 商户一个 V1 选项，点了必然报「未开通 V1」。 */}
                {rotateTarget?.v1Enabled && <option value={1}>EPay V1（共享密钥，MD5）</option>}
                {rotateTarget?.v2Enabled && <option value={2}>EPay V2（RSA 平台公钥）</option>}
              </select>
              {rotateProtocol === 2 && !rotateTarget?.v2Enabled && (
                <p className="text-[11px] text-amber-600">
                  该商户未开通 V2，轮换会被拒绝。请先在创建时选择 V2 并录入商户公钥。
                </p>
              )}
            </div>
            <div className="flex justify-end gap-2 pt-2">
              <Button variant="outline" onClick={() => setRotateTarget(null)}>
                取消
              </Button>
              <Button
                variant="destructive"
                onClick={() =>
                  rotateTarget &&
                  rotateMutation.mutate({ id: rotateTarget.id, protocol: rotateProtocol })
                }
                disabled={rotateMutation.isPending}
              >
                确认轮换
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* 一次性密钥 / 公钥展示 */}
      <Dialog open={!!secret} onOpenChange={(open) => !open && setSecret(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{secret?.title}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="text-xs text-muted-foreground">
              商户号 <span className="font-mono text-foreground">{secret?.merchantNo}</span>
              <span className="mx-2">·</span>
              协议 <span className="text-foreground">{protocolLabel(secret?.protocol ?? 0)}</span>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">
                接口地址（接入方后台的「易支付接口地址」）
              </label>
              <div className="flex items-center gap-2">
                <Input readOnly value={`${gatewayBase}/`} className="font-mono text-xs" />
                <CopyButton text={`${gatewayBase}/`} label="接口地址" />
              </div>
            </div>

            {secret?.secret && (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">
                  共享密钥（商户后台的「商户密钥」）
                </label>
                <div className="flex items-center gap-2">
                  <Input readOnly value={secret.secret} className="font-mono text-xs" />
                  <CopyButton text={secret.secret} label="密钥" />
                </div>
              </div>
            )}

            {secret?.publicKey && (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">平台公钥（PEM）</label>
                <textarea
                  readOnly
                  value={secret.publicKey}
                  rows={8}
                  className="w-full rounded-xl border border-border bg-muted/40 p-3 font-mono text-[10px] leading-relaxed"
                />
              </div>
            )}

            <div className="flex items-start gap-2 rounded-2xl bg-destructive/10 border border-destructive/20 p-3">
              <AlertTriangle className="size-4 text-destructive shrink-0 mt-0.5" />
              <p className="text-[11px] text-destructive leading-relaxed">
                关闭后将<strong>无法再次查看</strong>明文。丢失只能重新轮换，
                而轮换会让商户端旧配置立刻失效。
              </p>
            </div>

            <div className="flex justify-end">
              <Button onClick={() => setSecret(null)}>我已保存，关闭</Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      {/* 接入信息：把「接口地址 + 商户号 + 协议 + 公钥」凑成一屏，交接给接入方不用来回翻页面 */}
      <Dialog open={!!infoTarget} onOpenChange={(open) => !open && setInfoTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>接入信息 · {infoTarget?.merchantNo}</DialogTitle>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">
                接口地址（接入方后台的「易支付接口地址」）
              </label>
              <div className="flex items-center gap-2">
                <Input
                  value={gatewayBase}
                  onChange={(e) => updateGatewayBase(e.target.value.trim())}
                  className="font-mono text-xs"
                />
                <CopyButton text={`${gatewayBase}/`} label="接口地址" />
              </div>
              <p className="text-[11px] text-muted-foreground">
                默认取当前访问地址。管理台若经内网 IP / 反代访问，请改成接入方实际能访问的公网域名。
              </p>
            </div>

            <div className="space-y-1.5">
              <label className="text-xs font-medium text-muted-foreground">商户ID（pid）</label>
              <div className="flex items-center gap-2">
                <Input readOnly value={infoTarget?.merchantNo ?? ''} className="font-mono text-xs" />
                <CopyButton text={infoTarget?.merchantNo ?? ''} label="商户号" />
              </div>
              <p className="text-[11px] text-muted-foreground">
                下单参数 <code>pid</code> 填这一串。它是「M + 13 位随机字符」，不是纯数字，按原样传即可。
              </p>
            </div>

            <div className="text-xs text-muted-foreground">
              协议 <span className="text-foreground">{protocolLabel(infoTarget?.v2Enabled ? 2 : 1)}</span>
              {infoTarget?.v1Enabled && <span className="mx-2">·</span>}
              {infoTarget?.v1Enabled && <span className="text-foreground">V1 已开通</span>}
              {infoTarget?.v2Enabled && <span className="mx-2">·</span>}
              {infoTarget?.v2Enabled && <span className="text-foreground">V2 已开通</span>}
            </div>

            {infoTarget?.v2Enabled && (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-muted-foreground">
                  平台公钥（验证网关响应与回调签名，可反复导出）
                </label>
                <textarea
                  readOnly
                  value={infoPublicKey || '加载中...'}
                  rows={7}
                  className="w-full rounded-xl border border-border bg-muted/40 p-3 font-mono text-[10px] leading-relaxed"
                />
              </div>
            )}

            {infoTarget?.v1Enabled && (
              <div className="flex items-start gap-2 rounded-2xl bg-amber-500/10 border border-amber-500/20 p-3">
                <KeyRound className="size-4 text-amber-600 shrink-0 mt-0.5" />
                <p className="text-[11px] leading-relaxed text-foreground">
                  V1 共享密钥只在创建 / 轮换时展示一次，服务端不保存明文。
                  交接时拿不到就点列表里的钥匙图标重新轮换（旧配置会立即失效）。
                </p>
              </div>
            )}

            <div className="flex justify-end gap-2">
              <CopyButton
                text={infoTarget ? buildAccessText(infoTarget, gatewayBase, infoPublicKey) : ''}
                label="接入信息"
              />
              <Button
                variant="outline"
                onClick={() => {
                  const target = infoTarget
                  setInfoTarget(null)
                  if (target) openRotate(target)
                }}
              >
                轮换密钥
              </Button>
              <Button onClick={() => setInfoTarget(null)}>关闭</Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}
