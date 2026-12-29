// Goreach 对外文案的唯一正本：首页（GoreachLanding）与购买页订阅区（GoreachSubscriptionPitch）共用。
// 修改卖点 / 对比 / 常见问题时只改这里，两处页面保持一致。

export interface GoreachAdvantage {
  icon: 'shield' | 'globe' | 'key' | 'chartBar' | 'lock' | 'terminal'
  title: string
  desc: string
}

/** 核心利益点区的标签、标题与副标题 */
export const GOREACH_INTRO = {
  tag: '100% 官方订阅 · 托管账号环境',
  title: '官方企业版席位，一人一号，由 Goreach 托管',
  sub: 'Standard 档用量约为官方 Pro 的 1.25 倍，Premium 档约为 6.25 倍。不是按量计费的 API 中转，用量可在官方后台核验。',
} as const

/** 核心利益点：按客户最关心的顺序排列（席位真实性 → 稳定性 → 多设备 → 可核验 → 隐私 → 易用） */
export const GOREACH_ADVANTAGES: GoreachAdvantage[] = [
  { icon: 'shield', title: '官方企业版席位，一人一号', desc: '每个订阅对应一个独立官方席位，不合租、不共号。' },
  { icon: 'globe', title: '欧洲公司，办公室固定出口 IP', desc: '固定出口，不与他人共用，避开机场 / 共享代理的风控特征。' },
  { icon: 'key', title: '单账号 支持多设备登录', desc: '订阅号支持用户自行创建API KEY，可支持多台设备同时使用，共享额度。' },
  { icon: 'chartBar', title: '用量可在Goreach后台核验', desc: '不是镜像接口，每个账号用量都取自 Claude 官方接口。' },
  { icon: 'lock', title: '代码与对话零留存，确保隐私', desc: '我们只托管账号环境，不接触、不留存你的业务数据。' },
  { icon: 'terminal', title: '常用工具直接接入，无需VPN', desc: 'Claude Code、Claude 官方桌面端、WorkBuddy、CC Switch等 无需安装代理软件。' },
]

/** 订阅价格区的标题、说明与底部注释 */
export const GOREACH_PRICING_INTRO = {
  title: '选择适合你的档位',
  sub: '两档官方 Team 席位，30 天服务周期，价格以港元结算、美金为参考价。每档均可选择普通版本或有质保版本，推荐有质保版本：异常时可退款或补席。',
  foot: '按月订阅，30 天服务周期。两档均为官方订阅席位，非按量计费的 API 中转；质保规则详见下方「售后服务」。',
} as const

// ---- 售后服务：质保服务与售后规则 ----
export const GOREACH_AFTER_SALES = {
  title: '质保服务与售后规则',
  sub: '普通版与质保版均为 30 天服务周期，以下规则说明异常发生时的退款与补席处理方式。',
  versions: [
    { mark: '◈', title: '普通版', desc: '30天服务周期，提供标准席位交付及基础使用协助，不含额外退款或补席质保。' },
    { mark: '◇', title: '质保版', desc: '30天服务周期，符合质保条件的异常，可选择退款或重新补席。' },
  ],
  share: {
    title: '分担比例',
    lines: [
      '退款：扣除原价30%已发生费用，剩余未使用天数金额平台承担70%，客户承担30%*',
      '补席：平台承担70%，客户承担30%',
    ],
  },
  refund: { title: '退款方案', formula: '退款金额 =（原价×70% − 原价/30天×已使用天数）× 70%', note: '退款金额最低为 0 元。' },
  reseat: { title: '补席方案', formula: '补席费用 = 质保版原价/30天×已使用天数 + 普通版原价×30%', note: '补席后重新计算30天服务周期，无额外质保' },
  choice: ['退款与补席二选一，每笔订单仅限补席一次。', '补席后不再享受额外质保。'],
  // 示例为 Premium：质保版 1799、普通版 1400；每天费用 1799/30 舍去分以下取 59.96
  example: {
    title: '计算示例',
    lines: ['订单原价 ¥1799元（质保版），普通版原价 ¥1400元', '已用10天，剩余20天，每天按 ¥59.96元计'],
    refundLabel: '实际退款',
    refund: '¥461.79元',
    reseatLabel: '补席需支付',
    reseat: '¥1019.6元',
  },
  exclusions: {
    title: '不享受额外质保的情况',
    items: [
      '额度耗尽后出现无法使用、被移出席位等异常。',
      '因个人违规、滥用服务、违反官方地区及身份使用要求导致封号或功能受限。',
      '其他经核实由个人违规使用导致的异常。',
    ],
  },
  footnotes: ['出现异常请及时联系客服。', '本店额外质保规则不影响消费者依法享有的权益。'],
} as const

/** 付款确认页的售后须知（替代旧的统一扣 25% 退款说明） */
export const GOREACH_AFTER_SALES_NOTE =
  '普通版不含额外退款或补席质保；有质保版本符合质保条件的异常可选择退款或补席，详见「质保服务与售后规则」。'

// ---- 方案对比 ----
export const GOREACH_COMPARE_INTRO = { title: '方案对比', sub: '市面常见的账号异常诱因对照和对比' } as const

export interface GoreachCompareRow {
  risk: string
  self: string
  relay: string
  ours: string
}

export const GOREACH_COMPARE_ROWS: GoreachCompareRow[] = [
  { risk: '支付地区与账单信息', self: '常与账号地区不一致', relay: '共用支付渠道，来源混杂', ours: '境外主体 + 企业商业卡统一支付' },
  { risk: '出口 IP 稳定性', self: '机场 / 代理，频繁变动', relay: '共享出口，特征高度重叠', ours: '境外公司办公室固定出口，不与他人共用' },
  { risk: '账号归属与共享特征', self: '个人号，风控敏感', relay: '多人共用，最易被识别', ours: '独立席位，一人一号' },
  { risk: '客户端与模型来源', self: '官方客户端', relay: '镜像接口，来源不可核验', ours: '100% 官方客户端与官方订阅' },
  { risk: '用量是否可核验', self: '可核验', relay: '仅平台自有后台', ours: '可在官方后台直接核对' },
  { risk: '代码与对话留存', self: '按官方政策', relay: '存在留存风险', ours: '不接触、不留存业务数据' },
]

/** 上游政策风险提示（方案对比区顶部） */
export const GOREACH_POLICY_RISK = {
  title: '上游政策风险',
  text: '本方案依赖上游厂商的地区与账号政策。2026 年 11 月 12 日生效的地区与实控穿透规则可能直接影响可用性，此类变化不受服务方控制。付费前请确认你已理解这一点。',
} as const

// ---- 使用方式 ----
export const GOREACH_HOW_INTRO = {
  title: '使用方式',
  sub: '四步完成，不需要在机器上安装额外的代理软件或导入配置文件，也无需切换 AI 工作台。',
} as const

export const GOREACH_HOW_STEPS = [
  { title: '选择档位并支付', desc: '下单后完成支付，支持境内银行卡、支付宝和微信支付，按交易时汇率结算人民币。' },
  { title: '等待账号开通', desc: '由我们完成账号注册、支付绑定与环境配置；风控趋严时预计一周以上。' },
  { title: '开户完成和配置', desc: '用户登录 Goreach，查看订阅信息、模型使用量监控与模型基础配置。' },
  { title: '自行调用模型使用', desc: '支持关联 CC Switch、WorkBuddy、Claude Code 桌面端。用户无需切换工作台环境。' },
]

/** 「一键关联到 AI 工作台」示意 */
export const GOREACH_WORKBENCH = {
  title: '完成基础配置后，一键关联到你惯用的 AI 工作台',
  desc: '不需要迁移环境，也不需要额外客户端。配置一次，就在桌面已有的工具里直接调用模型。',
  hub: { name: 'Goreach', desc: '主体注册 · 支付绑定 · 环境配置', badge: '基础配置完成' },
  link: '一键关联',
  apps: [
    { key: 'ps', mark: '>_', name: 'PowerShell', desc: 'Claude Code 命令行' },
    { key: 'cc', mark: '✳', name: 'Claude Code', desc: '桌面客户端' },
    { key: 'sw', mark: '⇄', name: 'CC Switch', desc: '多模型一键切换' },
    { key: 'wb', mark: 'W', name: '腾讯 WorkBuddy', desc: '桌面 AI 工作台' },
  ],
  note: '以上图标为示意，用于说明关联方式，不代表各产品的官方标识；实际支持情况以客户端版本为准。',
} as const

// ---- 常见问题 ----
export interface GoreachFaq {
  q: string
  a: string
}

export const GOREACH_FAQ_TITLE = '购买前常见问题'

export const GOREACH_FAQS: GoreachFaq[] = [
  {
    q: '和 API 中转站有什么区别？',
    a: '我们提供的是官方订阅席位与官方客户端，不是按量计费的镜像接口。用量可以在官方后台直接核验，我们不接触、不留存你的代码与对话内容。',
  },
  {
    q: '需要自己准备代理（VPN）吗？',
    a: '不需要安装额外软件或导入配置文件。无需VPN，正常网络即可。',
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
    a: '按月订阅，30 天服务周期。普通版按服务条款执行；有质保版本适用「售后服务」中的退款 / 补席规则：扣除原价 30% 已发生费用后，剩余未使用天数金额由平台承担 70%、客户承担 30%，退款金额最低为 0 元。',
  },
  {
    q: '账号被风控或政策变化怎么办？',
    a: '我们协助排查账号环境问题，但本方案依赖上游厂商的地区与账号政策，此类变化不受服务方控制，由此导致的可用性变化无法承诺补偿。付费前请确认你已理解这一点。',
  },
]

export const GOREACH_OPENING_NOTICE =
  '近期上游风控趋严，账号开通流程明显变慢，新订单预计一周以上才能开通；已有订阅不受影响。'

// ---- 订阅价格卡片（首页价格区与购买页订阅区共用 GoreachPlanCard） ----

/** 档位用量说明（卡片标题右侧） */
export const GOREACH_TIER_USAGE: Record<'Standard' | 'Premium', string> = {
  Standard: '约 1.25× Pro 用量',
  Premium: '约 6.25× Pro 用量',
}

/** 卡片底部的档位说明 */
export const GOREACH_TIER_NOTES: Record<'Standard' | 'Premium', string> = {
  Standard: '适合日常单项目、常规调用频次。多席位价格为单席位 × 席位数，每席均为独立官方账号。',
  Premium: '适合高频调用、多项目并行；优先开通，优先异常协助排查。多席位价格为单席位 × 席位数，每席均为独立官方账号。',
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
