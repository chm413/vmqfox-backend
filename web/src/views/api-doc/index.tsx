import React from 'react'
import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import { BookOpen, Store, ShieldAlert } from 'lucide-react'

/**
 * 商户对接文档。
 *
 * VMQ 原生下单/回调协议已下线：平台只对接 EPay 商户，文档只保留 EPay V1/V2。
 * 内容必须与 Go 侧实现保持一致：
 *  - EPay 签名与字段见 internal/domain/epay
 *  - 三入口与回调投递见 internal/usecase/epay_service.go / notification_service.go
 *  - 收银台公开令牌路由见 internal/http/router.go
 */
export const ApiDocView: React.FC = () => {
  return (
    <div className="space-y-6">
      <Card className="p-6">
        <CardHeader className="p-0 pb-6">
          <div className="flex items-center gap-2">
            <div className="p-2 rounded-2xl bg-primary/10 text-primary">
              <BookOpen className="size-4" />
            </div>
            <div>
              <CardTitle className="text-base">EPay 商户接入文档</CardTitle>
              <p className="text-xs text-muted-foreground mt-0.5">
                平台只提供 EPay 接口；VMQ 原生下单协议已下线
              </p>
            </div>
          </div>
        </CardHeader>

        <CardContent className="p-0 space-y-6 text-sm">
          {/* 1. EPay V1 */}
          <div className="space-y-3">
            <h3 className="font-bold text-foreground flex items-center gap-1.5">
              <Store className="size-4 text-primary" /> 1. EPay 商户接入（V1）
            </h3>
            <div className="text-xs text-muted-foreground leading-relaxed space-y-1.5">
              <div>
                在「商户管理」创建商户后，你会拿到 <code>商户号(pid)</code> 与一次性的
                <code>商户密钥</code>。密钥只显示一次，丢失只能轮换。
              </div>
              <div>
                我们的 V1 与独角数卡等主流 EPay 插件兼容，三个入口都挂在根路径：
              </div>
            </div>
            <div className="p-3 bg-muted/40 rounded-2xl border border-border/70 font-mono text-xs space-y-1">
              <div><span className="text-emerald-600 dark:text-emerald-400 font-bold">GET</span> /submit.php —— 页面跳转下单</div>
              <div><span className="text-emerald-600 dark:text-emerald-400 font-bold">POST</span> /mapi.php —— API 下单（返回 JSON 含 payurl/qrcode）</div>
              <div><span className="text-emerald-600 dark:text-emerald-400 font-bold">GET</span> /api.php?act=order —— 查询单笔订单</div>
            </div>
            <div className="p-4 bg-muted/50 rounded-2xl border border-border/70 space-y-2 font-mono text-xs leading-relaxed">
              <div className="text-muted-foreground">// V1 签名：参数名 ASCII 升序 + 原值拼接 + 末尾拼密钥，MD5 小写</div>
              <div className="text-primary font-semibold break-all">
                canonical = ksort(params) 后 "k1=v1&amp;k2=v2&amp;..." + key
              </div>
              <div>sign = md5(canonical)，回传 sign 与 sign_type=MD5</div>
            </div>
            <div className="p-3 rounded-2xl bg-amber-500/10 border border-amber-500/20 text-xs text-amber-700 dark:text-amber-400 leading-relaxed space-y-1.5">
              <div>
                <b>参数值里不允许出现 &amp; 与控制字符</b>，否则请求会被判为「签名错误」。
                业务数据请放进 <code>param</code> 并自行 URL 编码；<code>notify_url</code> 请只用路径，
                不要带多个查询参数。
              </div>
              <div>
                异步回调是 <b>GET</b>：我们会带 <code>pid/trade_no/out_trade_no/type/name/money/trade_status/param/sign/sign_type</code>
                请求你的 <code>notify_url</code>，你返回纯文本 <code>success</code> 即视为送达。
              </div>
            </div>
          </div>

          {/* 2. EPay V2 */}
          <div className="space-y-3">
            <h3 className="font-bold text-foreground flex items-center gap-1.5">
              <ShieldAlert className="size-4 text-amber-500" /> 2. EPay V2（RSA 双向签名）
            </h3>
            <div className="text-xs text-muted-foreground leading-relaxed space-y-1.5">
              <div>
                开通时选 V2 并录入<b>商户自己的公钥</b>（PKIX PEM，2048 或 4096 位）；创建成功后会拿到
                <b>平台公钥</b>，请配置到商户面板，用于验证我们的响应与回调。
                已开通 V1 的商户可在原 pid 上追加开通 V2，不需要重建商户。
              </div>
              <div>
                下单与验签参数跟 V1 完全一样，额外带 <code>timestamp</code>（10 位秒级）参与签名；
                签名用<b>商户私钥</b>做 SHA256withRSA，<code>sign</code> 为 Base64，<code>sign_type=RSA</code>。
              </div>
            </div>
            <div className="p-4 bg-muted/50 rounded-2xl border border-border/70 space-y-2 font-mono text-xs leading-relaxed">
              <div className="text-muted-foreground">// V2 待签串与 V1 同构：剔 sign/sign_type、剔空值、ASCII 升序、值不 urlencode</div>
              <div className="text-primary font-semibold break-all">
                canonical = ksort(params 含 timestamp) 后 "k1=v1&amp;k2=v2&amp;..."
              </div>
              <div className="text-primary font-semibold break-all">
                sign = base64( RSA_SHA256( canonical ) )
              </div>
              <div className="text-amber-600 dark:text-amber-400">
                // timestamp 是普通参数，参与 ASCII 排序；不要在末尾追加它
              </div>
            </div>
            <div className="p-3 rounded-2xl bg-amber-500/10 border border-amber-500/20 text-xs text-amber-700 dark:text-amber-400 leading-relaxed space-y-1.5">
              <div>
                <b>时间戳窗口 ±300 秒</b>：超窗的请求即使签名正确也按「签名错误」拒绝，
                商户服务器必须做 NTP 对时，否则极易误判成密钥配错。
              </div>
              <div>
                <b>成功响应</b>带 <code>timestamp</code> 和平台私钥签名：<code>mapi.php</code> 签
                <code>code/trade_no/payurl/qrcode</code>，<code>api.php</code> 签查单字段集，回调签
                <code>pid/trade_no/out_trade_no/type/name/money/trade_status/param</code>；空值不参与签名。
                <b>错误响应不签名</b>：先看 <code>code</code>，<code>code=1</code> 才验签。
              </div>
              <div>
                V2 回调是 <b>POST + application/x-www-form-urlencoded</b>（V1 是 GET）。
                回调端点必须接受 POST form，否则会 404/405，表现为「收不到回调」。
              </div>
            </div>
          </div>

          {/* 3. 收银台与金额 */}
          <div className="space-y-3">
            <h3 className="font-bold text-foreground flex items-center gap-1.5">
              <Store className="size-4 text-primary" /> 3. 收银台与实付金额
            </h3>
            <div className="text-xs text-muted-foreground leading-relaxed space-y-1.5">
              <div>
                <code>mapi.php</code> 返回的 <code>payurl</code> 是本网关收银台链接，
                请原样作为支付地址（不要自行拼接订单号）。收银台、查单与同步回跳由网关托管。
              </div>
              <div>
                收款码已改为<b>同渠道一张通用码</b>，不再按金额建码。为了让并发订单互不混淆，
                系统会在你下单金额基础上做<b>向上微调</b>（如 10.00 → 10.01），
                以响应与收银台展示的 <code>reallyPrice</code> 为准；回调里的 <code>money</code>
                仍是你下单的 <code>price</code>，请按自己的 <code>out_trade_no</code> 对账。
              </div>
              <div>
                异步回调可能重试，<b>必须幂等</b>；以 <code>out_trade_no</code> 为主键处理。
              </div>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
