import type { MerchantItem } from '@/api'

/**
 * 网关对外地址。接入方后台（独角数卡/彩虹等）第一个要填的就是「易支付接口地址」，
 * 填错了表现为「签名错误」或「返回非 JSON」，是最常见的对接事故。
 *
 * 默认取当前访问地址（管理台与网关同源）；但管理台经常是走内网 IP 或反代访问的，
 * 那时 origin 不是接入方能访问的公网域名，所以允许手工改并持久化。
 */
export const GATEWAY_BASE_STORAGE = 'vmq.gatewayBase'

export const loadGatewayBase = (): string => {
  try {
    const saved = localStorage.getItem(GATEWAY_BASE_STORAGE)
    if (saved) return saved
  } catch {
    // 隐私模式下 localStorage 会抛异常，退回 origin 即可。
  }
  return window.location.origin
}

export const saveGatewayBase = (value: string): void => {
  try {
    localStorage.setItem(GATEWAY_BASE_STORAGE, value)
  } catch {
    // 忽略：存不下不影响本次会话使用。
  }
}

/** 去掉尾部斜杠；清空后回落到当前 origin，避免拼出 `//mapi.php` 或空地址。 */
export const normalizeGatewayBase = (value: string): string => {
  const trimmed = value.trim().replace(/\/+$/, '')
  return trimmed || window.location.origin
}

export const closeMinutesLabel = (closeMinutes: number): string =>
  closeMinutes > 0 ? `${closeMinutes} 分钟` : '跟随全局'

export const protocolLabel = (protocol?: number): string => {
  if (protocol === 1) return 'EPay V1'
  if (protocol === 2) return 'EPay V2'
  return 'VMQ 原生'
}

/** 管理台列表里的短标签：只区分 EPay 两代，不把原生混进来。 */
export const protocolShortLabel = (protocol: number): string => (protocol === 2 ? 'V2' : 'V1')

export interface MerchantDraft {
  name: string
  note: string
  closeMinutes: number
}

/**
 * 与后端 usecase.validateMerchantFields 对齐的前置校验。
 * 前端校验只为少一次往返，服务端仍是唯一权威：两边规则若漂移，以服务端报错为准。
 */
export const validateMerchantDraft = (draft: MerchantDraft): string | null => {
  const name = draft.name.trim()
  if (!name) return '商户名称不能为空'
  if ([...name].length > 64) return '商户名称不能超过 64 个字符'
  if (!Number.isInteger(draft.closeMinutes) || draft.closeMinutes < 0 || draft.closeMinutes > 1440) {
    return '订单有效期必须是 0-1440 之间的整数（0 表示跟随全局设置）'
  }
  if ([...draft.note.trim()].length > 255) return '备注不能超过 255 个字符'
  return null
}

/** 解析输入框里的有效期；空串按 0（跟随全局），非数字返回 NaN 交给校验拦住。 */
export const parseCloseMinutes = (value: string): number => {
  const trimmed = value.trim()
  if (trimmed === '') return 0
  const parsed = Number(trimmed)
  return Number.isInteger(parsed) ? parsed : Number.NaN
}

export const matchesMerchantQuery = (item: MerchantItem, query: string): boolean => {
  const keyword = query.trim().toLowerCase()
  if (!keyword) return true
  return [item.merchantNo, item.name, item.note].some((value) =>
    (value ?? '').toLowerCase().includes(keyword)
  )
}

/** 一次性密钥弹窗的载荷。明文只存在于 create / rotateKey / enableProtocol 的响应里。 */
export interface SecretPayload {
  title: string
  merchantNo: string
  protocol: number
  secret?: string
  publicKey?: string
  hint?: string
}

const enabledProtocolList = (item: MerchantItem): string => {
  const protocols: string[] = []
  if (item.v1Enabled) protocols.push('V1（MD5 共享密钥）')
  if (item.v2Enabled) protocols.push('V2（RSA2 双向签名）')
  return protocols.length > 0 ? protocols.join(' / ') : '未开通'
}

/**
 * 拼交接文本：运营复制一次就能整段发给接入方，不用来回凑字段。
 * 注意 `base` 必须已规范化（无尾斜杠），否则会拼出 `https://host//mapi.php`。
 */
export const buildAccessText = (
  item: MerchantItem,
  base: string,
  publicKey: string
): string => {
  const lines = [
    '【EPay 接入信息】',
    `接口地址：${base}/`,
    `商户ID（pid）：${item.merchantNo}`,
    '下单端点：POST /mapi.php（返回 JSON）；GET /submit.php（页面跳转）',
    '查单端点：GET /api.php?act=order',
    `已开通协议：${enabledProtocolList(item)}`,
  ]
  if (item.v2Enabled) {
    lines.push(
      'V2 签名：SHA256withRSA，双向签名；请求必须带 10 位秒级 timestamp（与网关偏差 ≤300 秒）',
      '平台公钥（用于验证网关响应与回调签名，可反复导出）：',
      publicKey || '（公钥加载失败，请在商户管理里点盾牌图标重新导出）'
    )
  }
  if (item.v1Enabled) {
    lines.push(
      'V1 签名：MD5 共享密钥；商户密钥在创建/轮换/开通时一次性展示，服务端不保存明文。',
      '遗失只能轮换（旧配置会立即失效）。'
    )
  }
  return lines.join('\n')
}

/** 一次性密钥的整段文本：把「地址 + 商户号 + 协议 + 凭据」一次复制走。 */
export const buildSecretText = (payload: SecretPayload, base: string): string => {
  const lines = [
    `【${payload.title}】`,
    `接口地址：${base}/`,
    `商户ID（pid）：${payload.merchantNo}`,
    `协议：${protocolLabel(payload.protocol)}`,
  ]
  if (payload.secret) lines.push(`共享密钥：${payload.secret}`)
  if (payload.publicKey) {
    lines.push('平台公钥（PEM）：', payload.publicKey.trim())
  }
  if (payload.hint) lines.push(`密钥指纹：${payload.hint}`)
  return lines.join('\n')
}
