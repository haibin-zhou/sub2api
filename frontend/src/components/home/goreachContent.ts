// Goreach 对外文案的唯一正本：首页（GoreachLanding）与购买页订阅区（GoreachSubscriptionPitch）共用。
// 修改卖点 / 对比 / 常见问题时只改这里，两处页面保持一致。

export interface GoreachAdvantage {
  icon: 'shield' | 'globe' | 'creditCard' | 'chartBar' | 'lock' | 'terminal'
  title: string
  desc: string
}

/** 核心卖点：按客户最关心的顺序排列（席位真实性 → 稳定性 → 可核验 → 隐私 → 易用） */
export const GOREACH_ADVANTAGES: GoreachAdvantage[] = [
  { icon: 'shield', title: '官方企业版席位，一人一号', desc: '每个订阅对应一个独立官方席位，不合租、不共号。' },
  { icon: 'globe', title: '办公室固定出口 IP', desc: '固定出口，不与他人共用，避开机场 / 共享代理的风控特征。' },
  { icon: 'creditCard', title: '境外主体 + 企业商业卡支付', desc: '支付地区与账号信息一致，你用境内银行卡、支付宝、微信付款即可。' },
  { icon: 'chartBar', title: '用量可在官方后台核验', desc: '不是镜像接口，每一次调用都能在官方后台对上账。' },
  { icon: 'lock', title: '代码与对话零留存', desc: '我们只托管账号环境，不接触、不留存你的业务数据。' },
  { icon: 'terminal', title: '常用工具直接接入', desc: 'Claude Code、Claude 桌面端、WorkBuddy、CC Switch，无需装代理软件。' },
]

/** 档位用量说明（相对官方 Pro） */
export const GOREACH_USAGE_NOTE = 'Standard 档用量约为官方 Pro 的 1.25 倍，Premium 档约为 6.25 倍'

export interface GoreachCompareRow {
  risk: string
  self: string
  relay: string
  ours: string
}

export const GOREACH_COMPARE_ROWS: GoreachCompareRow[] = [
  { risk: '支付地区与账单信息', self: '常与账号地区不一致', relay: '共用支付渠道，来源混杂', ours: '境外主体 + 企业商业卡支付' },
  { risk: '出口 IP 稳定性', self: '机场 / 代理，频繁变动', relay: '共享出口，特征高度重叠', ours: '办公室固定出口，不与他人共用' },
  { risk: '账号归属与共享特征', self: '个人号，风控敏感', relay: '多人共用，最易被识别', ours: '独立席位，一人一号' },
  { risk: '客户端与模型来源', self: '官方客户端', relay: '镜像接口，来源不可核验', ours: '100% 官方客户端与官方模型' },
  { risk: '用量是否可核验', self: '可核验', relay: '仅平台自有后台', ours: '可在官方后台直接核对' },
  { risk: '代码与对话留存', self: '按官方政策', relay: '存在留存风险', ours: '不接触、不留存业务数据' },
]

export interface GoreachFaq {
  q: string
  a: string
}

export const GOREACH_FAQS: GoreachFaq[] = [
  {
    q: '和 API 中转站有什么区别？',
    a: '我们提供的是官方订阅席位与官方客户端，不是按量计费的镜像接口。用量可以在官方后台直接核验，我们不接触、不留存你的代码与对话内容。',
  },
  {
    q: '需要自己准备代理吗？',
    a: '登录步骤经由你的系统代理完成，此后的流量通过办公室固定出口。除此之外不需要安装额外软件或导入配置文件。',
  },
  {
    q: '为什么开通要等一周以上？',
    a: '近期上游风控趋严，主体注册、支付绑定与环境配置需要逐个完成，无法批量秒开。已有订阅不受影响。',
  },
  {
    q: '支持哪些支付方式？',
    a: '支持境内银行卡、支付宝与微信支付，按交易发生时的汇率结算人民币，不占用个人购汇额度。商户为境外主体，收单由持牌支付机构完成。',
  },
  {
    q: '退款怎么算？',
    a: '按月订阅可随时取消。退款按服务条款执行，将扣除订单金额的 25% 作为已发生成本，其余部分原路退回。',
  },
  {
    q: '账号被风控或政策变化怎么办？',
    a: '我们协助排查账号环境问题，但上游厂商的地区与账号政策不受我们控制，由此导致的可用性变化无法承诺补偿。付费前请阅读下方延伸阅读中的政策说明。',
  },
]

/** 下单后的开通流程（购买页用，已付款前的用户不需要“注册”这一步） */
export const GOREACH_ONBOARDING_STEPS = [
  { title: '完成支付', desc: '境内银行卡、支付宝、微信均可，按交易时汇率结算人民币。' },
  { title: '我们开通席位', desc: '完成账号注册、支付绑定与固定出口配置，开通后在控制台可见。' },
  { title: '接入常用工具', desc: '按使用手册配置 Claude Code 等工具，在「我的订阅」查看用量。' },
]

export const GOREACH_OPENING_NOTICE =
  '近期上游风控趋严，账号开通流程明显变慢，新订单预计一周以上才能开通；已有订阅不受影响。'

export const GOREACH_REFUND_NOTE = '按月订阅，可随时取消。退款按服务条款执行，扣除订单金额的 25% 作为已发生成本。'

export const GOREACH_POLICY_NOTE =
  '本方案依赖上游厂商的地区与账号政策，此类变化不受服务方控制，由此导致的可用性变化无法承诺补偿。'

// ---- 订阅价格卡片（首页价格区与购买页订阅区共用 GoreachPlanCard） ----

/** 档位用量说明（卡片标题右侧） */
export const GOREACH_TIER_USAGE: Record<'Standard' | 'Premium', string> = {
  Standard: '约 1.25× Pro 用量',
  Premium: '约 6.25× Pro 用量',
}

/** 卡片底部的档位说明 */
export const GOREACH_TIER_NOTES: Record<'Standard' | 'Premium', string> = {
  Standard: '适合日常单项目、常规调用频次。多席位价格为单席位 × 席位数，每席均为独立官方账号。',
  Premium: '适合高频调用、多项目并行；优先开通，优先异常协助排查。',
}

/** 普通版 / 质保版的版本块文案 */
export const GOREACH_VERSION_COPY = {
  normal: { label: '普通版本', desc: '标准席位交付及基础使用协助，不含额外退款或补席质保。' },
  warranty: { label: '有质保版本', desc: '30 天服务周期，符合质保条件的异常可选择退款或重新补席（详见「售后服务」）。' },
} as const

export const GOREACH_WARRANTY_BADGE = '推荐 · 有质保'
export const GOREACH_PLAN_PERIOD = 'Anthropic · / 30天'
export const GOREACH_SINGLE_SEAT_NOTE = '单账号独立官方席位'
export const GOREACH_PLAN_CTA = '立即开通'
export const GOREACH_SEAT_RENEWAL_CTA = '续费我的席位'
