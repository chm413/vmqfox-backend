import React, { useState, useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { publicPaymentApi } from '@/api'
import { Card, CardHeader, CardTitle, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { QRCodeView } from '@/components/common/qr-code-view'
import { Clock, AlertCircle, Smartphone, Wallet } from 'lucide-react'

interface PaymentViewProps {
  publicToken: string
}

/** 微信内置浏览器会拦截 alipays:// 唤起，必须引导用户改用系统浏览器。 */
const isWeChatBrowser = () => /MicroMessenger/i.test(navigator.userAgent)

/** 只有移动端才能唤起支付宝 App；桌面端直接给扫码路径，避免点了没反应。 */
const isMobileDevice = () => /Android|iPhone|iPad|iPod|Windows Phone|Mobile/i.test(navigator.userAgent)

export const PaymentView: React.FC<PaymentViewProps> = ({ publicToken }) => {
  const [remaining, setRemaining] = useState<number | null>(null)
  // 记录唤起失败：点了按钮但页面仍在前台，说明系统没有接住这个 scheme。
  const [schemeMissed, setSchemeMissed] = useState(false)

  // 1. 获取公开订单详情
  const { data: order, isLoading, error } = useQuery({
    queryKey: ['payment-order', publicToken],
    queryFn: () => publicPaymentApi.getOrder(publicToken),
    enabled: !!publicToken,
  })

  // 2. 仅在订单确实处于待支付时短轮询；已支付或已关闭立即停止，避免无意义请求触发限流
  const { data: checkData } = useQuery({
    queryKey: ['payment-check', publicToken],
    queryFn: () => publicPaymentApi.checkOrder(publicToken),
    enabled: !!publicToken && order?.state === 0,
    refetchInterval: (query) => (query.state.data?.state === 0 ? 2000 : false),
  })

  // 初始化并维护倒计时
  useEffect(() => {
    if (order?.remainingSeconds !== undefined) {
      setRemaining(order.remainingSeconds)
    }
  }, [order?.remainingSeconds])

  useEffect(() => {
    if (remaining === null || remaining <= 0) return
    const timer = setInterval(() => {
      setRemaining((prev) => (prev && prev > 0 ? prev - 1 : 0))
    }, 1000)
    return () => clearInterval(timer)
  }, [remaining])

  // 当检测到已支付 (state === 1) 时跳转结果页
  const currentState = checkData?.state ?? order?.state

  useEffect(() => {
    if (currentState === 1) {
      window.location.hash = `#/payment/result/${publicToken}`
    }
  }, [currentState, publicToken])

  if (isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center p-4">
        <div className="p-8 rounded-3xl bg-card border border-border/80 text-center shadow-lg">
          <div className="size-8 border-3 border-primary border-t-transparent rounded-full animate-spin mx-auto mb-3" />
          <div className="text-sm font-medium">正在拉取收银台数据...</div>
        </div>
      </div>
    )
  }

  if (error || !order) {
    return (
      <div className="min-h-screen flex items-center justify-center p-4">
        <Card className="max-w-md w-full p-6 text-center">
          <div className="p-3 bg-destructive/10 text-destructive rounded-2xl w-fit mx-auto mb-3">
            <AlertCircle className="size-6" />
          </div>
          <CardTitle className="text-base">无法加载订单</CardTitle>
          <p className="text-xs text-muted-foreground mt-2">该支付令牌不存在或已过期失效，请重新发起交易。</p>
        </Card>
      </div>
    )
  }

  const isWechat = order.payType === 1
  const isAlipay = order.payType === 2
  const payTypeName = isWechat ? '微信' : isAlipay ? '支付宝' : '在线'

  // 转账兜底仅在支付宝订单且后台配置了 UID 时可用；为空时行为与改造前完全一致。
  const scheme = order.alipayScheme?.trim() || ''
  const userID = order.alipayUserId?.trim() || ''
  const canDeepLink = !!scheme
  // 转账兜底订单不落收款码（payUrl 为空）；历史脏数据里 pay_url 可能是 alipays:// 深链，
  // 同样不能当二维码渲染——深链扫不出码，渲染出来是一张废码。
  const rawPayUrl = (order.payUrl || '').trim()
  const hasScannableCode = rawPayUrl !== '' && !rawPayUrl.startsWith('alipays://')
  const inWeChat = isWeChatBrowser()
  const onMobile = isMobileDevice()

  const handleOpenAlipay = () => {
    if (!scheme) return
    setSchemeMissed(false)
    window.location.href = scheme
    // 唤起成功时页面会切到后台；1.5 秒后仍可见说明没跳成功，给出扫码兜底提示。
    window.setTimeout(() => {
      if (document.visibilityState === 'visible') {
        setSchemeMissed(true)
      }
    }, 1500)
  }

  const minutes = Math.floor((remaining || 0) / 60)
  const seconds = (remaining || 0) % 60

  return (
    <div className="min-h-screen flex items-center justify-center p-4">
      <Card className="max-w-md w-full p-6 shadow-xl border-border/80">
        <CardHeader className="p-0 pb-4 text-center">
          <div className="flex items-center justify-center gap-2 mb-2">
            <div className={`p-2 rounded-2xl ${isWechat ? 'bg-emerald-500/10 text-emerald-600' : 'bg-blue-500/10 text-blue-600'}`}>
              <Smartphone className="size-5" />
            </div>
            <CardTitle className="text-lg font-bold">
              {payTypeName} {canDeepLink ? '付款' : '扫码支付'}
            </CardTitle>
          </div>
          <p className="text-xs text-muted-foreground">
            {canDeepLink
              ? '点击下方按钮打开支付宝，金额已自动填好，确认转账即可'
              : `请使用 ${payTypeName} APP 扫描下方二维码完成支付`}
          </p>
        </CardHeader>

        <CardContent className="p-0 flex flex-col items-center space-y-4">
          {/* 金额提示 */}
          <div className="text-center py-1">
            <div className="text-3xl font-extrabold tracking-tight text-primary">
              <span className="text-lg mr-0.5">¥</span>
              {order.reallyPrice}
            </div>
            {order.price !== order.reallyPrice && (
              <div className="text-xs font-medium text-amber-600 dark:text-amber-400 mt-1 bg-amber-500/10 px-2.5 py-1 rounded-xl">
                ⚠️ 为保证即时到账，请务必支付实付金额 <b>{order.reallyPrice}</b> 元
              </div>
            )}
          </div>

          {/* 支付宝转账确认单入口：仅移动端且非微信内置浏览器可用 */}
          {canDeepLink && (
            <div className="w-full">
              {inWeChat ? (
                <div className="text-xs leading-relaxed text-amber-700 dark:text-amber-400 bg-amber-500/10 border border-amber-500/25 rounded-2xl px-3 py-2.5">
                  微信内无法直接打开支付宝。请点右上角 <b>⋯</b> 选择「在浏览器中打开」，
                  再点付款按钮{hasScannableCode ? '；也可直接扫描下方二维码' : '；或按下方支付宝 UID 手动转账'}。
                </div>
              ) : onMobile ? (
                <div className="space-y-2">
                  <Button onClick={handleOpenAlipay} className="w-full h-11 text-base font-semibold">
                    <Wallet className="size-4 mr-2" />
                    打开支付宝付款 ¥{order.reallyPrice}
                  </Button>
                  {schemeMissed && (
                    <p className="text-xs text-amber-600 dark:text-amber-400 text-center">
                      未能打开支付宝，请确认已安装支付宝 App
                      {hasScannableCode ? '，或使用下方二维码支付' : '，或按下方支付宝 UID 手动转账'}
                    </p>
                  )}
                </div>
              ) : (
                <div className="text-xs text-center text-muted-foreground bg-muted/40 border border-border/60 rounded-2xl px-3 py-2.5">
                  当前为桌面浏览器，一键付款需在手机上打开本页面
                  {hasScannableCode ? '；也可直接扫码支付' : '；也可按下方收款账号手动转账'}
                </div>
              )}
            </div>
          )}

          {/* 二维码展示区：有可扫的收款码才渲染；转账兜底订单给出 UID + 金额手动转账指引 */}
          <div className="py-2">
            {hasScannableCode ? (
              <QRCodeView
                url={rawPayUrl}
                size={210}
                payType={order.payType}
              />
            ) : canDeepLink && userID ? (
              <div className="w-full max-w-[280px] rounded-2xl border border-blue-500/25 bg-blue-500/5 p-4 text-center space-y-1.5">
                <div className="text-xs text-muted-foreground">支付宝转账收款（无收款码，请手动转账）</div>
                <div className="text-sm font-semibold text-foreground break-all">
                  收款人 UID：<span className="font-mono">{userID}</span>
                </div>
                <div className="text-xs text-muted-foreground">
                  转账金额：<span className="font-mono font-semibold text-foreground">¥{order.reallyPrice}</span>
                </div>
                <div className="text-[11px] text-muted-foreground leading-relaxed">
                  请在手机支付宝「转账 → 转账到支付宝账户」中完成，到账后自动核销
                </div>
              </div>
            ) : (
              <div className="size-52 bg-muted/60 rounded-2xl flex items-center justify-center text-xs text-muted-foreground">
                未获取到有效收款码
              </div>
            )}
          </div>

          {/* 倒计时与安全提示 */}
          <div className="flex items-center gap-1.5 text-xs text-muted-foreground bg-muted/40 px-3 py-1.5 rounded-full border border-border/60">
            <Clock className="size-3.5 text-primary" />
            <span>支付有效倒计时: </span>
            <span className="font-mono font-bold text-foreground">
              {String(minutes).padStart(2, '0')}:{String(seconds).padStart(2, '0')}
            </span>
          </div>

          {/* 订单详细信息折叠 */}
          <div className="w-full pt-3 border-t border-border/60 text-xs space-y-1.5 text-muted-foreground">
            <div className="flex justify-between">
              <span>商户单号：</span>
              <span className="font-mono text-foreground font-medium">{order.payId}</span>
            </div>
            <div className="flex justify-between">
              <span>订单标价：</span>
              <span>¥ {order.price}</span>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
