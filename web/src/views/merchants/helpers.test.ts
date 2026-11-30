import { describe, expect, it } from 'vitest'
import type { MerchantItem } from '@/api'
import {
  buildAccessText,
  buildSecretText,
  closeMinutesLabel,
  matchesMerchantQuery,
  normalizeGatewayBase,
  parseCloseMinutes,
  protocolLabel,
  validateMerchantDraft,
} from './helpers'

const baseMerchant: MerchantItem = {
  id: 1,
  merchantNo: 'M7K3QPX9Z2AB4C',
  name: '独角数卡',
  enabled: true,
  closeMinutes: 30,
  note: '主站',
  v1Enabled: true,
  v2Enabled: false,
  v1Hint: '6789',
  v2Hint: '',
  createdAt: '2026-11-29T00:00:00Z',
  updatedAt: '2026-11-29T00:00:00Z',
}

const v2Merchant: MerchantItem = {
  ...baseMerchant,
  v1Enabled: false,
  v2Enabled: true,
  v1Hint: '',
  v2Hint: '0123456789abcdef',
}

const bothMerchant: MerchantItem = {
  ...baseMerchant,
  v2Enabled: true,
  v2Hint: '0123456789abcdef',
}

describe('protocolLabel / closeMinutesLabel', () => {
  it('区分 EPay 两代与原生', () => {
    expect(protocolLabel(1)).toBe('EPay V1')
    expect(protocolLabel(2)).toBe('EPay V2')
    expect(protocolLabel(0)).toBe('VMQ 原生')
    expect(protocolLabel(undefined)).toBe('VMQ 原生')
  })

  it('0 分钟表示跟随全局', () => {
    expect(closeMinutesLabel(0)).toBe('跟随全局')
    expect(closeMinutesLabel(30)).toBe('30 分钟')
  })
})

describe('parseCloseMinutes', () => {
  it('空串按 0（跟随全局）处理', () => {
    expect(parseCloseMinutes('')).toBe(0)
    expect(parseCloseMinutes('  ')).toBe(0)
  })

  it('合法整数原样返回', () => {
    expect(parseCloseMinutes('30')).toBe(30)
    expect(parseCloseMinutes('0')).toBe(0)
    expect(parseCloseMinutes('1440')).toBe(1440)
  })

  it('小数与非数字返回 NaN，交给校验拦截', () => {
    expect(Number.isNaN(parseCloseMinutes('1.5'))).toBe(true)
    expect(Number.isNaN(parseCloseMinutes('abc'))).toBe(true)
  })
})

describe('validateMerchantDraft', () => {
  const valid = { name: '独角数卡', note: '', closeMinutes: 30 }

  it('合法草稿通过', () => {
    expect(validateMerchantDraft(valid)).toBeNull()
    expect(validateMerchantDraft({ ...valid, closeMinutes: 0 })).toBeNull()
    expect(validateMerchantDraft({ ...valid, closeMinutes: 1440 })).toBeNull()
  })

  it('空名称与超长名称拒绝', () => {
    expect(validateMerchantDraft({ ...valid, name: '   ' })).toContain('名称不能为空')
    expect(validateMerchantDraft({ ...valid, name: 'a'.repeat(65) })).toContain('64')
  })

  it('有效期超出 0-1440 或非整数拒绝', () => {
    expect(validateMerchantDraft({ ...valid, closeMinutes: -1 })).toContain('0-1440')
    expect(validateMerchantDraft({ ...valid, closeMinutes: 1441 })).toContain('0-1440')
    expect(validateMerchantDraft({ ...valid, closeMinutes: Number.NaN })).toContain('0-1440')
  })

  it('备注超过 255 字符拒绝', () => {
    expect(validateMerchantDraft({ ...valid, note: '字'.repeat(256) })).toContain('255')
  })
})

describe('normalizeGatewayBase', () => {
  it('去掉尾部斜杠与首尾空白', () => {
    expect(normalizeGatewayBase(' https://pay.example.com/ ')).toBe('https://pay.example.com')
    expect(normalizeGatewayBase('https://pay.example.com///')).toBe('https://pay.example.com')
  })
})

describe('matchesMerchantQuery', () => {
  it('空查询命中全部', () => {
    expect(matchesMerchantQuery(baseMerchant, '')).toBe(true)
    expect(matchesMerchantQuery(baseMerchant, '   ')).toBe(true)
  })

  it('按商户号/名称/备注匹配且忽略大小写', () => {
    expect(matchesMerchantQuery(baseMerchant, 'm7k3')).toBe(true)
    expect(matchesMerchantQuery(baseMerchant, '独角')).toBe(true)
    expect(matchesMerchantQuery(baseMerchant, '主站')).toBe(true)
    expect(matchesMerchantQuery(baseMerchant, '不存在')).toBe(false)
  })
})

describe('buildAccessText', () => {
  it('V1 商户只给共享密钥提示，不给平台公钥', () => {
    const text = buildAccessText(baseMerchant, 'https://pay.example.com', '')
    expect(text).toContain('接口地址：https://pay.example.com/')
    expect(text).toContain('商户ID（pid）：M7K3QPX9Z2AB4C')
    expect(text).toContain('V1（MD5 共享密钥）')
    expect(text).toContain('服务端不保存明文')
    expect(text).not.toContain('平台公钥')
  })

  it('V2 商户带平台公钥与时间戳约束', () => {
    const text = buildAccessText(v2Merchant, 'https://pay.example.com', '-----BEGIN PUBLIC KEY-----')
    expect(text).toContain('V2（RSA2 双向签名）')
    expect(text).toContain('SHA256withRSA')
    expect(text).toContain('300 秒')
    expect(text).toContain('-----BEGIN PUBLIC KEY-----')
  })

  it('双协议商户同时列出 V1 与 V2', () => {
    const text = buildAccessText(bothMerchant, 'https://pay.example.com', 'pem')
    expect(text).toContain('V1（MD5 共享密钥）')
    expect(text).toContain('V2（RSA2 双向签名）')
    expect(text).toContain('pem')
  })
})

describe('buildSecretText', () => {
  it('把地址、pid、协议、密钥与指纹拼成一段可复制文本', () => {
    const text = buildSecretText(
      {
        title: '商户已创建 — 请立即保存密钥',
        merchantNo: 'M7K3QPX9Z2AB4C',
        protocol: 1,
        secret: 'abcdefghjkmnpqrstuvwxyz23456789',
        hint: '6789',
      },
      'https://pay.example.com'
    )
    expect(text).toContain('商户ID（pid）：M7K3QPX9Z2AB4C')
    expect(text).toContain('协议：EPay V1')
    expect(text).toContain('共享密钥：abcdefghjkmnpqrstuvwxyz23456789')
    expect(text).toContain('密钥指纹：6789')
    expect(text).toContain('https://pay.example.com/')
  })

  it('V2 只展示平台公钥，不显示共享密钥', () => {
    const text = buildSecretText(
      {
        title: '协议已开通',
        merchantNo: 'M7K3QPX9Z2AB4C',
        protocol: 2,
        publicKey: '-----BEGIN PUBLIC KEY-----\nAAA\n-----END PUBLIC KEY-----',
      },
      'https://pay.example.com'
    )
    expect(text).toContain('协议：EPay V2')
    expect(text).toContain('平台公钥（PEM）')
    expect(text).toContain('-----BEGIN PUBLIC KEY-----')
    expect(text).not.toContain('共享密钥')
  })
})
