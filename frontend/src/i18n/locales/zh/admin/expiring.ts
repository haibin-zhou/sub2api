export default {
  expiring: {
    title: '到期提醒',
    description: '未来 7 天内到期的订阅（最快到期在前），以及上游账号与收入概况',
    cards: {
      accounts: '企业账号数',
      accountsDetail: '正常 {active} · 异常 {error} · 停用 {disabled}',
      idle: '近 7 天闲置账号',
      idleDetail: '占比 {ratio}（近 7 天零调用）',
      expiringSoon: '7 天内到期',
      expiringSoonDetail: '需跟进续费的订阅',
      payingUsers: '支付用户数',
      payingUsersDetail: '已支付订单 {count} 笔',
      revenue: '累计收入',
      revenueDetail: '已扣除退款，按币种分列',
    },
    table: {
      user: '用户',
      group: '订阅分组',
      startsAt: '开始时间',
      expiresAt: '到期时间',
      remaining: '剩余时间',
      weeklyUsage: '本周用量',
    },
    remaining: {
      daysHours: '{days} 天 {hours} 小时',
      hours: '{hours} 小时',
      minutes: '{minutes} 分钟',
    },
    empty: '未来 7 天没有到期的订阅',
    loadFailed: '加载到期提醒失败',
  },
}
