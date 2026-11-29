import React, { useEffect, useState } from 'react'
import type { MerchantItem } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { CopyButton } from '@/components/common/copy-button'
import { AlertTriangle, KeyRound, PlusCircle, ShieldCheck } from 'lucide-react'
import {
  buildAccessText,
  buildSecretText,
  closeMinutesLabel,
  normalizeGatewayBase,
  parseCloseMinutes,
  protocolLabel,
  validateMerchantDraft,
} from './helpers'
import type { SecretPayload } from './helpers'

const selectClass = 'w-full h-9 rounded-xl border border-border bg-background px-3 text-xs'
const textareaClass =
  'w-full rounded-xl border border-border bg-muted/40 p-3 font-mono text-[10px] leading-relaxed'
const hintClass = 'text-[11px] text-muted-foreground leading-relaxed'
const labelClass = 'text-xs font-medium text-muted-foreground'

export interface CreateMerchantInput {
  name: string
  note: string
  closeMinutes: number
  protocol: 1 | 2
  peerPublicKey?: string
}

/** 新建商户：协议在创建时选定；V2 需要接入方先提供公钥。 */
export const CreateMerchantDialog: React.FC<{
  open: boolean
  pending: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (input: CreateMerchantInput) => void
}> = ({ open, pending, onOpenChange, onSubmit }) => {
  const [name, setName] = useState('')
  const [close, setClose] = useState('30')
  const [note, setNote] = useState('')
  const [protocol, setProtocol] = useState<1 | 2>(1)
  const [peerKey, setPeerKey] = useState('')
  const [error, setError] = useState<string | null>(null)

  // 每次打开都从空白开始：上一次的失败草稿不应该被带进下一个商户。
  useEffect(() => {
    if (!open) return
    setName('')
    setClose('30')
    setNote('')
    setProtocol(1)
    setPeerKey('')
    setError(null)
  }, [open])

  const submit = () => {
    const draft = { name, note, closeMinutes: parseCloseMinutes(close) }
    const validation = validateMerchantDraft(draft)
    if (validation) {
      setError(validation)
      return
    }
    if (protocol === 2 && !peerKey.trim()) {
      setError('V2 必须填写商户公钥：它是双向签名的验签侧凭据')
      return
    }
    setError(null)
    onSubmit({
      ...draft,
      protocol,
      peerPublicKey: protocol === 2 ? peerKey.trim() : undefined,
    })
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>新建 EPay 商户</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="space-y-1.5">
            <label className={labelClass}>商户名称 *</label>
            <Input placeholder="例如：独角数卡" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <label className={labelClass}>协议版本</label>
            <select
              className={selectClass}
              value={protocol}
              onChange={(e) => setProtocol(Number(e.target.value) === 2 ? 2 : 1)}
            >
              <option value={1}>EPay V1（共享密钥，MD5）</option>
              <option value={2}>EPay V2（RSA 双向签名）</option>
            </select>
            <p className={hintClass}>
              两者都只是协议版本，不影响收款链路；还没拿到商户公钥就先开 V1，之后可在原商户上追加 V2。
            </p>
          </div>
          {protocol === 2 && (
            <div className="space-y-1.5">
              <label className={labelClass}>商户公钥（PKIX PEM，必填）</label>
              <textarea
                value={peerKey}
                onChange={(e) => setPeerKey(e.target.value)}
                rows={6}
                placeholder={'-----BEGIN PUBLIC KEY-----\n...\n-----END PUBLIC KEY-----'}
                className={textareaClass}
              />
              <p className={hintClass}>
                V2 是双向签名：这把公钥用来验商户发来的请求。至少 2048 位 RSA，由商户自己生成，私钥不要给我们。
              </p>
            </div>
          )}
          <div className="space-y-1.5">
            <label className={labelClass}>订单有效期（分钟，0 = 跟随系统全局）</label>
            <Input type="number" min={0} max={1440} value={close} onChange={(e) => setClose(e.target.value)} />
            <p className={hintClass}>
              接入方到账慢于关单窗口时，会出现「钱到了、单已关」；EPay 商户建议不小于实际结算时长。
            </p>
          </div>
          <div className="space-y-1.5">
            <label className={labelClass}>备注</label>
            <Input placeholder="选填，便于运营区分" value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          {error && (
            <p className="rounded-xl bg-destructive/10 px-3 py-2 text-[11px] text-destructive">{error}</p>
          )}
          <p className={hintClass}>
            {protocol === 2
              ? '创建后会生成平台 RSA 密钥对，平台公钥在下一步显示（可反复导出，不是一次性机密）。'
              : '创建后会自动下发一把 V1 共享密钥，明文只在下一步显示一次，请当场复制到商户后台。'}
          </p>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              取消
            </Button>
            <Button onClick={submit} disabled={pending}>
              {protocol === 2 ? '创建并生成平台密钥' : '创建并生成密钥'}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

export interface EditMerchantInput {
  name: string
  note: string
  closeMinutes: number
  peerPublicKey?: string
}

/** 编辑商户：名称/有效期/备注；V2 商户可同时替换商户公钥（留空 = 不改）。 */
export const EditMerchantDialog: React.FC<{
  merchant: MerchantItem | null
  pending: boolean
  onClose: () => void
  onSave: (merchant: MerchantItem, input: EditMerchantInput) => void
}> = ({ merchant, pending, onClose, onSave }) => {
  const [name, setName] = useState('')
  const [close, setClose] = useState('0')
  const [note, setNote] = useState('')
  const [peerKey, setPeerKey] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!merchant) return
    setName(merchant.name)
    setClose(String(merchant.closeMinutes))
    setNote(merchant.note)
    setPeerKey('')
    setError(null)
  }, [merchant])

  const submit = () => {
    if (!merchant) return
    const draft = { name, note, closeMinutes: parseCloseMinutes(close) }
    const validation = validateMerchantDraft(draft)
    if (validation) {
      setError(validation)
      return
    }
    setError(null)
    onSave(merchant, {
      ...draft,
      peerPublicKey: peerKey.trim() ? peerKey.trim() : undefined,
    })
  }

  return (
    <Dialog open={!!merchant} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>编辑商户 {merchant?.merchantNo}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="space-y-1.5">
            <label className={labelClass}>商户名称</label>
            <Input value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <label className={labelClass}>订单有效期（分钟，0 = 跟随全局）</label>
            <Input type="number" min={0} max={1440} value={close} onChange={(e) => setClose(e.target.value)} />
            <p className={hintClass}>当前：{closeMinutesLabel(merchant?.closeMinutes ?? 0)}</p>
          </div>
          <div className="space-y-1.5">
            <label className={labelClass}>备注</label>
            <Input value={note} onChange={(e) => setNote(e.target.value)} />
          </div>
          {merchant?.v2Enabled && (
            <div className="space-y-1.5">
              <label className={labelClass}>商户公钥（PKIX PEM，留空 = 不修改）</label>
              <textarea
                value={peerKey}
                onChange={(e) => setPeerKey(e.target.value)}
                rows={5}
                placeholder="商户重新生成密钥对后，把新公钥贴在这里；不改就留空"
                className={textareaClass}
              />
              <p className={hintClass}>
                只替换商户公钥，不轮换平台密钥。保存后旧公钥立即失效，商户必须先换好配置再保存。
              </p>
            </div>
          )}
          {error && (
            <p className="rounded-xl bg-destructive/10 px-3 py-2 text-[11px] text-destructive">{error}</p>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button onClick={submit} disabled={pending}>
              保存
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** 轮换密钥：必须先输入商户号确认，避免把唯一一次密钥变更误触出去。 */
export const RotateKeyDialog: React.FC<{
  merchant: MerchantItem | null
  pending: boolean
  onClose: () => void
  onConfirm: (merchant: MerchantItem, protocol: 1 | 2) => void
}> = ({ merchant, pending, onClose, onConfirm }) => {
  const available: Array<1 | 2> = []
  if (merchant?.v1Enabled) available.push(1)
  if (merchant?.v2Enabled) available.push(2)
  const [protocol, setProtocol] = useState<1 | 2>(1)
  const [confirmText, setConfirmText] = useState('')

  useEffect(() => {
    if (!merchant) return
    setProtocol(merchant.v2Enabled ? 2 : 1)
    setConfirmText('')
  }, [merchant])

  const confirmed = !!merchant && confirmText.trim() === merchant.merchantNo

  return (
    <Dialog open={!!merchant} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>轮换密钥 · {merchant?.merchantNo}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="flex items-start gap-2 rounded-2xl bg-amber-500/10 border border-amber-500/20 p-3">
            <AlertTriangle className="size-4 text-amber-600 shrink-0 mt-0.5" />
            <p className="text-[11px] text-amber-700 leading-relaxed">
              轮换会立即生成新密钥。旧密钥只保留一代用于验证历史请求，商户端必须尽快替换，
              否则新发起的请求会签名失败。
            </p>
          </div>
          {available.length === 0 ? (
            <p className="text-xs text-muted-foreground">该商户没有任何已开通协议，无法轮换。</p>
          ) : (
            <>
              <div className="space-y-1.5">
                <label className={labelClass}>协议版本</label>
                <select
                  className={selectClass}
                  value={protocol}
                  onChange={(e) => setProtocol(Number(e.target.value) === 2 ? 2 : 1)}
                >
                  {available.map((value) => (
                    <option key={value} value={value}>
                      {protocolLabel(value)}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1.5">
                <label className={labelClass}>
                  输入商户号 <span className="font-mono">{merchant?.merchantNo}</span> 以确认
                </label>
                <Input
                  value={confirmText}
                  onChange={(e) => setConfirmText(e.target.value)}
                  placeholder={merchant?.merchantNo}
                  className="font-mono text-xs"
                />
              </div>
            </>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button
              variant="destructive"
              disabled={pending || !confirmed || available.length === 0}
              onClick={() => merchant && onConfirm(merchant, protocol)}
            >
              确认轮换
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** 追加开通另一个协议：不换 pid，避免接入方对账主键改变。 */
export const EnableProtocolDialog: React.FC<{
  merchant: MerchantItem | null
  pending: boolean
  onClose: () => void
  onConfirm: (merchant: MerchantItem, protocol: 1 | 2, peerPublicKey?: string) => void
}> = ({ merchant, pending, onClose, onConfirm }) => {
  const missing: Array<1 | 2> = []
  if (merchant && !merchant.v1Enabled) missing.push(1)
  if (merchant && !merchant.v2Enabled) missing.push(2)
  const [protocol, setProtocol] = useState<1 | 2>(1)
  const [peerKey, setPeerKey] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!merchant) return
    setProtocol(merchant.v1Enabled ? 2 : 1)
    setPeerKey('')
    setError(null)
  }, [merchant])

  const submit = () => {
    if (!merchant) return
    if (protocol === 2 && !peerKey.trim()) {
      setError('V2 必须填写商户公钥')
      return
    }
    setError(null)
    onConfirm(merchant, protocol, protocol === 2 ? peerKey.trim() : undefined)
  }

  return (
    <Dialog open={!!merchant} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>开通协议 · {merchant?.merchantNo}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <p className={hintClass}>
            在现有商户号上追加开通，不改变 pid 与对账主键；已开通的协议与密钥保持不动。
          </p>
          {missing.length === 0 ? (
            <p className="text-xs text-muted-foreground">V1 与 V2 均已开通，无需追加。</p>
          ) : (
            <>
              <div className="space-y-1.5">
                <label className={labelClass}>要开通的协议</label>
                <select
                  className={selectClass}
                  value={protocol}
                  onChange={(e) => setProtocol(Number(e.target.value) === 2 ? 2 : 1)}
                >
                  {missing.map((value) => (
                    <option key={value} value={value}>
                      {value === 1 ? 'EPay V1（共享密钥，MD5）' : 'EPay V2（RSA 双向签名）'}
                    </option>
                  ))}
                </select>
              </div>
              {protocol === 2 && (
                <div className="space-y-1.5">
                  <label className={labelClass}>商户公钥（PKIX PEM，必填）</label>
                  <textarea
                    value={peerKey}
                    onChange={(e) => setPeerKey(e.target.value)}
                    rows={6}
                    placeholder={'-----BEGIN PUBLIC KEY-----\n...\n-----END PUBLIC KEY-----'}
                    className={textareaClass}
                  />
                  <p className={hintClass}>
                    开通后生成平台密钥对，平台公钥交给商户配置；商户公钥用于验证它发来的签名。
                  </p>
                </div>
              )}
              {protocol === 1 && (
                <p className={hintClass}>开通后生成新的 V1 共享密钥，明文只在结果里显示一次。</p>
              )}
            </>
          )}
          {error && (
            <p className="rounded-xl bg-destructive/10 px-3 py-2 text-[11px] text-destructive">{error}</p>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button onClick={submit} disabled={pending || missing.length === 0}>
              确认开通
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/**
 * 一次性密钥/公钥展示。
 *
 * 这个弹窗刻意禁止点遮罩、按 ESC、点右上角关闭：密钥只下发一次，
 * 误关就等于丢失，只能轮换并打断商户的线上配置。关闭必须点明确的按钮。
 */
export const SecretDialog: React.FC<{
  payload: SecretPayload | null
  gatewayBase: string
  onClose: () => void
}> = ({ payload, gatewayBase, onClose }) => {
  const base = normalizeGatewayBase(gatewayBase)
  return (
    <Dialog open={!!payload} onOpenChange={() => undefined}>
      <DialogContent
        hideClose
        onPointerDownOutside={(event) => event.preventDefault()}
        onEscapeKeyDown={(event) => event.preventDefault()}
        onInteractOutside={(event) => event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle>{payload?.title}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="text-xs text-muted-foreground">
            商户号 <span className="font-mono text-foreground">{payload?.merchantNo}</span>
            <span className="mx-2">·</span>
            协议 <span className="text-foreground">{protocolLabel(payload?.protocol ?? 0)}</span>
          </div>

          <div className="space-y-1.5">
            <label className={labelClass}>接口地址（接入方后台的「易支付接口地址」）</label>
            <div className="flex items-center gap-2">
              <Input readOnly value={`${base}/`} className="font-mono text-xs" />
              <CopyButton text={`${base}/`} label="接口地址" />
            </div>
          </div>

          {payload?.secret && (
            <div className="space-y-1.5">
              <label className={labelClass}>共享密钥（商户后台的「商户密钥」）</label>
              <div className="flex items-center gap-2">
                <Input readOnly value={payload.secret} className="font-mono text-xs" />
                <CopyButton text={payload.secret} label="密钥" />
              </div>
            </div>
          )}

          {payload?.publicKey && (
            <div className="space-y-1.5">
              <label className={labelClass}>平台公钥（PEM，可反复导出）</label>
              <textarea readOnly value={payload.publicKey} rows={8} className={textareaClass} />
              <div className="flex justify-end">
                <CopyButton text={payload.publicKey} label="平台公钥" />
              </div>
            </div>
          )}

          <div className="flex items-start gap-2 rounded-2xl bg-destructive/10 border border-destructive/20 p-3">
            <AlertTriangle className="size-4 text-destructive shrink-0 mt-0.5" />
            <p className="text-[11px] text-destructive leading-relaxed">
              关闭后将<strong>无法再次查看</strong>明文。丢失只能重新轮换，而轮换会让商户端旧配置立刻失效。
            </p>
          </div>

          <div className="flex justify-end gap-2">
            {payload && (
              <CopyButton text={buildSecretText(payload, base)} label="整段接入信息" />
            )}
            <Button onClick={onClose}>我已保存，关闭</Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** 接入信息：把「接口地址 + 商户号 + 协议 + 公钥」凑成一屏，交接给接入方不用来回翻页面。 */
export const AccessInfoDialog: React.FC<{
  merchant: MerchantItem | null
  gatewayBase: string
  publicKey: string
  publicKeyLoading: boolean
  canEnableProtocol: boolean
  onGatewayBaseChange: (value: string) => void
  onClose: () => void
  onRotate: () => void
  onEnableProtocol: () => void
}> = ({
  merchant,
  gatewayBase,
  publicKey,
  publicKeyLoading,
  canEnableProtocol,
  onGatewayBaseChange,
  onClose,
  onRotate,
  onEnableProtocol,
}) => {
  const base = normalizeGatewayBase(gatewayBase)
  return (
    <Dialog open={!!merchant} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>接入信息 · {merchant?.merchantNo}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <div className="space-y-1.5">
            <label className={labelClass}>接口地址（接入方后台的「易支付接口地址」）</label>
            <div className="flex items-center gap-2">
              <Input
                value={gatewayBase}
                onChange={(e) => onGatewayBaseChange(e.target.value)}
                onBlur={() => onGatewayBaseChange(base)}
                className="font-mono text-xs"
              />
              <CopyButton text={`${base}/`} label="接口地址" />
            </div>
            <p className={hintClass}>
              默认取当前访问地址。管理台若经内网 IP / 反代访问，请改成接入方实际能访问的公网域名。
            </p>
          </div>

          <div className="space-y-1.5">
            <label className={labelClass}>商户ID（pid）</label>
            <div className="flex items-center gap-2">
              <Input readOnly value={merchant?.merchantNo ?? ''} className="font-mono text-xs" />
              <CopyButton text={merchant?.merchantNo ?? ''} label="商户号" />
            </div>
            <p className={hintClass}>
              下单参数 <code>pid</code> 填这一串。它是「M + 13 位随机字符」，不是纯数字，按原样传即可。
            </p>
          </div>

          <div className="grid gap-2 text-xs text-muted-foreground sm:grid-cols-2">
            <div className="rounded-xl border border-border/60 bg-muted/30 px-3 py-2">
              <div className="text-[11px]">下单</div>
              <div className="font-mono text-[11px] text-foreground">POST /mapi.php · GET /submit.php</div>
            </div>
            <div className="rounded-xl border border-border/60 bg-muted/30 px-3 py-2">
              <div className="text-[11px]">查单</div>
              <div className="font-mono text-[11px] text-foreground">GET /api.php?act=order</div>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-1 text-emerald-700">
              <ShieldCheck className="size-3" />
              V1 {merchant?.v1Enabled ? '已开通' : '未开通'}
              {merchant?.v1Enabled && merchant.v1Hint ? ` ···${merchant.v1Hint}` : ''}
            </span>
            <span className="inline-flex items-center gap-1 rounded-full bg-blue-500/10 px-2 py-1 text-blue-700">
              <KeyRound className="size-3" />
              V2 {merchant?.v2Enabled ? '已开通' : '未开通'}
              {merchant?.v2Enabled && merchant.v2Hint ? ` ···${merchant.v2Hint}` : ''}
            </span>
            {merchant && (
              <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-1 text-muted-foreground">
                订单有效期：{closeMinutesLabel(merchant.closeMinutes)}
              </span>
            )}
          </div>

          {merchant?.v2Enabled && (
            <div className="space-y-1.5">
              <label className={labelClass}>平台公钥（验证网关响应与回调签名，可反复导出）</label>
              <textarea
                readOnly
                value={publicKeyLoading ? '加载中...' : publicKey || '（获取失败：关闭本窗口后点列表里的盾牌图标重新导出）'}
                rows={7}
                className={textareaClass}
              />
              <div className="flex justify-end">
                <CopyButton text={publicKey} label="平台公钥" />
              </div>
            </div>
          )}

          {merchant?.v1Enabled && (
            <div className="flex items-start gap-2 rounded-2xl bg-amber-500/10 border border-amber-500/20 p-3">
              <KeyRound className="size-4 text-amber-600 shrink-0 mt-0.5" />
              <p className="text-[11px] leading-relaxed text-foreground">
                V1 共享密钥只在创建 / 轮换 / 开通时展示一次，服务端不保存明文。
                交接时拿不到就轮换（旧配置会立即失效）。
              </p>
            </div>
          )}

          <div className="flex flex-wrap justify-end gap-2">
            <CopyButton
              text={merchant ? buildAccessText(merchant, base, publicKey) : ''}
              label="接入信息"
            />
            {canEnableProtocol && (
              <Button variant="outline" onClick={onEnableProtocol}>
                <PlusCircle className="size-3.5 mr-1" />
                开通另一协议
              </Button>
            )}
            <Button variant="outline" onClick={onRotate}>
              轮换密钥
            </Button>
            <Button onClick={onClose}>关闭</Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** 启停确认：停用会立即阻断新下单，但不影响在途订单回调。 */
export const ToggleEnabledDialog: React.FC<{
  target: MerchantItem | null
  pending: boolean
  onClose: () => void
  onConfirm: (merchant: MerchantItem) => void
}> = ({ target, pending, onClose, onConfirm }) => {
  const disabling = !!target && target.enabled
  return (
    <Dialog open={!!target} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{disabling ? '停用商户' : '启用商户'} · {target?.merchantNo}</DialogTitle>
        </DialogHeader>
        <div className="space-y-4 py-2">
          <p className="text-xs leading-relaxed text-muted-foreground">
            {disabling ? (
              <>
                停用后该商户的<strong className="text-foreground">新下单会立即失败</strong>；
                已支付订单的回调仍会照常投递，不会把已收的钱变成不发货。
              </>
            ) : (
              <>
                启用后该商户恢复接单。请确认商户端配置仍有效（密钥未被轮换、公钥未更换）。
              </>
            )}
          </p>
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={onClose}>
              取消
            </Button>
            <Button
              variant={disabling ? 'destructive' : 'default'}
              disabled={pending}
              onClick={() => target && onConfirm(target)}
            >
              {disabling ? '确认停用' : '确认启用'}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
