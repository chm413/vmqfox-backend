import React, { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { merchantApi } from '@/api'
import type { MerchantItem } from '@/api'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableHeader, TableBody, TableHead, TableRow, TableCell } from '@/components/ui/table'
import { Switch } from '@/components/ui/switch'
import { CopyButton } from '@/components/common/copy-button'
import {
  AlertCircle,
  KeyRound,
  Pencil,
  Plus,
  PlusCircle,
  Plug,
  RefreshCw,
  Search,
  ShieldCheck,
  Store,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  closeMinutesLabel,
  loadGatewayBase,
  matchesMerchantQuery,
  normalizeGatewayBase,
  saveGatewayBase,
} from './helpers'
import type { SecretPayload } from './helpers'
import {
  AccessInfoDialog,
  CreateMerchantDialog,
  EditMerchantDialog,
  EnableProtocolDialog,
  RotateKeyDialog,
  SecretDialog,
  ToggleEnabledDialog,
} from './dialogs'
import type { CreateMerchantInput, EditMerchantInput } from './dialogs'

type StatusFilter = 'all' | 'enabled' | 'disabled'

export const MerchantsView: React.FC = () => {
  const queryClient = useQueryClient()
  const { data, isLoading, isError, error, refetch, isFetching } = useQuery({
    queryKey: ['merchants'],
    queryFn: () => merchantApi.list(),
  })

  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')

  const [createOpen, setCreateOpen] = useState(false)
  const [editTarget, setEditTarget] = useState<MerchantItem | null>(null)
  const [rotateTarget, setRotateTarget] = useState<MerchantItem | null>(null)
  const [enableTarget, setEnableTarget] = useState<MerchantItem | null>(null)
  const [toggleTarget, setToggleTarget] = useState<MerchantItem | null>(null)

  // 一次性密钥 / 公钥展示
  const [secret, setSecret] = useState<SecretPayload | null>(null)

  // 接入信息（交接给接入方用的汇总面板）
  const [infoTarget, setInfoTarget] = useState<MerchantItem | null>(null)
  /**
   * 公钥连商户 id 一起存：慢请求回来时用户可能已经切到别的商户，
   * 只存字符串会把 A 的公钥显示在 B 的面板上。
   */
  const [infoKey, setInfoKey] = useState<{ id: number; pem: string } | null>(null)
  const [infoKeyLoading, setInfoKeyLoading] = useState(false)

  const [gatewayBase, setGatewayBase] = useState<string>(loadGatewayBase)

  const updateGatewayBase = (value: string) => {
    setGatewayBase(value)
    saveGatewayBase(normalizeGatewayBase(value))
  }

  const items = useMemo(() => data?.items ?? [], [data])
  const enabledCount = useMemo(() => items.filter((item) => item.enabled).length, [items])
  const filtered = useMemo(
    () =>
      items.filter((item) => {
        if (statusFilter === 'enabled' && !item.enabled) return false
        if (statusFilter === 'disabled' && item.enabled) return false
        return matchesMerchantQuery(item, search)
      }),
    [items, search, statusFilter]
  )

  const infoPublicKey = infoKey && infoTarget && infoKey.id === infoTarget.id ? infoKey.pem : ''
  const canEnableProtocol =
    !!infoTarget && (!infoTarget.v1Enabled || !infoTarget.v2Enabled)

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['merchants'] })

  const openInfo = async (item: MerchantItem) => {
    setInfoTarget(item)
    setInfoKey(null)
    if (!item.v2Enabled) return
    setInfoKeyLoading(true)
    try {
      const result = await merchantApi.publicKey(item.id)
      setInfoKey({ id: item.id, pem: result.publicKey })
    } catch (err) {
      toast.error(err instanceof Error ? err.message : '获取平台公钥失败')
    } finally {
      setInfoKeyLoading(false)
    }
  }

  const createMutation = useMutation({
    mutationFn: (input: CreateMerchantInput) => merchantApi.create(input),
    onSuccess: (result, input) => {
      toast.success(`商户 ${result.merchantNo} 已创建`)
      setCreateOpen(false)
      invalidate()
      setSecret({
        title: input.protocol === 2 ? '商户已创建 — 请把平台公钥交给商户' : '商户已创建 — 请立即保存密钥',
        merchantNo: result.merchantNo,
        protocol: input.protocol,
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
    mutationFn: (params: { item: MerchantItem; input: EditMerchantInput }) =>
      merchantApi.update(params.item.id, {
        name: params.input.name,
        enabled: params.item.enabled,
        closeMinutes: params.input.closeMinutes,
        note: params.input.note,
        peerPublicKey: params.input.peerPublicKey,
      }),
    onSuccess: () => {
      toast.success('商户已更新')
      setEditTarget(null)
      invalidate()
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '更新失败'),
  })

  const toggleMutation = useMutation({
    mutationFn: (item: MerchantItem) =>
      merchantApi.update(item.id, {
        name: item.name,
        enabled: !item.enabled,
        closeMinutes: item.closeMinutes,
        note: item.note,
      }),
    onSuccess: (_result, item) => {
      toast.success(item.enabled ? '商户已停用' : '商户已启用')
      setToggleTarget(null)
      invalidate()
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '状态切换失败'),
  })

  const rotateMutation = useMutation({
    mutationFn: (params: { item: MerchantItem; protocol: 1 | 2 }) =>
      merchantApi.rotateKey(params.item.id, params.protocol),
    onSuccess: (result, params) => {
      toast.success('密钥已轮换')
      setRotateTarget(null)
      invalidate()
      setSecret({
        title: '密钥已轮换 — 请配置到商户端',
        merchantNo: params.item.merchantNo,
        protocol: result.protocol ?? params.protocol,
        secret: result.secret,
        publicKey: result.publicKey,
        hint: result.hint,
      })
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '轮换失败'),
  })

  const enableMutation = useMutation({
    mutationFn: (params: { item: MerchantItem; protocol: 1 | 2; peerPublicKey?: string }) =>
      merchantApi.enableProtocol(params.item.id, {
        protocol: params.protocol,
        peerPublicKey: params.peerPublicKey,
      }),
    onSuccess: (result, params) => {
      const label = params.protocol === 2 ? 'V2' : 'V1'
      toast.success(`${label} 已开通`)
      setEnableTarget(null)
      invalidate()
      setSecret({
        title: `${label} 已开通 — 请交接给商户`,
        merchantNo: result.merchantNo,
        protocol: result.protocol,
        secret: result.secret,
        publicKey: result.publicKey,
        hint: result.hint,
      })
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : '开通失败'),
  })

  return (
    <div className="space-y-6">
      {/* 顶部操作区 */}
      <div className="flex flex-wrap items-center justify-between gap-3 bg-card/60 border border-border/60 p-4 rounded-3xl backdrop-blur-xs">
        <div className="flex items-center gap-2">
          <div className="p-2 rounded-2xl bg-indigo-500/10 text-indigo-600">
            <Store className="size-4" />
          </div>
          <div>
            <div className="text-sm font-semibold">EPay 商户</div>
            <div className="text-xs text-muted-foreground">
              共 {items.length} 个 · 已启用 {enabledCount} · 已停用 {items.length - enabledCount}
              <span className="mx-2">·</span>
              密钥明文只在创建 / 轮换 / 开通时展示一次
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索商户号 / 名称 / 备注"
              className="h-9 w-56 rounded-xl pl-8 text-xs"
            />
          </div>
          <select
            className="h-9 rounded-xl border border-border bg-background px-3 text-xs"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value as StatusFilter)}
            aria-label="按状态筛选"
          >
            <option value="all">全部状态</option>
            <option value="enabled">仅已启用</option>
            <option value="disabled">仅已停用</option>
          </select>
          <Button
            variant="outline"
            size="sm"
            className="h-9 gap-1.5 rounded-xl"
            onClick={() => void refetch()}
            disabled={isFetching}
          >
            <RefreshCw className={`size-3.5 ${isFetching ? 'animate-spin' : ''}`} />
            刷新
          </Button>
          <Button size="sm" className="h-9 gap-1.5 rounded-xl" onClick={() => setCreateOpen(true)}>
            <Plus className="size-3.5" />
            新建商户
          </Button>
        </div>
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
                <TableHead>协议 / 密钥</TableHead>
                <TableHead>状态</TableHead>
                <TableHead className="text-right">操作</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {isError ? (
                <TableRow>
                  <TableCell colSpan={6} className="py-12">
                    <div className="flex flex-col items-center gap-2 text-center">
                      <AlertCircle className="size-5 text-destructive" />
                      <p className="text-xs text-muted-foreground">
                        商户列表加载失败：{error instanceof Error ? error.message : '未知错误'}
                      </p>
                      <Button variant="outline" size="sm" onClick={() => void refetch()}>
                        重试
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ) : isLoading ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-10 text-muted-foreground text-xs">
                    数据加载中...
                  </TableCell>
                </TableRow>
              ) : filtered.length > 0 ? (
                filtered.map((item) => (
                  <TableRow key={item.id} className={item.enabled ? undefined : 'opacity-60'}>
                    <TableCell>
                      <div className="flex items-center gap-1">
                        <span className="font-mono text-xs font-semibold">{item.merchantNo}</span>
                        <CopyButton text={item.merchantNo} label="商户号" />
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="text-xs font-medium">
                        {item.name}
                        {!item.enabled && (
                          <span className="ml-2 rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                            已停用
                          </span>
                        )}
                      </div>
                      {item.note && (
                        <div className="text-[11px] text-muted-foreground max-w-[180px] truncate">
                          {item.note}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground whitespace-nowrap">
                      {closeMinutesLabel(item.closeMinutes)}
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-col gap-1">
                        {item.v1Enabled ? (
                          <span className="inline-flex items-center gap-1 text-[11px] text-emerald-600">
                            <ShieldCheck className="size-3" />
                            V1 ···{item.v1Hint || '----'}
                          </span>
                        ) : (
                          <span className="text-[11px] text-muted-foreground">V1 未开通</span>
                        )}
                        {item.v2Enabled ? (
                          <span className="inline-flex items-center gap-1 text-[11px] text-blue-600">
                            <KeyRound className="size-3" />
                            V2 ···{item.v2Hint || '----'}
                          </span>
                        ) : (
                          <span className="text-[11px] text-muted-foreground">V2 未开通</span>
                        )}
                      </div>
                    </TableCell>
                    <TableCell>
                      <div className="flex items-center gap-2">
                        <Switch
                          checked={item.enabled}
                          onCheckedChange={() => setToggleTarget(item)}
                          disabled={toggleMutation.isPending}
                          aria-label={item.enabled ? '停用商户' : '启用商户'}
                        />
                        <span className="text-[11px] text-muted-foreground">
                          {item.enabled ? '启用' : '停用'}
                        </span>
                      </div>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 w-8 p-0"
                          title="编辑商户"
                          aria-label="编辑商户"
                          onClick={() => setEditTarget(item)}
                        >
                          <Pencil className="size-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 w-8 p-0"
                          title="轮换密钥"
                          aria-label="轮换密钥"
                          onClick={() => setRotateTarget(item)}
                        >
                          <KeyRound className="size-3.5" />
                        </Button>
                        {(!item.v1Enabled || !item.v2Enabled) && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 w-8 p-0"
                            title="开通另一协议"
                            aria-label="开通另一协议"
                            onClick={() => setEnableTarget(item)}
                          >
                            <PlusCircle className="size-3.5" />
                          </Button>
                        )}
                        {item.v2Enabled && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 w-8 p-0"
                            title="查看平台公钥"
                            aria-label="查看平台公钥"
                            onClick={() => publicKeyMutation.mutate(item)}
                            disabled={publicKeyMutation.isPending}
                          >
                            <ShieldCheck className="size-3.5" />
                          </Button>
                        )}
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-8 w-8 p-0"
                          title="接入信息（交接给接入方）"
                          aria-label="接入信息"
                          onClick={() => void openInfo(item)}
                        >
                          <Plug className="size-3.5" />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              ) : items.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-12 text-muted-foreground text-xs">
                    还没有商户。点击右上角「新建商户」创建第一个 EPay 接入方。
                  </TableCell>
                </TableRow>
              ) : (
                <TableRow>
                  <TableCell colSpan={6} className="text-center py-12 text-muted-foreground text-xs">
                    没有匹配的商户。调整搜索词或状态筛选后再试。
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <CreateMerchantDialog
        open={createOpen}
        pending={createMutation.isPending}
        onOpenChange={setCreateOpen}
        onSubmit={(input) => createMutation.mutate(input)}
      />
      <EditMerchantDialog
        merchant={editTarget}
        pending={updateMutation.isPending}
        onClose={() => setEditTarget(null)}
        onSave={(item, input) => updateMutation.mutate({ item, input })}
      />
      <RotateKeyDialog
        merchant={rotateTarget}
        pending={rotateMutation.isPending}
        onClose={() => setRotateTarget(null)}
        onConfirm={(item, protocol) => rotateMutation.mutate({ item, protocol })}
      />
      <EnableProtocolDialog
        merchant={enableTarget}
        pending={enableMutation.isPending}
        onClose={() => setEnableTarget(null)}
        onConfirm={(item, protocol, peerPublicKey) =>
          enableMutation.mutate({ item, protocol, peerPublicKey })
        }
      />
      <ToggleEnabledDialog
        target={toggleTarget}
        pending={toggleMutation.isPending}
        onClose={() => setToggleTarget(null)}
        onConfirm={(item) => toggleMutation.mutate(item)}
      />
      <SecretDialog payload={secret} gatewayBase={gatewayBase} onClose={() => setSecret(null)} />
      <AccessInfoDialog
        merchant={infoTarget}
        gatewayBase={gatewayBase}
        publicKey={infoPublicKey}
        publicKeyLoading={infoKeyLoading}
        canEnableProtocol={canEnableProtocol}
        onGatewayBaseChange={updateGatewayBase}
        onClose={() => setInfoTarget(null)}
        onRotate={() => {
          const target = infoTarget
          setInfoTarget(null)
          if (target) setRotateTarget(target)
        }}
        onEnableProtocol={() => {
          const target = infoTarget
          setInfoTarget(null)
          if (target) setEnableTarget(target)
        }}
      />
    </div>
  )
}
