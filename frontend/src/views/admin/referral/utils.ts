/** 后端裂变错误码（与 backend referral handler 对齐），有对应 i18n 文案。 */
export const REFERRAL_ERROR_CODES = [
  'REFERRAL_REWARD_NOT_FOUND',
  'REFERRAL_REWARD_NOT_VOIDABLE',
  'SUBSCRIPTION_COUPON_NOT_FOUND',
  'SUBSCRIPTION_COUPON_NOT_VOIDABLE',
  'REFERRAL_SETTINGS_INVALID',
  'REFERRAL_STATUS_INVALID',
] as const

/** 按错误码映射为 i18n 文案；未知错误码回退到后端 message，再回退到 fallback。 */
export function referralErrorText(
  t: (key: string) => string,
  code: string | null | undefined,
  message: string | null | undefined,
  fallback: string
): string {
  if (code && (REFERRAL_ERROR_CODES as readonly string[]).includes(code)) {
    return t(`admin.referral.errors.${code}`)
  }
  return message || fallback
}
